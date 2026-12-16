package service

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

type apiKeyGroupFallbackContextKey struct{}
type apiKeyGroupFallbackAttemptContextKey struct{}

type apiKeyGroupFallbackRouting struct {
	primaryGroupID       int64
	service              *APIKeyService
	subscriptions        *SubscriptionService
	fallbackGroup        *Group
	apiKey               *APIKey
	billingAdmission     func(context.Context, *APIKey) (*UserSubscription, error)
	concurrencyAdmission func(context.Context, *Group) error
	reservationAdmission func(context.Context, *APIKey, *UserSubscription) error
	subscription         *UserSubscription
	billingAdmitted      bool
	reservation          *InflightReservation
}

func isAPIKeyFallbackActive(apiKey *APIKey) bool {
	return apiKey != nil && apiKey.GroupID != nil && apiKey.FallbackGroupID != nil &&
		*apiKey.GroupID > 0 && *apiKey.GroupID == *apiKey.FallbackGroupID
}

func activateAPIKeyFallbackRouting(ctx context.Context, fallbackGroupID int64) bool {
	if ctx == nil || fallbackGroupID <= 0 {
		return false
	}
	routing, ok := ctx.Value(apiKeyGroupFallbackContextKey{}).(*apiKeyGroupFallbackRouting)
	if !ok || routing.apiKey == nil || routing.fallbackGroup == nil ||
		routing.fallbackGroup.ID != fallbackGroupID {
		return false
	}

	// APIKeyService materializes a fresh APIKey for every authenticated request,
	// so changing these pointers is request-local and cannot pollute the auth cache.
	// Mutate the group object already held in the request context as well. This
	// makes group-level RPM/concurrency and downstream context lookups observe the
	// same effective group without requiring every handler to replace its context.
	if contextGroup, ok := ctx.Value(ctxkey.Group).(*Group); ok && contextGroup != nil {
		*contextGroup = *routing.fallbackGroup
	}
	// Keep the original GroupID pointer. Parsed request structures and other
	// request-local objects may already reference it; replacing the pointer would
	// leave them observing the primary group after fallback activation.
	if routing.apiKey.GroupID != nil {
		*routing.apiKey.GroupID = fallbackGroupID
	}
	// Keep the canonical fallback object on the API key. Besides making pointer
	// identity predictable for callers, this avoids retaining a partially hydrated
	// primary-group object for pricing and subscription decisions.
	routing.apiKey.Group = routing.fallbackGroup
	routing.apiKey.SubscriptionID = routing.apiKey.FallbackSubscriptionID
	routing.apiKey.fallbackSubscription = routing.subscription

	// The auth snapshot caches the primary (user, group) RPM override. It must not
	// leak into fallback billing; nil makes the billing service resolve the override
	// for the routed group from its own cache/repository.
	if routing.apiKey.User != nil && routing.apiKey.User.UserGroupRPMOverride != nil {
		userCopy := *routing.apiKey.User
		userCopy.UserGroupRPMOverride = nil
		routing.apiKey.User = &userCopy
	}
	return true
}

func (s *APIKeyService) keyFallbackTarget(ctx context.Context, user *User, primary, target, selected *int64) (*int64, *int64, error) {
	if target == nil || *target == 0 {
		if selected != nil {
			return nil, nil, ErrGroupNotAllowed
		}
		return nil, nil, nil
	}
	if primary == nil || *primary == *target || *target < 0 {
		return nil, nil, ErrGroupNotAllowed
	}
	source, err := s.groupRepo.GetByID(ctx, *primary)
	if err != nil {
		return nil, nil, err
	}
	group, err := s.groupRepo.GetByID(ctx, *target)
	if err != nil {
		return nil, nil, err
	}
	if source.Platform != group.Platform || group.Platform == PlatformComposite || !group.IsActive() {
		return nil, nil, ErrGroupNotAllowed
	}
	sub, err := s.resolveKeySubscription(ctx, user, target, selected)
	if err != nil {
		return nil, nil, err
	}
	return target, sub, nil
}

// 主分组不可用才查询备用分组的最新权限。缓存快照中的 ID 指针不能在请求间共享修改。
func (s *APIKeyService) WithKeyFallback(ctx context.Context, k *APIKey, subs *SubscriptionService) context.Context {
	if k.FallbackGroupID == nil || k.GroupID == nil || k.Group == nil || *k.GroupID == *k.FallbackGroupID {
		return ctx
	}
	id := *k.GroupID
	k.GroupID = &id
	return context.WithValue(ctx, apiKeyGroupFallbackContextKey{}, &apiKeyGroupFallbackRouting{
		primaryGroupID: id, apiKey: k, service: s, subscriptions: subs,
	})
}

func (r *apiKeyGroupFallbackRouting) eligible(ctx context.Context, model string) (*Group, error) {
	k := r.apiKey
	target, err := r.service.groupRepo.GetByID(ctx, *k.FallbackGroupID)
	if err != nil {
		return nil, err
	}
	if !target.IsActive() || target.Platform == PlatformComposite || target.Platform != k.Group.Platform ||
		(target.ClaudeCodeOnly && !IsClaudeCodeClient(ctx)) || !target.ModelAllowlist.Allows(model) {
		return nil, ErrGroupNotAllowed
	}
	user, err := r.service.userRepo.GetByID(ctx, k.UserID)
	if err != nil {
		return nil, err
	}
	sub, err := r.service.resolveKeySubscription(ctx, user, &target.ID, k.FallbackSubscriptionID)
	if err != nil {
		return nil, err
	}
	k.FallbackSubscriptionID = sub
	r.fallbackGroup = target
	return target, nil
}
