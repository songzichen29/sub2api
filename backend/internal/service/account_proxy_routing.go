package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"log/slog"
	"time"
)

type AccountProxyPool struct {
	IDs   []int64 `json:"ids"`
	Limit int     `json:"limit"`
}
type ProxyPoolUsage struct {
	ProxyID  int64 `json:"proxy_id"`
	Active   int64 `json:"active"`
	Requests int64 `json:"requests"`
}
type AccountProxyRouter interface {
	ReserveProxy(context.Context, int64, AccountProxyPool, string) (*Proxy, error)
	ReleaseProxy(context.Context, int64, int64, string) error
}

func (a *Account) ProxyPool() (AccountProxyPool, error) {
	var pool AccountProxyPool
	if a == nil || a.Extra["proxy_pool"] == nil {
		return pool, nil
	}
	raw, err := json.Marshal(a.Extra["proxy_pool"])
	if err != nil {
		return pool, err
	}
	if err = json.Unmarshal(raw, &pool); err != nil {
		return pool, err
	}
	if len(pool.IDs) < 2 || len(pool.IDs) > 64 || pool.Limit < 1 || pool.Limit > 100000 {
		return pool, infraerrors.BadRequest("INVALID_PROXY_POOL", "选择 2–64 个代理并设置有效的单出口并发上限")
	}
	return pool, nil
}
func (s *adminServiceImpl) validateProxyPool(ctx context.Context, a *Account) error {
	pool, err := a.ProxyPool()
	if err != nil {
		return err
	}
	seen := make(map[int64]bool)
	for _, id := range pool.IDs {
		if id <= 0 || seen[id] {
			return infraerrors.BadRequest("INVALID_PROXY_POOL", "出口无效或重复")
		}
		seen[id] = true
		proxy, err := s.proxyRepo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if !proxy.IsActive() || proxy.IsExpired(time.Now()) {
			return infraerrors.BadRequest("INVALID_PROXY_POOL", "代理未启用或已过期")
		}
	}
	return nil
}

// 使用请求私有的账号副本。嵌套协议转换共享租约，WS 在整个连接期间保持同一出口。
func leaseProxy(ctx context.Context, repo AccountRepository, a **Account) (func(), error) {
	source := *a
	if source == nil || source.proxyLeased || source.Extra["proxy_pool"] == nil {
		return nil, nil
	}
	cfg, err := source.ProxyPool()
	if err != nil {
		return nil, err
	}
	router, ok := repo.(AccountProxyRouter)
	if !ok {
		return nil, errors.New("proxy pool storage unavailable")
	}
	requestID := generateRequestID()
	proxy, err := router.ReserveProxy(ctx, source.ID, cfg, requestID)
	if err != nil {
		return nil, fmt.Errorf("proxy pool %d: %w", source.ID, err)
	}
	routed := *source
	routed.ProxyID, routed.Proxy, routed.proxyLeased = &proxy.ID, proxy, true
	*a = &routed
	return func() {
		done, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := router.ReleaseProxy(done, source.ID, proxy.ID, requestID); err != nil {
			slog.Warn("proxy_slot_release_failed", "account_id", source.ID, "proxy_id", proxy.ID, "error", err)
		}
	}, nil
}

func (s *ConcurrencyService) ProxyPoolUsage(ctx context.Context, a *Account) ([]ProxyPoolUsage, error) {
	cfg, err := a.ProxyPool()
	if err != nil {
		return nil, err
	}
	repo, ok := s.cache.(interface {
		ProxyPoolUsage(context.Context, int64, []int64) ([]ProxyPoolUsage, error)
	})
	if !ok {
		return nil, errors.New("proxy usage cache unavailable")
	}
	return repo.ProxyPoolUsage(ctx, a.ID, cfg.IDs)
}
