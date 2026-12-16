package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestStrictRoutingModelHoldAndWait(t *testing.T) {
	policy := ModelRoutingPolicy{Tiers: [][]int64{{1}, {2, 3}}, Blocked: map[int64]bool{1: true, 2: true}}
	accounts := []Account{{ID: 4}, {ID: 1}, {ID: 2}, {ID: 3}}
	ctx := context.Background()
	pick := func(ctx context.Context, _ *int64) (int64, error) {
		list := filterFallbackAccounts(ctx, accounts)
		if len(list) == 0 {
			return 0, ErrNoAvailableAccounts
		}
		return list[0].ID, nil
	}
	id, err := selectStrictPool(ctx, nil, policy, pick)
	require.NoError(t, err)
	require.EqualValues(t, 3, id)
	policy.Blocked[3] = true
	id, err = selectStrictPool(ctx, nil, policy, pick)
	require.NoError(t, err)
	require.EqualValues(t, 4, id)
	delete(policy.Blocked, 1)
	id, err = selectStrictPool(ctx, nil, policy, pick)
	require.NoError(t, err)
	require.EqualValues(t, 1, id)
	wait := errors.New("waiting")
	calls := 0
	_, err = selectStrictPool(ctx, nil, policy, func(context.Context, *int64) (int64, error) { calls++; return 0, wait })
	require.ErrorIs(t, err, wait)
	require.Equal(t, 1, calls)
	require.Error(t, validateStrictFailoverShape(StrictFailoverConfig{Enabled: true, Tiers: [][]int64{{1}, {1}}}))
}

func TestModelCheckIsolationAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	c := ModelCheck{Interval: 60, Cooldown: 30, Recovery: 2}
	c.Record("degraded", now)
	require.False(t, c.Blocked)
	c.AutoIsolate = true
	c.Record("error", now)
	require.False(t, c.Blocked)
	c.Record("degraded", now)
	require.True(t, c.Blocked)
	require.Equal(t, now.Add(30*time.Minute), c.NextRun)
	c.Record("normal", c.NextRun)
	require.True(t, c.Blocked)
	require.Equal(t, 1, c.Passes)
	c.Record("unknown", c.NextRun)
	require.True(t, c.Blocked)
	require.Zero(t, c.Passes)
	c.Record("normal", c.NextRun)
	c.Record("normal", c.NextRun)
	require.False(t, c.Blocked)
	require.Zero(t, c.Passes)
}

type strictTestAccountRepo struct {
	stubOpenAIAccountRepo
	policy ModelRoutingPolicy
}

func (r *strictTestAccountRepo) LoadModelRouting(_ context.Context, _ int64, model string) (ModelRoutingPolicy, error) {
	out := r.policy
	if model != "gpt-5" {
		out.Blocked = nil
	}
	return out, nil
}

func TestStrictRoutingOpenAIPool(t *testing.T) {
	ctx := context.Background()
	gid := int64(23)
	repo := &strictTestAccountRepo{}
	for _, id := range []int64{3, 2, 1} {
		repo.accounts = append(repo.accounts, Account{ID: id, GroupIDs: []int64{gid}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 2, Priority: int(4 - id)})
	}
	repo.policy = ModelRoutingPolicy{Tiers: [][]int64{{1}, {2}}, Blocked: map[int64]bool{1: true}}
	svc := &OpenAIGatewayService{accountRepo: repo, cfg: newOpenAIWSV2TestConfig(), openaiWSStateStore: NewOpenAIWSStateStore(nil)}
	pick, err := svc.SelectAccountForModel(ctx, &gid, "", "gpt-5")
	require.NoError(t, err)
	require.EqualValues(t, 2, pick.ID)
	pick, err = svc.SelectAccountForModel(ctx, &gid, "", "gpt-5.1")
	require.NoError(t, err)
	require.EqualValues(t, 1, pick.ID)
	pick, err = svc.SelectAccountForModelWithExclusions(ctx, &gid, "", "gpt-5", map[int64]struct{}{2: {}})
	require.NoError(t, err)
	require.EqualValues(t, 3, pick.ID)
	require.NoError(t, svc.openaiWSStateStore.BindResponseAccount(ctx, gid, "resp_prev_1", 2, time.Hour))
	continuation := context.WithValue(ctx, continuationOwnerKey{}, continuationOwner{svc.openaiWSStateStore, "resp_prev_1"})
	pick, err = svc.SelectAccountForModel(continuation, &gid, "", "gpt-5.1")
	require.NoError(t, err)
	require.EqualValues(t, 2, pick.ID)
	repo.policy.Blocked[2] = true
	_, err = svc.SelectAccountForModel(continuation, &gid, "", "gpt-5")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
}

func TestQualityBudgetFrequencyAndCost(t *testing.T) {
	cfg := DefaultQualityOperationsConfig()
	require.NoError(t, cfg.Validate())
	require.Zero(t, cfg.HealthyDelay(5))
	cfg.DynamicEnabled = true
	require.Zero(t, cfg.HealthyDelay(2))
	require.Equal(t, 15*time.Minute, cfg.HealthyDelay(3))
	require.Equal(t, 30*time.Minute, cfg.HealthyDelay(4))
	require.Equal(t, 4*time.Hour, cfg.HealthyDelay(100))
	res := QualityReservation{}
	billing := NewBillingService(&config.Config{}, nil)
	res.estimate(billing, "gpt-5", 1000, 500)
	require.NotNil(t, res.EstimatedUSD)
	require.Positive(t, *res.EstimatedUSD)
}

func TestQualityCapabilityBankThresholdAndReplay(t *testing.T) {
	cfg, err := ParseQualityCapabilityConfig(`{"version":1,"samples":3,"required_passes":2,"families":["candy","state","instructions"]}`)
	require.NoError(t, err)
	questions := qualityCapabilityQuestions(cfg, 17)
	require.Len(t, questions, 3)
	require.Equal(t, questions, qualityCapabilityQuestions(cfg, 17))
	require.NotEqual(t, questions, qualityCapabilityQuestions(cfg, 41))
	_, err = ParseQualityCapabilityConfig(`{"version":1,"samples":1,"required_passes":2,"families":["state"]}`)
	require.Error(t, err)
	numeric := QualityCapabilityQuestion{Expected: "-3", Match: "number"}
	require.True(t, qualityCapabilityAnswerMatches(numeric, " -03 "))
	require.False(t, qualityCapabilityAnswerMatches(numeric, "-3 or 3"))
}
