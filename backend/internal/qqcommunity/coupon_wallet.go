package qqcommunity

import (
	"context"
	"database/sql"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/couponwallet"
	"time"
)

// 只在本机 MySQL 钱包和发奖流水共享事务，事件重复会随事务一起回滚。
func issueRewardCoupon(ctx context.Context, tx *transaction, uid int64, scene, event string, at time.Time) error {
	if !tx.mysql {
		return nil
	}
	var template int64
	var days int
	err := tx.raw.QueryRowContext(ctx, "SELECT template_id,valid_days FROM qq_coupon_rules WHERE scene=?", scene).Scan(&template, &days)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return couponwallet.Issue(ctx, tx.raw, uid, template, scene, event, days, at)
}
