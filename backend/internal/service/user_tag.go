// Adapted from DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0).
package service

import "context"

type UserTag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type UserTagConfig struct {
	UserTag
	Members int64             `json:"members"`
	Rates   map[int64]float64 `json:"rates"`
}

type UserTagRepository interface {
	Members(context.Context, int64) ([]TagMember, error)
	List(context.Context) ([]UserTagConfig, error)
	Delete(ctx context.Context, id int64) error
	Save(ctx context.Context, id int64, name, color string) (UserTag, error)
	SetMembers(ctx context.Context, id int64, users []int64, add bool) error
	SetRate(ctx context.Context, tagID, groupID int64, rate *float64) error
}

type TagMember struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

// 将一次认证可能使用的计费组放在同一条 SQL 中读取。重试、异步扣费不再读取变化中的标签。
type requestGroupRates struct {
	userID int64
	rates  map[int64]float64
}
type requestGroupRatesKey struct{}

type requestRateReader interface {
	RequestRates(context.Context, int64, []int64) (map[int64]float64, error)
}

func (s *APIKeyService) FreezeGroupRates(ctx context.Context, key *APIKey) (context.Context, error) {
	reader, ok := s.userGroupRateRepo.(requestRateReader)
	if !ok || key.Group == nil {
		return ctx, nil
	}
	ids := []int64{key.Group.ID}
	for _, id := range []*int64{key.FallbackGroupID, key.Group.FallbackGroupID, key.Group.FallbackGroupIDOnInvalidRequest} {
		if id != nil {
			ids = append(ids, *id)
		}
	}
	rates, err := reader.RequestRates(ctx, key.UserID, ids)
	if err != nil {
		return ctx, err
	}
	if _, ok := rates[key.Group.ID]; !ok {
		return ctx, ErrGroupNotFound
	}
	key.requestRates = &requestGroupRates{userID: key.UserID, rates: rates}
	return context.WithValue(ctx, requestGroupRatesKey{}, key.requestRates), nil
}

func (s *requestGroupRates) lookup(userID, groupID int64) (float64, bool) {
	if s == nil || s.userID != userID {
		return 0, false
	}
	rate, ok := s.rates[groupID]
	return rate, ok
}

func frozenGroupRate(ctx context.Context, userID, groupID int64) (float64, bool) {
	prices, _ := ctx.Value(requestGroupRatesKey{}).(*requestGroupRates)
	return prices.lookup(userID, groupID)
}
