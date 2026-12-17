package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 只对管理端查询解析补标。成员在确认时固化，迟到结算不会落入旧批次。
const effectiveUsageChannelTag = `COALESCE(channel_tag_id, (
 SELECT b.channel_tag_id FROM usage_channel_tag_members m
 JOIN usage_channel_tag_backfills b ON b.id=m.batch_id
 WHERE m.usage_log_id=usage_logs.id AND b.revoked_at IS NULL
), 0)`

const taggedUsageLogs = `(SELECT usage_logs.*, ` + effectiveUsageChannelTag + ` AS effective_channel_tag_id FROM usage_logs)`

func usageTagTable(id *int64, alias string) string {
	table := "usage_logs"
	if id != nil {
		table = taggedUsageLogs
		if alias == "" {
			alias = "usage_logs"
		}
	}
	if alias != "" {
		table += " " + alias
	}
	return table
}

func appendUsageTagFilter(query string, args []any, id *int64) (string, []any) {
	if id == nil {
		return query, args
	}
	return query + fmt.Sprintf(" AND effective_channel_tag_id = $%d", len(args)+1), append(args, *id)
}

func (r *usageLogRepository) GetChannelTagUsage(ctx context.Context, f UsageLogFilters, byAccount bool) ([]service.ChannelTagUsage, error) {
	conditions, args := usageLogConditions(f)
	// Pre-aggregate at account granularity so names are joined only for the
	// requested drill-down. No per-tag/per-account query or client-side totals.
	cols, join, group := "0, ''", "", ""
	if byAccount {
		cols = "s.account_id, COALESCE(a.name, '')"
		join = " LEFT JOIN accounts a ON a.id=s.account_id"
		group = ", s.account_id, a.name"
	}
	query := `WITH scoped AS (
   SELECT effective_channel_tag_id AS tag_id, account_id, COUNT(*) AS requests,
   SUM(input_tokens) AS inputs, SUM(output_tokens) AS outputs,
   SUM(cache_creation_tokens + cache_read_tokens) AS cache_tokens,
   SUM(actual_cost) AS actual_cost,
   SUM(COALESCE(account_stats_cost,total_cost)*COALESCE(account_rate_multiplier,1)) AS account_cost
   FROM ` + taggedUsageLogs + ` t ` + buildWhere(conditions) + `
   GROUP BY effective_channel_tag_id, account_id
 )
 SELECT s.tag_id, ` + cols + `, COUNT(*), SUM(s.requests), SUM(s.inputs), SUM(s.outputs),
  SUM(s.cache_tokens), SUM(s.actual_cost), SUM(s.account_cost)
 FROM scoped s` + join + ` GROUP BY s.tag_id` + group + ` ORDER BY SUM(s.account_cost) DESC, s.tag_id`
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]service.ChannelTagUsage, 0)
	for rows.Next() {
		var v service.ChannelTagUsage
		if err := rows.Scan(&v.ChannelTagID, &v.AccountID, &v.AccountName, &v.AccountCount, &v.Requests, &v.InputTokens, &v.OutputTokens, &v.CacheTokens, &v.ActualCost, &v.AccountCost); err != nil {
			return nil, err
		}
		v.TotalTokens = v.InputTokens + v.OutputTokens + v.CacheTokens
		items = append(items, v)
	}
	return items, rows.Err()
}

