//go:build unit

package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type poolRetryAccountRepo struct {
	openAIImagesFailoverAccountRepo
	upstream      *astraProCapturedUpstream
	cooldownAfter []int
}

func (r *poolRetryAccountRepo) SetModelRateLimit(context.Context, int64, string, time.Time, ...string) error {
	_, ids, _ := r.upstream.snapshot()
	r.cooldownAfter = append(r.cooldownAfter, len(ids))
	return nil
}

func TestPoolModeResponsesRetryBeforeCooldown(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const unavailable = `{"error":{"message":"temporarily unavailable"}}`
	for _, tc := range []struct {
		name                    string
		status, limit, failures int
		codes                   []any
		body                    string
		wantIDs                 []int64
		wantCooldowns           int
	}{
		{"recover", 503, 2, 2, []any{503}, unavailable, []int64{1, 1, 1}, 0},
		{"exhaust", 503, 2, 3, []any{503}, unavailable, []int64{1, 1, 1, 2}, 1},
		{"disabled", 503, 0, 1, []any{503}, unavailable, []int64{1, 2}, 1},
		{"unlisted", 503, 2, 1, []any{429}, unavailable, []int64{1, 2}, 1},
		{"custom_status", 409, 1, 1, []any{409}, unavailable, []int64{1, 1}, 0},
		{"default_403", 403, 1, 1, nil, astraProForbiddenResponse, []int64{1, 1}, 0},
		{"empty_list", 403, 2, 1, []any{}, astraProForbiddenResponse, []int64{1, 2}, 0},
		{"missing_model", 401, 2, 1, nil, `{"error":{"code":"model_not_found"}}`, []int64{1, 2}, 0},
		{"revoked", 401, 2, 1, nil, `{"error":{"code":"token_revoked"}}`, []int64{1, 2}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
				Credentials: map[string]any{"api_key": "test", "pool_mode": true, "pool_mode_retry_count": tc.limit,
					"temp_unschedulable_enabled": true,
					"temp_unschedulable_rules":   []any{map[string]any{"error_code": float64(503), "keywords": []any{"unavailable"}, "duration_minutes": float64(5)}},
				}}
			if tc.codes != nil {
				pool.Credentials["pool_mode_retry_status_codes"] = tc.codes
			}
			other := pool
			other.ID, other.Priority = 2, 1
			other.Credentials = map[string]any{"api_key": "other"}
			repo := &poolRetryAccountRepo{openAIImagesFailoverAccountRepo: openAIImagesFailoverAccountRepo{accounts: []service.Account{pool, other}}}
			limits := service.NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
			var answers []*http.Response
			for i := 0; i < tc.failures; i++ {
				answers = append(answers, poolRetryTestResponse(tc.status, "application/json", tc.body))
			}
			upstream := newAstraProCapturedUpstream(append(answers, astra200())...)
			repo.upstream = upstream
			h := newOpenAIResponsesTestHandlerWithRepo(t, upstream, repo, limits)
			c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
			h.Responses(c)
			_, ids, bodies := upstream.snapshot()
			require.Equal(t, tc.wantIDs, ids, rec.Body.String())
			require.Len(t, repo.cooldownAfter, tc.wantCooldowns)
			if tc.wantCooldowns != 0 {
				require.Equal(t, tc.failures, repo.cooldownAfter[0])
			}
			require.Equal(t, http.StatusOK, rec.Code)
			require.True(t, gjson.ValidBytes(rec.Body.Bytes()))
			require.Equal(t, "completed", gjson.GetBytes(rec.Body.Bytes(), "status").String())
			for i, id := range ids {
				if id == 1 {
					require.Equal(t, bodies[0], bodies[i])
				}
			}
		})
	}
}

func TestPoolModeMessagesRetriesAfterHeartbeatOnly(t *testing.T) {
	accounts := preContentAccounts(2)
	accounts[0].Credentials["pool_mode"] = true
	accounts[0].Credentials["pool_mode_retry_count"] = 1
	accounts[0].Credentials["pool_mode_retry_status_codes"] = []any{502}
	rec, upstream := serveMessagesScenario(t, preContentFailoverScenario{
		accounts: accounts,
		respond: func(call int) (*http.Response, error) {
			if call == 1 {
				return preContentStallThenFail(preContentHandlerFailed), nil
			}
			return preContentSSEResponse(io.NopCloser(strings.NewReader(preContentHandlerSuccess))), nil
		},
	})
	require.Equal(t, []int64{9201, 9201}, upstream.hits)
	body := rec.Body.String()
	require.Contains(t, body, "event: ping")
	require.Equal(t, 1, strings.Count(body, "event: message_start"))
	require.Contains(t, body, "event: message_stop")
	require.NotContains(t, body, "event: error")
}

