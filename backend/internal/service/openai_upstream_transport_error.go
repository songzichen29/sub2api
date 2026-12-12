package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	openAITransportReachabilityCooldown = 30 * time.Second
	openAITransportProxyAuthCooldown    = 10 * time.Minute
)

var openAITransportNetworkBackoffSteps = [...]time.Duration{
	5 * time.Second,
	10 * time.Second,
	15 * time.Second,
}

const openAITransportNetworkBackoffResetAfter = 30 * time.Second

type openAITransportBackoffState struct {
	failures    int
	lastFailure time.Time
}

type openAITransportErrorClass struct {
	Persistent   bool
	ShortBackoff bool
}

var openAIShortBackoffTimeoutMarkers = []string{
	"i/o timeout",
	"client.timeout exceeded",
	"context deadline exceeded",
}

// openAITransportFailoverBody is the OpenAI-format error body attached to the
// failover error for a transport-level failure. Kept identical to the legacy
// inline 502 body so the client-visible payload is unchanged if failover is
// ultimately exhausted.
var openAITransportFailoverBody = []byte(`{"error":{"type":"upstream_error","message":"Upstream request failed"}}`)

// upstreamTransportErrorClass describes how to react to a transport-level upstream
// failure — i.e. the HTTP round-trip never completed (proxy / DNS / TCP / TLS
// error, no HTTP status code received).
type upstreamTransportErrorClass uint8

const (
	upstreamTransportTransient upstreamTransportErrorClass = iota
	upstreamTransportReachability
	upstreamTransportProxyAuth
)

// Match specific reachability errors so a proxy timeout keeps its transient classification.
var upstreamReachabilityErrorMarkers = []string{
	"connection refused",
	"no route to host",
	"network is unreachable",
	"no such host",
}

// classifyUpstreamTransportError distinguishes reachability failures that can
// recover when the network returns from rejected proxy credentials that require
// operator intervention. Prefer typed errors and fall back to transport messages.
func classifyUpstreamTransportError(err error) upstreamTransportErrorClass {
	if err == nil {
		return upstreamTransportTransient
	}

	if errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETUNREACH) {
		return upstreamTransportReachability
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return upstreamTransportReachability
	}

	// SOCKS5 and HTTP CONNECT report rejected credentials as plain errors.
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "authentication failed") || strings.Contains(msg, "proxy authentication required") {
		return upstreamTransportProxyAuth
	}
	for _, marker := range upstreamReachabilityErrorMarkers {
		if strings.Contains(msg, marker) {
			return upstreamTransportReachability
		}
	}
	return upstreamTransportTransient
}

func classifyOpenAITransportError(err error) openAITransportErrorClass {
	base := classifyUpstreamTransportError(err)
	if err == nil {
		return openAITransportErrorClass{}
	}

	if errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETUNREACH) {
		return openAITransportErrorClass{Persistent: true, ShortBackoff: true}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return openAITransportErrorClass{Persistent: true, ShortBackoff: true}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return openAITransportErrorClass{ShortBackoff: true}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return openAITransportErrorClass{ShortBackoff: true}
	}

	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"connection refused", "no route to host", "network is unreachable", "no such host"} {
		if strings.Contains(msg, marker) {
			return openAITransportErrorClass{Persistent: true, ShortBackoff: true}
		}
	}
	for _, marker := range openAIShortBackoffTimeoutMarkers {
		if strings.Contains(msg, marker) {
			return openAITransportErrorClass{ShortBackoff: true}
		}
	}
	return openAITransportErrorClass{Persistent: base == upstreamTransportProxyAuth}
}

func (s *OpenAIGatewayService) nextOpenAITransportNetworkBackoff(accountID int64, now time.Time) time.Duration {
	if s == nil || accountID <= 0 {
		return openAITransportNetworkBackoffSteps[0]
	}

	s.openaiTransportBackoffMu.Lock()
	defer s.openaiTransportBackoffMu.Unlock()

	if s.openaiTransportBackoffByAccount == nil {
		s.openaiTransportBackoffByAccount = make(map[int64]openAITransportBackoffState)
	}
	state := s.openaiTransportBackoffByAccount[accountID]
	if state.lastFailure.IsZero() || now.Sub(state.lastFailure) > openAITransportNetworkBackoffResetAfter {
		state.failures = 0
	}
	state.failures++
	state.lastFailure = now
	s.openaiTransportBackoffByAccount[accountID] = state

	step := state.failures - 1
	if step >= len(openAITransportNetworkBackoffSteps) {
		step = len(openAITransportNetworkBackoffSteps) - 1
	}
	return openAITransportNetworkBackoffSteps[step]
}

func (s *OpenAIGatewayService) resetOpenAITransportNetworkBackoff(accountID int64) {
	if s == nil || accountID <= 0 {
		return
	}
	s.openaiTransportBackoffMu.Lock()
	delete(s.openaiTransportBackoffByAccount, accountID)
	s.openaiTransportBackoffMu.Unlock()
}