// 确认时按账号顺序加锁，串行化有交集的批次。READ COMMITTED 下单条
// INSERT ... SELECT 固化成员，不依赖自增 ID 顺序，也不更新计费原始记录。
func (r *usageLogRepository) BackfillUsageTags(ctx context.Context, b service.UsageTagBackfill, actor int64, expected *int64) (*service.UsageTagBackfillResult, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	exec := &usageLogDialectExecutor{inner: tx, mysql: r.isMySQLDialect()}
	if err = lockActiveChannelTag(ctx, exec, b.ChannelTagID); err != nil {
		return nil, err
	}
	ph, ids := buildAccountInt64InClause(b.AccountIDs)
	if expected != nil {
		rows, err := exec.QueryContext(ctx, "SELECT id FROM accounts WHERE id IN ("+ph+") ORDER BY id FOR UPDATE", ids...)
		if err != nil {
			return nil, err
		}
		n := 0
		for rows.Next() {
			n++
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if n != len(ids) {
			return nil, service.ErrAccountNotFound
		}
	}
	var overlap bool
	err = scanSingleRow(ctx, exec, `SELECT EXISTS (SELECT 1 FROM usage_channel_tag_scopes s
 JOIN usage_channel_tag_backfills b ON b.id=s.batch_id WHERE b.revoked_at IS NULL
 AND s.account_id IN (`+ph+`) AND b.start_at<? AND b.end_at>?)`, append(ids, b.End, b.Start), &overlap)
	if err != nil {
		return nil, err
	}
	if overlap {
		return nil, service.ErrUsageTagOverlap
	}
	var result service.UsageTagBackfillResult
	const totals = `SELECT COUNT(*),COALESCE(SUM(actual_cost),0),
 COALESCE(SUM(COALESCE(account_stats_cost,total_cost)*COALESCE(account_rate_multiplier,1)),0) FROM usage_logs `
	const eligible = ` WHERE channel_tag_id IS NULL AND created_at>=? AND created_at<? AND account_id IN (`
	args := append([]any{b.Start, b.End}, ids...)
	if expected == nil {
		err = scanSingleRow(ctx, exec, totals+eligible+ph+")", args, &result.Requests, &result.ActualCost, &result.AccountCost)
		if err != nil {
			return nil, err
		}
		return &result, nil
	}
	accountJSON, err := json.Marshal(b.AccountIDs)
	if err != nil {
		return nil, err
	}
	const createBatch = `INSERT INTO usage_channel_tag_backfills (channel_tag_id,account_ids,start_at,end_at,timezone,requests,created_by)
 VALUES (?,?,?,?,?,?,?)`
	batchArgs := []any{b.ChannelTagID, string(accountJSON), b.Start, b.End, b.Timezone, *expected, actor}
	if r.isMySQLDialect() {
		res, insertErr := exec.ExecContext(ctx, createBatch, batchArgs...)
		if insertErr != nil {
			return nil, insertErr
		}
		result.ID, err = res.LastInsertId()
	} else {
		err = scanSingleRow(ctx, exec, createBatch+" RETURNING id", batchArgs, &result.ID)
	}
	if err != nil {
		return nil, err
	}
	_, err = exec.ExecContext(ctx, `INSERT INTO usage_channel_tag_scopes(batch_id,account_id) SELECT ?,id FROM accounts WHERE id IN (`+ph+")", append([]any{result.ID}, ids...)...)
	if err != nil {
		return nil, err
	}
	_, err = exec.ExecContext(ctx, `INSERT INTO usage_channel_tag_members(batch_id,usage_log_id) SELECT ?,id FROM usage_logs`+eligible+ph+")", append([]any{result.ID}, args...)...)
	if err != nil {
		return nil, err
	}
	err = scanSingleRow(ctx, exec, totals+`JOIN usage_channel_tag_members m ON m.usage_log_id=usage_logs.id WHERE m.batch_id=?`, []any{result.ID}, &result.Requests, &result.ActualCost, &result.AccountCost)
	if err != nil {
		return nil, err
	}
	if result.Requests != *expected {
		return nil, service.ErrUsageTagPreviewChanged
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &result, nil
}

func (r *usageLogRepository) ListUsageTagBackfills(ctx context.Context, beforeID int64) ([]service.UsageTagBackfill, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT id,channel_tag_id,account_ids,start_at,end_at,timezone,requests,created_at
 FROM usage_channel_tag_backfills WHERE revoked_at IS NULL AND ($1 = 0 OR id < $2) ORDER BY id DESC LIMIT 50`, beforeID, beforeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []service.UsageTagBackfill{}
	for rows.Next() {
		var v service.UsageTagBackfill
		var ids []byte
		if err := rows.Scan(&v.ID, &v.ChannelTagID, &ids, &v.Start, &v.End, &v.Timezone, &v.Requests, &v.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(ids, &v.AccountIDs); err != nil {
			return nil, err
		}
		loc, err := time.LoadLocation(v.Timezone)
		if err != nil {
			return nil, err
		}
		v.StartDate = v.Start.In(loc).Format(time.DateOnly)
		v.EndDate = v.End.In(loc).AddDate(0, 0, -1).Format(time.DateOnly)
		items = append(items, v)
	}
	return items, rows.Err()
}

func (r *usageLogRepository) RevokeUsageTagBackfill(ctx context.Context, id, actor int64) error {
	res, err := r.sql.ExecContext(ctx, `UPDATE usage_channel_tag_backfills SET revoked_by=$1,revoked_at=NOW() WHERE id=$2 AND revoked_at IS NULL`, actor, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrUsageTagBatchNotFound
	}
	return nil
}
