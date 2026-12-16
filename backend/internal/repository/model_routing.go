package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 一次索引查询同时拿到分组层级与公开模型的全局隔离名单；跨实例立即生效。
func (r *accountRepository) LoadModelRouting(ctx context.Context, groupID int64, model string) (service.ModelRoutingPolicy, error) {
	var out service.ModelRoutingPolicy
	rows, err := r.sql.QueryContext(ctx, `SELECT 0,tiers FROM group_routing_tiers WHERE group_id=? AND enabled=1
    UNION ALL SELECT account_id,NULL FROM account_model_checks WHERE blocked=1 AND model=?`, groupID, model)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var tiers []byte
		if err := rows.Scan(&id, &tiers); err != nil {
			return out, err
		}
		if id == 0 {
			if err := json.Unmarshal(tiers, &out.Tiers); err != nil {
				return out, err
			}
			continue
		}
		if out.Blocked == nil {
			out.Blocked = make(map[int64]bool)
		}
		out.Blocked[id] = true
	}
	return out, rows.Err()
}
