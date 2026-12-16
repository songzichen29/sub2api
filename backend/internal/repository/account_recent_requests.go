package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 先按当前页账号批量挑出近一天最新的 10 个日志 ID，再回表读取详情。
// usage_logs 没有 (account_id, created_at) 联合索引，不能为每个账号分别扫描全天日志。
func (r *accountMetricRepository) GetAccountRecentRequests(ctx context.Context, ids []int64, end time.Time) (map[int64][]service.AccountRecentRequest, error) {
	result := make(map[int64][]service.AccountRecentRequest, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	query := fmt.Sprintf(`WITH candidates AS (
 SELECT account_id,created_at,id,0 AS failed
 FROM usage_logs WHERE account_id IN (%s) AND created_at>=? AND created_at<?
 AND COALESCE(request_type,0) NOT IN (4,6)
 AND (actual_cost>0 OR input_tokens>0 OR output_tokens>0 OR cache_creation_tokens>0 OR cache_read_tokens>0)
 UNION ALL
 SELECT account_id,created_at,id,1 AS failed
 FROM ops_error_logs WHERE account_id IN (%s) AND created_at>=? AND created_at<?
 AND COALESCE(is_count_tokens,FALSE)=FALSE AND COALESCE(request_type,0) NOT IN (4,6)
 AND COALESCE(NULLIF(upstream_status_code,0),status_code,0)>=400
), ranked AS (
 SELECT account_id,created_at,id,failed,
 ROW_NUMBER() OVER (PARTITION BY account_id ORDER BY created_at DESC, id DESC, failed DESC) AS position_in_account
 FROM candidates
)
SELECT r.account_id,r.created_at,COALESCE(u.request_id,NULLIF(e.request_id,''),e.client_request_id,''),
 COALESCE(u.model,e.model,''),COALESCE(NULLIF(e.upstream_status_code,0),e.status_code,200),
 COALESCE(u.duration_ms,e.duration_ms),COALESCE(u.first_token_ms,e.time_to_first_token_ms),
 u.input_tokens,u.output_tokens,COALESCE(e.error_phase,''),COALESCE(e.error_type,'')
FROM ranked r
LEFT JOIN usage_logs u ON r.failed=0 AND r.id=u.id
LEFT JOIN ops_error_logs e ON r.failed=1 AND r.id=e.id
WHERE r.position_in_account<=10
ORDER BY r.account_id,r.position_in_account`, in, in)
	args := make([]any, 0, 2*(len(ids)+2))
	for range 2 {
		for _, id := range ids {
			args = append(args, id)
		}
		args = append(args, end.Add(-24*time.Hour), end)
	}
	rows, err := r.db.QueryContext(ctx, r.query(query), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var accountID int64
		var row service.AccountRecentRequest
		if err := rows.Scan(&accountID, &row.CreatedAt, &row.RequestID, &row.Model, &row.StatusCode, &row.DurationMS,
			&row.FirstTokenMS, &row.InputTokens, &row.OutputTokens, &row.Phase, &row.ErrorType); err != nil {
			return nil, err
		}
		result[accountID] = append(result[accountID], row)
	}
	return result, rows.Err()
}
