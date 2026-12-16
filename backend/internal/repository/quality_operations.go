package repository

import (
	"context"
	"encoding/json"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"time"
)

func (r *groupCheckRepository) QualityConfig(ctx context.Context) (service.QualityOperationsConfig, error) {
	c := service.DefaultQualityOperationsConfig()
	var data []byte
	if err := r.db.QueryRowContext(ctx, "SELECT config FROM quality_budget_config WHERE id=1").Scan(&data); err != nil {
		return c, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &c); err != nil {
			return c, err
		}
	}
	return c, nil
}
func (r *groupCheckRepository) SetQualityConfig(ctx context.Context, c service.QualityOperationsConfig) error {
	c.Version++
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, "UPDATE quality_budget_config SET version=?,config=? WHERE id=1 AND version=?", c.Version, raw, c.Version-1)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return infraerrors.Conflict("BUDGET_CONFLICT", "预算已更改，请刷新后重试")
	}
	return nil
}

// 全站和账号始终以相同顺序加锁。上游未返回 usage 时保留整笔预留，不把未知用量当作零。
func (r *groupCheckRepository) ReserveQuality(ctx context.Context, aid int64, judge bool) (service.QualityReservation, error) {
	res := service.QualityReservation{Day: time.Now().UTC().Add(8 * time.Hour).Format("2006-01-02"), AccountID: aid, Judge: judge}
	cfg, err := r.QualityConfig(ctx)
	if err != nil {
		return res, err
	}
	res.Tokens = cfg.TokenReservation
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	requests, tokens := cfg.DailyRequests, cfg.DailyTokens
	if judge {
		requests, tokens = cfg.JudgeDailyRequests, cfg.JudgeDailyTokens
	}
	for _, id := range []int64{0, aid} {
		if id != 0 {
			requests, tokens = cfg.AccountDailyRequests, cfg.AccountDailyTokens
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO quality_budget_daily(day_key,judge,account_id) VALUES(?,?,?) ON DUPLICATE KEY UPDATE requests=requests", res.Day, judge, id); err != nil {
			return res, err
		}
		var used, spent int64
		if err = tx.QueryRowContext(ctx, "SELECT requests,tokens FROM quality_budget_daily WHERE day_key=? AND judge=? AND account_id=? FOR UPDATE", res.Day, judge, id).Scan(&used, &spent); err != nil {
			return res, err
		}
		if cfg.BudgetEnabled && ((requests > 0 && used >= requests) || (tokens > 0 && spent+res.Tokens > tokens)) {
			return res, service.ErrQualityBudget
		}
		if _, err = tx.ExecContext(ctx, "UPDATE quality_budget_daily SET requests=requests+1,tokens=tokens+?,unknown_requests=unknown_requests+1 WHERE day_key=? AND judge=? AND account_id=?", res.Tokens, res.Day, judge, id); err != nil {
			return res, err
		}
		if aid == 0 {
			break
		}
	}
	return res, tx.Commit()
}
func (r *groupCheckRepository) SettleQuality(ctx context.Context, res service.QualityReservation, tokens int64) error {
	_, err := r.db.ExecContext(ctx, "UPDATE quality_budget_daily SET tokens=tokens+?,unknown_requests=unknown_requests-1,estimated_usd=estimated_usd+COALESCE(?,0),unpriced_requests=unpriced_requests+? WHERE day_key=? AND judge=? AND account_id IN (0,?)", tokens-res.Tokens, res.EstimatedUSD, res.EstimatedUSD == nil, res.Day, res.Judge, res.AccountID)
	return err
}