func TestPoolModeEmbeddingsRetriesBeforeSwitch(t *testing.T) {
	pool := service.Account{ID: 7, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "test", "pool_mode": true, "pool_mode_retry_count": 1}}
	const success = `{"object":"list","data":[{"embedding":[0.125]}],"usage":{"prompt_tokens":2,"total_tokens":2}}`
	upstream := newAstraProCapturedUpstream(poolRetryTestResponse(429, "application/json", `{"error":{"message":"busy"}}`), poolRetryTestResponse(200, "application/json", success))
	h := newOpenAIResponsesTestHandlerWithRepo(t, upstream, openAIImagesFailoverAccountRepo{accounts: []service.Account{pool}}, nil)
	c, rec := newOpenAIResponsesFailoverTestContext(t, nil)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"model":"text-embedding-3-small","input":"hello"}`))
	h.Embeddings(c)
	_, ids, _ := upstream.snapshot()
	require.Equal(t, []int64{7, 7}, ids)
	require.JSONEq(t, success, rec.Body.String())
}

func TestPoolModeClientCancellationStopsReplay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	upstream := &openAIResponsesFailoverCancelUpstream{onFirstDo: cancel}
	pool := service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true,
		Credentials: map[string]any{"api_key": "test", "pool_mode": true, "pool_mode_retry_status_codes": []any{520}}}
	h := newOpenAIResponsesTestHandlerWithRepo(t, upstream, openAIImagesFailoverAccountRepo{accounts: []service.Account{pool}}, nil)
	c, rec := newOpenAIResponsesFailoverTestContext(t, ctx)
	h.Responses(c)
	require.Equal(t, []int64{1}, upstream.calls())
	require.Equal(t, statusClientClosedRequest, c.Writer.Status())
	require.Empty(t, rec.Body.String())
}

func TestPoolModeAnthropicRetriesPreserveMappingAndBillOnce(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses"} {
		t.Run(path, func(t *testing.T) {
			account := poolAnthropicAccount(42501, 41011, 0)
			account.Credentials["pool_mode"] = true
			account.Credentials["pool_mode_retry_count"] = 1
			account.Credentials["pool_mode_retry_status_codes"] = []any{503}
			h := newCompositePoolMessagesHarness(t, []*service.Account{account})
			h.gwUpstream.respond = func(_ compositePoolUpstreamCall, i int) *http.Response {
				if i == 0 {
					return poolRetryTestResponse(503, "application/json", `{"error":{"message":"pool busy"}}`)
				}
				if path == "/v1/messages" {
					return anthropicMessagesOKResponse()
				}
				return anthropicMessagesSSEStreamResponse()
			}
			body, serve := poolMessagesBody(), h.handler.Messages
			switch path {
			case "/v1/chat/completions":
				body, serve = poolChatCompletionsBody(), h.handler.ChatCompletions
			case "/v1/responses":
				body, serve = poolResponsesBody(), h.handler.Responses
			}
			c, rec := h.newRequest(t, path, body, service.PlatformAnthropic, service.PlatformKimi)
			serve(c)
			calls := h.gwUpstream.snapshot()
			require.Len(t, calls, 2, rec.Body.String())
			for _, call := range calls {
				require.Equal(t, account.ID, call.AccountID)
				require.Equal(t, "claude-sonnet-4-5", gjson.GetBytes(call.Body, "model").String())
			}
			require.Equal(t, http.StatusOK, rec.Code)
			require.NotContains(t, rec.Body.String(), "pool busy")
			require.Len(t, h.usageRepo.snapshot(), 1)
		})
	}
}

func TestPoolModeAnthropicStreamRetriesBeforeOutput(t *testing.T) {
	for _, tc := range []struct {
		errorType string
		status    int
	}{{"overloaded_error", 529}, {"rate_limit_error", 429}} {
		t.Run(tc.errorType, func(t *testing.T) {
			account := poolAnthropicAccount(42502, 41011, 0)
			account.Credentials["pool_mode"] = true
			account.Credentials["pool_mode_retry_count"] = 1
			account.Credentials["pool_mode_retry_status_codes"] = []any{tc.status}
			h := newCompositePoolMessagesHarness(t, []*service.Account{account})
			h.gwUpstream.respond = func(_ compositePoolUpstreamCall, i int) *http.Response {
				if i == 0 {
					frame := `{"type":"error","error":{"type":"` + tc.errorType + `","message":"pool busy"}}`
					return poolRetryTestResponse(200, "text/event-stream", "event: error\ndata: "+frame+"\n\n")
				}
				return anthropicMessagesSSEStreamResponse()
			}
			stream := strings.Replace(poolMessagesBody(), `"stream":false`, `"stream":true`, 1)
			c, rec := h.newRequest(t, "/v1/messages", stream, service.PlatformAnthropic, service.PlatformKimi)
			h.handler.Messages(c)
			require.Len(t, h.gwUpstream.snapshot(), 2, rec.Body.String())
			require.Equal(t, 1, strings.Count(rec.Body.String(), "event: message_start"))
			require.NotContains(t, rec.Body.String(), "pool busy")
			require.Len(t, h.usageRepo.snapshot(), 1)
		})
	}
}

func TestPoolModeStopsAfter503Budget(t *testing.T) {
	account := poolKimiAccount(42601, 41011, 0)
	account.Credentials["pool_mode"] = true
	account.Credentials["pool_mode_retry_count"] = 1
	account.Credentials["pool_mode_retry_status_codes"] = []any{503}
	h := newCompositePoolMessagesHarness(t, []*service.Account{account})
	h.openAIUpstream.respond = func(_ compositePoolUpstreamCall, _ int) *http.Response {
		return poolRetryTestResponse(503, "application/json", `{"error":{"message":"still busy"}}`)
	}
	c, rec := h.newRequest(t, "/v1/chat/completions", poolChatCompletionsBody(), service.PlatformAnthropic, service.PlatformKimi)
	h.handler.ChatCompletions(c)
	require.Len(t, h.openAIUpstream.snapshot(), 2)
	require.GreaterOrEqual(t, rec.Code, 400)
	require.True(t, gjson.ValidBytes(rec.Body.Bytes()), rec.Body.String())
	require.Empty(t, h.usageRepo.snapshot())
}
