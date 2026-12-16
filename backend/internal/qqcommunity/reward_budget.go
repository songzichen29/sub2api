package qqcommunity

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

var ErrRewardBudget = errors.New("今日余额奖励预算已用尽，请明天再试；本次未发奖、未扣抽奖次数")

// 适配 DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0)。MySQL 在 BeginTx 持有 qqc_transaction_lock，
// 检查与发奖共享同一事务，整批抽奖中前一笔写入对下一笔可见。
func checkRewardBudget(ctx context.Context, tx *transaction, c Config, amount float64, at time.Time) error {
	if c.RewardBudgetDaily == nil || amount <= 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, c.AppID); err != nil {
		return err
	}
	local := at.In(checkinZone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, checkinZone)
	var spent string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM qqc_rewards WHERE app_id=$1 AND created_at >= $2 AND created_at < $3`, c.AppID, start, start.AddDate(0, 0, 1)).Scan(&spent); err != nil {
		return err
	}
	used, err := decimal.NewFromString(spent)
	if err != nil {
		return err
	}
	if used.Add(decimal.NewFromFloat(amount).Round(8)).GreaterThan(decimal.NewFromFloat(*c.RewardBudgetDaily)) {
		return ErrRewardBudget
	}
	return nil
}
