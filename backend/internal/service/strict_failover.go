package service

// 适配 DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0)，沿用本站的选号和单跳账号池兜底。
import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type StrictFailoverConfig struct {
	Enabled bool      `json:"enabled"`
	Tiers   [][]int64 `json:"tiers"`
}

func invalidStrictFailover(message string) error {
	return infraerrors.New(http.StatusBadRequest, "INVALID_STRICT_FAILOVER", message)
}

func validateStrictFailoverShape(cfg StrictFailoverConfig) error {
	if cfg.Enabled && len(cfg.Tiers) == 0 {
		return invalidStrictFailover("at least one non-empty tier is required")
	}
	if len(cfg.Tiers) > 10 {
		return invalidStrictFailover("at most 10 tiers are allowed")
	}
	seen := map[int64]bool{}
	for _, tier := range cfg.Tiers {
		if len(tier) == 0 {
			return invalidStrictFailover("tiers must not be empty")
		}
		for _, id := range tier {
			if id <= 0 || seen[id] {
				return invalidStrictFailover("account IDs must be positive and occur in exactly one tier")
			}
			seen[id] = true
		}
	}
	if len(seen) > 1000 {
		return invalidStrictFailover("at most 1000 accounts are allowed")
	}
	return nil
}

type ModelRoutingPolicy struct {
	Tiers   [][]int64
	Blocked map[int64]bool
}

type modelRoutingReader interface {
	LoadModelRouting(context.Context, int64, string) (ModelRoutingPolicy, error)
}

type continuationOwner struct {
	store    OpenAIWSStateStore
	response string
}

type continuationOwnerKey struct{}
type poolSelectionKey struct{}
type poolSelection struct {
	owner   int64
	tier    int
	ranks   map[int64]int
	blocked map[int64]bool
}

func (p poolSelection) allows(id int64) bool {
	return (p.owner == 0 || p.owner == id) && !p.blocked[id] && p.ranks[id] == p.tier
}

func selectWithRouting[T any](ctx context.Context, repo BatchImageAccountSelectionRepository, groupID *int64, model string, load fallbackGroupLoader,
	selectInGroup func(context.Context, *int64) (T, error)) (T, error) {
	reader, configured := repo.(modelRoutingReader)
	if !configured || ctx.Value(poolSelectionKey{}) != nil {
		return selectWithGroupFallback(ctx, groupID, model, load, selectInGroup)
	}
	return selectWithGroupFallback(ctx, groupID, model, load, func(ctx context.Context, id *int64) (T, error) {
		var group int64
		if id != nil {
			group = *id
		}
		policy, err := reader.LoadModelRouting(ctx, group, model)
		if err != nil {
			var zero T
			return zero, err
		}
		return selectStrictPool(ctx, id, policy, selectInGroup)
	})
}

func selectStrictPool[T any](ctx context.Context, id *int64, policy ModelRoutingPolicy, selectInGroup func(context.Context, *int64) (T, error)) (T, error) {
	pool := poolSelection{blocked: policy.Blocked}
	// 不可重放的续链只允许原凭证，不能因主层恢复而把上一条响应换给其他账号。
	owner, pinned := ctx.Value(continuationOwnerKey{}).(continuationOwner)
	if pinned && (len(policy.Tiers) > 0 || len(policy.Blocked) > 0) {
		accountID, err := owner.store.GetResponseAccount(ctx, derefGroupID(id), owner.response)
		if err != nil {
			var zero T
			return zero, err
		}
		if policy.Blocked[accountID] || (accountID == 0 && len(policy.Tiers) > 0) {
			var zero T
			return zero, ErrNoAvailableAccounts
		}
		if accountID != 0 {
			pool.owner = accountID
			return selectInGroup(context.WithValue(ctx, poolSelectionKey{}, pool), id)
		}
	}
	if len(policy.Tiers) > 0 {
		pool.ranks = make(map[int64]int)
		for i, tier := range policy.Tiers {
			for _, account := range tier {
				pool.ranks[account] = i + 1
			}
		}
	}
	// 未编排账号的 rank 为零，只在手动层级全部不可用后才进入。
	for tier := 1; tier <= len(policy.Tiers); tier++ {
		pool.tier = tier
		value, err := selectInGroup(context.WithValue(ctx, poolSelectionKey{}, pool), id)
		if err == nil || ctx.Err() != nil || (!errors.Is(err, ErrNoAvailableAccounts) && !errors.Is(err, ErrNoAvailableCompactAccounts) && !errors.Is(err, ErrBatchImageNoAccountAvailable)) {
			return value, err
		}
		if invalid, ok := ctx.Value(groupFallbackEvidenceKey{}).(*atomic.Bool); ok && invalid.Load() {
			return value, err
		}
	}
	pool.tier = 0
	return selectInGroup(context.WithValue(ctx, poolSelectionKey{}, pool), id)
}
