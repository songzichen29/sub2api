package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type tagRateTestRepo struct {
	UserGroupRateRepository
	current float64
	ids     []int64
}

func (r *tagRateTestRepo) RequestRates(_ context.Context, _ int64, ids []int64) (map[int64]float64, error) {
	r.ids = ids
	return map[int64]float64{1: r.current, 2: 0.7}, nil
}

func TestUserTagPriceRemainsFrozenThroughBilling(t *testing.T) {
	primary, fallback := int64(1), int64(2)
	user := &User{ID: 7}
	key := &APIKey{User: user, UserID: user.ID, GroupID: &primary, Group: &Group{ID: primary, RateMultiplier: 1.2, FallbackGroupIDOnInvalidRequest: &fallback}}
	repo := &tagRateTestRepo{current: 0.8}
	keys := &APIKeyService{userGroupRateRepo: repo}
	ctx, err := keys.FreezeGroupRates(context.Background(), key)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, repo.ids)
	queued := *key
	repo.current = 0.5
	_, err = keys.FreezeGroupRates(context.Background(), key)
	require.NoError(t, err)
	gateway := &GatewayService{}
	text, image, _ := gateway.recordUsageMultipliers(context.Background(), &queued, user, time.Now())
	require.Equal(t, 0.8, text)
	require.Equal(t, 0.8, image)
	held, _ := (inflightEstimateDeps{}).rates(ctx, &queued, time.Now())
	require.Equal(t, text, held)
	require.Equal(t, text, gateway.ResolveUserGroupRateMultiplier(ctx, user.ID, primary, 1.2))
	require.Equal(t, 1.2, gateway.ResolveUserGroupRateMultiplier(ctx, 8, primary, 1.2))
	queued.GroupID = &fallback
	queued.Group = &Group{ID: 2, RateMultiplier: 1.1, ImageRateIndependent: true, ImageRateMultiplier: 0.4}
	text, image, _ = gateway.recordUsageMultipliers(context.Background(), &queued, user, time.Now())
	require.Equal(t, 0.7, text)
	require.Equal(t, 0.4, image)
}
