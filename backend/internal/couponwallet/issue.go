package couponwallet

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

type Executor interface {
	ExecContext(context.Context, string, ...interface{}) (sql.Result, error)
}

var ErrTemplate = errors.New("模板已失效、属于个人券或目标用户不可用")

// 模板只在发券时读取。副本独立计次、过期和退款，事件唯一键与发奖流水一起提交。
func Issue(ctx context.Context, tx Executor, uid, template int64, source, event string, days int, now time.Time) error {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	code := "W" + strings.ToUpper(hex.EncodeToString(raw))
	res, err := tx.ExecContext(ctx, `INSERT INTO coupons(code,type,value,min_amount,max_discount,scope,max_uses,used_count,per_user_limit,status,starts_at,expires_at,notes,created_at,updated_at)
        SELECT ?,c.type,c.value,c.min_amount,c.max_discount,c.scope,1,0,1,'active',?,?,'个人券',?,?
        FROM coupons c JOIN users u ON u.id=? AND u.deleted_at IS NULL AND u.status='active'
        LEFT JOIN coupon_wallet w ON w.coupon_id=c.id
        WHERE c.id=? AND w.coupon_id IS NULL AND c.status='active'
        AND (c.starts_at IS NULL OR c.starts_at<=?) AND (c.expires_at IS NULL OR c.expires_at>?)`,
		code, now, now.AddDate(0, 0, days), now, now, uid, template, now, now)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrTemplate
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO coupon_wallet(coupon_id,user_id,template_id,source,event_key,issued_at) VALUES(?,?,?,?,?,?)", id, uid, template, source, event, now)
	return err
}
