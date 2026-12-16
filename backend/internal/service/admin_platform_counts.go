package service

import (
	"context"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/ent/group"
)

// 统计所有未删除记录，独立于列表当前页和筛选条件。
type PlatformCount struct {
	Platform string `json:"platform"`
	Count    int64  `json:"count"`
}

func (s *adminServiceImpl) ListAccountPlatformCounts(ctx context.Context) ([]PlatformCount, error) {
	rows := []PlatformCount{}
	err := s.entClient.Account.Query().Where(account.DeletedAtIsNil()).
		GroupBy(account.FieldPlatform).Aggregate(dbent.As(dbent.Count(), "count")).Scan(ctx, &rows)
	return rows, err
}

func (s *adminServiceImpl) ListGroupPlatformCounts(ctx context.Context) ([]PlatformCount, error) {
	rows := []PlatformCount{}
	err := s.entClient.Group.Query().Where(group.DeletedAtIsNil()).
		GroupBy(group.FieldPlatform).Aggregate(dbent.As(dbent.Count(), "count")).Scan(ctx, &rows)
	return rows, err
}
