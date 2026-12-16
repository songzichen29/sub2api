package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type rotationStore struct {
	APIKeyRepository
	row APIKey
}

func (r *rotationStore) GetByID(_ context.Context, id int64) (*APIKey, error) {
	if id != r.row.ID {
		return nil, ErrAPIKeyNotFound
	}
	key := r.row
	return &key, nil
}
func (r *rotationStore) RotateSecret(_ context.Context, id, uid int64, old, raw string) error {
	if id != r.row.ID || uid != r.row.UserID || r.row.Key != old {
		return ErrAPIKeyNotFound
	}
	r.row.Key = APIKeyStoredValue(raw)
	return nil
}
func (r *rotationStore) CredentialMatches(_ context.Context, id int64, raw string) (bool, error) {
	return id == r.row.ID && r.row.Key == APIKeyStoredValue(raw), nil
}

func TestKeyRotationRejectsStaleCachedAndJudgeCredentials(t *testing.T) {
	ctx := context.Background()
	const previous = "sk-example-of-a-legacy-key"
	store := &rotationStore{row: APIKey{ID: 11, UserID: 9, Key: previous, QuotaUsed: 3}}
	svc := APIKeyService{cfg: &config.Config{}, apiKeyRepo: store}
	require.Equal(t, previous, DisplayAPIKey(store.row.Key))
	_, err := svc.Regenerate(ctx, 11, 8)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	require.Equal(t, previous, store.row.Key)
	key, err := svc.Regenerate(ctx, 11, 9)
	require.NoError(t, err)
	require.Equal(t, 3.0, key.QuotaUsed)
	require.NotEqual(t, previous, key.Key)
	require.Equal(t, MaskAPIKey(key.Key), DisplayAPIKey(store.row.Key))
	require.Equal(t, APIKeyCacheDigest(key.Key), APIKeyCacheDigest(store.row.Key))
	require.NoError(t, svc.validateCachedCredential(ctx, 11, key.Key))
	require.ErrorIs(t, svc.validateCachedCredential(ctx, 11, previous), ErrAPIKeyNotFound)
	_, err = svc.GetByKey(ctx, store.row.Key)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
	judge := judgeCredential(&store.row)
	_, err = svc.GetByKey(ctx, judge)
	require.NoError(t, err)
	_, err = svc.Regenerate(ctx, 11, 9)
	require.NoError(t, err)
	require.ErrorIs(t, svc.validateCachedCredential(ctx, 11, key.Key), ErrAPIKeyNotFound)
	_, err = svc.GetByKey(ctx, judge)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)
}

type fallbackGroups struct {
	GroupRepository
	groups map[int64]*Group
}

func (r fallbackGroups) GetByID(_ context.Context, id int64) (*Group, error) {
	return r.groups[id], nil
}

type fallbackSubscriptions struct {
	UserSubscriptionRepository
	items []UserSubscription
}

func (r fallbackSubscriptions) GetByID(_ context.Context, id int64) (*UserSubscription, error) {
	for _, item := range r.items {
		if item.ID == id {
			return &item, nil
		}
	}
	return nil, ErrSubscriptionNotFound
}
func (r fallbackSubscriptions) ListActiveByUserID(_ context.Context, uid int64) ([]UserSubscription, error) {
	return r.items, nil
}

func TestKeyFallbackRequiresMatchingSubscription(t *testing.T) {
	ctx := context.Background()
	user := &User{ID: 22}
	primary, backup, subID := int64(1), int64(2), int64(3)
	target := &Group{ID: backup, Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription}
	sub := UserSubscription{ID: subID, UserID: user.ID, GroupID: backup, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(time.Hour)}
	another := sub
	another.ID++
	repo := fallbackSubscriptions{items: []UserSubscription{sub, another}}
	svc := APIKeyService{groupRepo: fallbackGroups{groups: map[int64]*Group{primary: {ID: primary, Platform: PlatformOpenAI}, backup: target}}, userSubRepo: repo}
	_, _, err := svc.keyFallbackTarget(ctx, user, &primary, &backup, nil)
	require.ErrorIs(t, err, ErrSubscriptionSelectionRequired)
	group, selected, err := svc.keyFallbackTarget(ctx, user, &primary, &backup, &subID)
	require.NoError(t, err)
	require.Equal(t, backup, *group)
	require.Equal(t, subID, *selected)
	target.Platform = PlatformAnthropic
	_, _, err = svc.keyFallbackTarget(ctx, user, &primary, &backup, &subID)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	target.Platform = PlatformOpenAI
	repo.items[0].UserID++
	_, _, err = svc.keyFallbackTarget(ctx, user, &primary, &backup, &subID)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	repo.items[0].UserID = user.ID
	repo.items[0].ExpiresAt = time.Now().Add(-time.Minute)
	_, _, err = svc.keyFallbackTarget(ctx, user, &primary, &backup, &subID)
	require.ErrorIs(t, err, ErrSubscriptionNotFound)
}

func TestPrivateCouponOwnership(t *testing.T) {
	svc := CouponService{}
	c := &Coupon{OwnerID: 4, Status: CouponStatusActive, Scope: CouponScopeBalance}
	require.ErrorIs(t, svc.validateCoupon(context.Background(), c, 3, 5, "balance"), ErrCouponInvalid)
	require.NoError(t, svc.validateCoupon(context.Background(), c, 4, 5, "balance"))
}