// handleOpenAIUpstreamTransportError handles a transport-level upstream failure
// (Do/DoWithTLS returned a non-HTTP error: proxy/DNS/TCP/TLS). It:
//  1. records the failure in Ops error logs (status 0, kind=request_error);
//  2. temporarily unschedules network failures with a 5/10/15-second backoff
//     and rejected proxy credentials with a 10-minute cooldown;
//  3. returns an error that is *UpstreamFailoverError (so the handler fails over
//     to a healthy account) for all non-canceled errors, or a plain error for
//     context.Canceled (client gone — no failover, no eviction).
//
// It deliberately does NOT write to the response: the handler owns the response
// (failover, or a protocol-correct error once failover is exhausted).
//
// passthrough tags the Ops error event for the OpenAI passthrough forward path.
func (s *OpenAIGatewayService) handleOpenAIUpstreamTransportError(ctx context.Context, c *gin.Context, account *Account, err error, passthrough bool) error {
	if isClientCanceledTransportError(ctx, err) {
		return err
	}
	safeErr := sanitizeUpstreamErrorMessage(err.Error())
	setOpsUpstreamError(c, 0, safeErr, "")
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: 0,
		Passthrough:        passthrough,
		Kind:               "request_error",
		Message:            safeErr,
	})

	// Client disconnected: do NOT fail over to another account and do NOT evict
	// this one — the upstream never had a chance to exhibit a fault.
	if errors.Is(err, context.Canceled) || (errors.Is(err, context.DeadlineExceeded) && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return err
	}

	// Transport attempt reached the network path; count as Ollama Cloud activity.
	if s != nil {
		scheduleOllamaCloudUsageActivity(s.deferredService, account)
	}

	// 插件已把请求交给上游时，自动切换账号可能造成重复扣费或重复执行。
	var pluginErr *PluginTransportError
	if errors.As(err, &pluginErr) && pluginErr.RequestSent {
		return err
	}

	errClass := classifyOpenAITransportError(err)
	switch classifyUpstreamTransportError(err) {
	case upstreamTransportReachability:
		// A pool-mode upstream (e.g. a self-hosted cluster restarting) is expected
		// to come back on its own, so reachability failures only fail the attempt
		// over instead of cooling the whole pool account down. Rejected proxy
		// credentials are a local configuration fault and still cool down below.
		if account.IsPoolMode() {
			s.resetOpenAITransportNetworkBackoff(account.ID)
			break
		}
		if errClass.ShortBackoff {
			backoff := s.nextOpenAITransportNetworkBackoff(account.ID, time.Now())
			s.tempUnscheduleOpenAITransportError(ctx, account, safeErr, backoff)
			break
		}
		s.tempUnscheduleOpenAITransportError(ctx, account, safeErr, openAITransportReachabilityCooldown)
	case upstreamTransportProxyAuth:
		s.tempUnscheduleOpenAITransportError(ctx, account, safeErr, openAITransportProxyAuthCooldown)
	default:
		if errClass.ShortBackoff {
			backoff := s.nextOpenAITransportNetworkBackoff(account.ID, time.Now())
			s.tempUnscheduleOpenAITransportError(ctx, account, safeErr, backoff)
			break
		}
		if errClass.Persistent {
			s.resetOpenAITransportNetworkBackoff(account.ID)
		}
	}

	return &UpstreamFailoverError{
		StatusCode:   http.StatusBadGateway,
		ResponseBody: openAITransportFailoverBody,
	}
}

// tempUnscheduleOpenAITransportError marks an account temporarily unschedulable
// after a transport failure, both persistently (DB, survives restart)
// and in-memory (immediate scheduler effect before the DB/account cache propagates).
//
// Log semantics:
//   - "openai.account_temp_unscheduled_transport" — emitted ONLY after a
//     successful DB write (both in-memory + persisted).
//   - "openai.account_temp_unscheduled_transport_memory_only" — emitted when
//     accountRepo is nil (in-memory only; no persistence).
//   - "openai.account_temp_unscheduled_transport_failed" — DB write attempted
//     but returned an error.
func (s *OpenAIGatewayService) tempUnscheduleOpenAITransportError(ctx context.Context, account *Account, safeErr string, duration time.Duration) {
	if s == nil || account == nil {
		return
	}
	if s.cfg != nil && s.cfg.Gateway.DisableOpenAITransportErrorCooldown {
		return
	}
	if duration <= 0 {
		duration = openAITransportProxyAuthCooldown
	}
	until := time.Now().Add(duration)
	reason := "upstream transport error (proxy/network): " + safeErr

	// Immediate in-memory block so this process skips the account until the
	// persisted cooldown is visible on the scheduling Account. Selection is
	// fail-open: empty snapshot/DB cooldown fields drop a stale local block.
	s.BlockAccountScheduling(account, until, "transport_error")

	if s.accountRepo == nil {
		// No DB configured — block is in-memory only; emit a distinct event so
		// operators are not misled into thinking the block survived a restart.
		logger.L().With(zap.String("component", "service.openai_gateway")).Warn(
			"openai.account_temp_unscheduled_transport_memory_only",
			zap.Int64("account_id", account.ID),
			zap.String("account_name", account.Name),
			zap.String("platform", account.Platform),
			zap.Time("until", until),
			zap.Duration("cooldown", duration),
			zap.String("reason", reason),
		)
		return
	}

	bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openAIAccountStateUpdateTimeout)
	defer cancel()
	if err := s.accountRepo.SetTempUnschedulable(bgCtx, account.ID, until, reason); err != nil {
		logger.L().With(zap.String("component", "service.openai_gateway")).Warn(
			"openai.account_temp_unscheduled_transport_failed",
			zap.Int64("account_id", account.ID),
			zap.Error(err),
		)
		return
	}

	// DB write succeeded: both in-memory and persisted.
	logger.L().With(zap.String("component", "service.openai_gateway")).Warn(
		"openai.account_temp_unscheduled_transport",
		zap.Int64("account_id", account.ID),
		zap.String("account_name", account.Name),
		zap.String("platform", account.Platform),
		zap.Time("until", until),
		zap.Duration("cooldown", duration),
		zap.String("reason", reason),
	)
}
