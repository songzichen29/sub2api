package service

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/couponwallet"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"time"
)

type WalletCoupon struct {
	Code      string    `json:"code"`
	Type      string    `json:"type"`
	Scope     string    `json:"scope"`
	Value     float64   `json:"value"`
	MinAmount float64   `json:"min_amount"`
	ExpiresAt time.Time `json:"expires_at"`
	Source    string    `json:"source"`
}

func (s *PaymentService) ListWallet(ctx context.Context, uid int64) ([]WalletCoupon, error) {
	rows, err := s.entClient.QueryContext(ctx, `SELECT c.code,c.type,c.scope,c.value,c.min_amount,c.expires_at,w.source FROM coupon_wallet w
      JOIN coupons c ON c.id=w.coupon_id WHERE w.user_id=? AND c.status='active' AND c.used_count=0 AND c.starts_at<=? AND c.expires_at>? ORDER BY c.expires_at,c.id`, uid, time.Now(), time.Now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WalletCoupon{}
	for rows.Next() {
		var item WalletCoupon
		if err := rows.Scan(&item.Code, &item.Type, &item.Scope, &item.Value, &item.MinAmount, &item.ExpiresAt, &item.Source); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type WalletIssue struct {
	Users   []int64 `json:"user_ids" binding:"omitempty,unique,dive,gt=0"`
	Days    int     `json:"valid_days" binding:"min=1,max=3650"`
	Scene   string  `json:"scene" binding:"oneof=manual checkin lottery ranking"`
	Event   string  `json:"event" binding:"required,max=100"`
	Disable bool    `json:"disable"`
}

func (s *CouponService) IssueWallet(ctx context.Context, id int64, in WalletIssue) error {
	if in.Scene != "manual" {
		if in.Disable {
			_, err := s.entClient.ExecContext(ctx, "DELETE FROM qq_coupon_rules WHERE scene=? AND template_id=?", in.Scene, id)
			return err
		}
		c, err := s.repo.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if c.OwnerID != 0 || c.Status != CouponStatusActive {
			return ErrCouponInvalid
		}
		_, err = s.entClient.ExecContext(ctx, "INSERT INTO qq_coupon_rules(scene,template_id,valid_days) VALUES(?,?,?) ON DUPLICATE KEY UPDATE template_id=VALUES(template_id),valid_days=VALUES(valid_days)", in.Scene, id, in.Days)
		return err
	}
	if len(in.Users) == 0 {
		return infraerrors.BadRequest("NO_RECIPIENTS", "请选择发放用户")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	for _, uid := range in.Users {
		if err := couponwallet.Issue(ctx, tx.Client(), uid, id, "manual", in.Event, in.Days, now); err != nil {
			if errors.Is(err, couponwallet.ErrTemplate) {
				return infraerrors.BadRequest("WALLET_TEMPLATE", err.Error())
			}
			return err
		}
	}
	return tx.Commit()
}
