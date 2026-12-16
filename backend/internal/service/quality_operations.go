package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrQualityOperationsConflict = errors.New("quality operations configuration changed; refresh and retry")

// QualityOperationsConfig applies to active tests, plan runs, and retries.
type QualityOperationsConfig struct {
	VisualReview         bool  `json:"visual_review"`
	JudgeDailyRequests   int64 `json:"judge_daily_requests"`
	JudgeDailyTokens     int64 `json:"judge_daily_tokens"`
	Version              int64 `json:"version"`
	BudgetEnabled        bool  `json:"budget_enabled"`
	DailyRequests        int64 `json:"daily_requests"`
	DailyTokens          int64 `json:"daily_tokens"`
	AccountDailyRequests int64 `json:"account_daily_requests"`
	AccountDailyTokens   int64 `json:"account_daily_tokens"`
	TokenReservation     int64 `json:"token_reservation"`
	DynamicEnabled       bool  `json:"dynamic_enabled"`
	HealthyRounds        int   `json:"healthy_rounds"`
	HealthyBaseSeconds   int   `json:"healthy_base_seconds"`
	HealthyMaxSeconds    int   `json:"healthy_max_seconds"`
}

func DefaultQualityOperationsConfig() QualityOperationsConfig {
	return QualityOperationsConfig{Version: 1, DailyRequests: 10000, DailyTokens: 10000000, AccountDailyRequests: 200, AccountDailyTokens: 1000000, TokenReservation: 32768, HealthyRounds: 3, HealthyBaseSeconds: 900, HealthyMaxSeconds: 14400}
}
func (c QualityOperationsConfig) Validate() error {
	if c.JudgeDailyRequests < 0 || c.JudgeDailyTokens < 0 {
		return fmt.Errorf("invalid review budget")
	}
	if c.Version < 1 || c.DailyRequests < 0 || c.DailyRequests > 10000000 || c.DailyTokens < 0 || c.DailyTokens > 1000000000000 || c.AccountDailyRequests < 0 || c.AccountDailyRequests > 10000000 || c.AccountDailyTokens < 0 || c.AccountDailyTokens > 1000000000000 {
		return fmt.Errorf("invalid budget limits (0 means unlimited)")
	}
	if c.TokenReservation < 1024 || c.TokenReservation > 10000000 {
		return fmt.Errorf("token reservation must be 1024..10000000")
	}
	if c.HealthyRounds < 1 || c.HealthyRounds > 100 || c.HealthyBaseSeconds < 60 || c.HealthyMaxSeconds < c.HealthyBaseSeconds || c.HealthyMaxSeconds > 86400 {
		return fmt.Errorf("healthy frequency: rounds 1..100, base 60..max, maximum 86400 seconds")
	}
	return nil
}
func (c QualityOperationsConfig) HealthyDelay(streak int) time.Duration {
	if !c.DynamicEnabled || streak < c.HealthyRounds {
		return 0
	}
	delay := c.HealthyBaseSeconds
	for i := c.HealthyRounds; i < streak && delay < c.HealthyMaxSeconds; i++ {
		delay *= 2
	}
	if delay > c.HealthyMaxSeconds {
		delay = c.HealthyMaxSeconds
	}
	return time.Duration(delay) * time.Second
}

type QualityBudgetUsage struct {
	Judge            bool   `json:"judge"`
	EstimatedUSD     string `json:"estimated_usd"`
	UnpricedRequests int64  `json:"unpriced_requests"`
	AccountID        int64  `json:"account_id"`
	Requests         int64  `json:"requests"`
	Tokens           int64  `json:"tokens"`
	UnknownRequests  int64  `json:"unknown_requests"`
}

var ErrQualityBudget = errors.New("检测预算已用完")

type QualityBudgetRepository interface {
	QualityConfig(context.Context) (QualityOperationsConfig, error)
	SetQualityConfig(context.Context, QualityOperationsConfig) error
	ReserveQuality(context.Context, int64, bool) (QualityReservation, error)
	SettleQuality(context.Context, QualityReservation, int64) error
}
type QualityReservation struct {
	EstimatedUSD *float64
	AccountID    int64
	Day          string
	Judge        bool
	Tokens       int64
}

// 仅按已返回的输入输出和站点标准价估算。缺少计量明细或价格时，单独记录未定价请求。
func (r *QualityReservation) estimate(billing *BillingService, model string, input, output int64) {
	price, err := billing.CalculateCost(model, UsageTokens{InputTokens: int(input), OutputTokens: int(output)}, 1)
	if err != nil {
		return
	}
	r.EstimatedUSD = &price.TotalCost
}

type checkMeter struct{ input, output, total int64 }
type checkMeterKey struct{}

func (s *GroupCheckService) SetQualityConfig(ctx context.Context, c QualityOperationsConfig) error {
	if err := c.Validate(); err != nil {
		return invalidCheck(err.Error())
	}
	return s.repo.SetQualityConfig(ctx, c)
}
func (s *GroupCheckService) runMeteredCheck(ctx context.Context, out *GroupCheckResult, prompt string) (*ScheduledTestResult, error) {
	res, err := s.repo.ReserveQuality(ctx, out.AccountID, false)
	if err != nil {
		return nil, err
	}
	var meter checkMeter
	result, err := s.tests.runAccountCheck(context.WithValue(ctx, checkMeterKey{}, &meter), out.AccountID, out.Model, prompt)
	total := max(meter.total, meter.input+meter.output)
	if total > 0 {
		out.Tokens += total
		if meter.input+meter.output == total {
			res.estimate(s.gateway.billingService, out.Model, meter.input, meter.output)
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if settleErr := s.repo.SettleQuality(cleanup, res, total); settleErr != nil {
			return nil, settleErr
		}
	}
	if err != nil {
		return nil, err
	}
	out.Latency += result.LatencyMs
	if result.Status != "success" || strings.TrimSpace(result.ResponseText) == "" {
		return nil, errors.New("上游请求失败或没有返回正文")
	}
	return result, nil
}
