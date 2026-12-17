package repository

import (
	"context"
	"database/sql"
	"errors"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.AccountChannelTagManager = (*accountRepository)(nil)

func (r *accountRepository) ListAccountChannelTags(ctx context.Context) ([]service.AccountChannelTag, error) {
	rows, err := r.sql.QueryContext(ctx, `SELECT t.id,t.name,t.color,t.archived,COUNT(a.id)
 FROM account_channel_tags t
 LEFT JOIN accounts a ON a.channel_tag_id=t.id AND a.deleted_at IS NULL
 GROUP BY t.id ORDER BY t.archived, lower(t.name), t.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	tags := []service.AccountChannelTag{}
	for rows.Next() {
		var t service.AccountChannelTag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.Archived, &t.AccountCount); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

func (r *accountRepository) SaveAccountChannelTag(ctx context.Context, tag service.AccountChannelTag) (*service.AccountChannelTag, error) {
	mysql := accountRepositoryDialect(r) == dialect.MySQL
	if tag.ID == 0 && mysql {
		result, err := r.sql.ExecContext(ctx, "INSERT INTO account_channel_tags(name,color) VALUES (?,?)", tag.Name, tag.Color)
		if err != nil {
			return nil, translatePersistenceError(err, nil, service.ErrChannelTagConflict)
		}
		tag.ID, err = result.LastInsertId()
		if err != nil {
			return nil, err
		}
		return &tag, nil
	}
	if tag.ID == 0 {
		err := scanSingleRow(ctx, r.sql, `INSERT INTO account_channel_tags(name,color) VALUES ($1,$2) RETURNING id`, []any{tag.Name, tag.Color}, &tag.ID)
		if err != nil {
			return nil, translatePersistenceError(err, nil, service.ErrChannelTagConflict)
		}
		return &tag, nil
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	exec := &usageLogDialectExecutor{inner: tx.Client(), mysql: mysql}
	// Hold the tag lock before reading live bindings. Concurrent assignments hold
	// FOR SHARE, so the next statement sees everything committed before this lock.
	if err = scanSingleRow(ctx, exec, `SELECT id FROM account_channel_tags WHERE id=$1 FOR UPDATE`, []any{tag.ID}, &tag.ID); err != nil {
		return nil, translatePersistenceError(err, service.ErrChannelTagNotFound, nil)
	}
	if err = scanSingleRow(ctx, exec, `SELECT COUNT(*) FROM accounts WHERE channel_tag_id=$1 AND deleted_at IS NULL`, []any{tag.ID}, &tag.AccountCount); err != nil {
		return nil, err
	}
	if tag.Archived && tag.AccountCount > 0 {
		return nil, service.ErrChannelTagInUse
	}
	if _, err = exec.ExecContext(ctx, `UPDATE account_channel_tags SET name=$1,color=$2,archived=$3,updated_at=NOW() WHERE id=$4`, tag.Name, tag.Color, tag.Archived, tag.ID); err != nil {
		return nil, translatePersistenceError(err, nil, service.ErrChannelTagConflict)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &tag, nil
}

func lockActiveChannelTag(ctx context.Context, exec sqlExecutor, id int64) error {
	if id == 0 {
		return nil
	}
	var found int64
	err := scanSingleRow(ctx, exec, `SELECT id FROM account_channel_tags WHERE id=$1 AND NOT archived FOR SHARE`, []any{id}, &found)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrChannelTagInvalid
	}
	return err
}

// Only the parent stores a binding. This also avoids a race with creation of a
// new shadow during a batch reassignment.
func setAccountChannelTag(ctx context.Context, client *dbent.Client, accountID, tagID int64) error {
	exec := &usageLogDialectExecutor{inner: client, mysql: client.Driver().Dialect() == dialect.MySQL}
	if err := lockActiveChannelTag(ctx, exec, tagID); err != nil {
		return err
	}
	res, err := exec.ExecContext(ctx, `UPDATE accounts SET channel_tag_id=NULLIF($1,0)
 WHERE id=$2 AND deleted_at IS NULL AND parent_account_id IS NULL`, tagID, accountID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		// MySQL 对未改变的绑定返回零行；只接受仍存在的母账号。
		var id int64
		err := scanSingleRow(ctx, exec, `SELECT id FROM accounts WHERE id=$1 AND deleted_at IS NULL AND parent_account_id IS NULL`, []any{accountID}, &id)
		return translatePersistenceError(err, service.ErrAccountNotFound, nil)
	}
	return nil
}

// Load a whole page or scheduler bucket in one query. For a shadow, resolve the
// parent's binding directly, including when the parent is outside this page.
func (r *accountRepository) loadChannelTagIDs(ctx context.Context, ids []int64) (map[int64]*int64, error) {
	out := map[int64]*int64{}
	if len(ids) == 0 {
		return out, nil
	}
	ph, args := buildGroupInt64InClauseForDialect(ids, accountRepositoryDialect(r))
	rows, err := r.sql.QueryContext(ctx, `SELECT a.id,owner.channel_tag_id FROM accounts a
 JOIN accounts owner ON owner.id=COALESCE(a.parent_account_id,a.id)
 WHERE a.id IN (`+ph+`) AND owner.deleted_at IS NULL AND owner.channel_tag_id IS NOT NULL`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, tagID int64
		if err = rows.Scan(&id, &tagID); err != nil {
			return nil, err
		}
		out[id] = &tagID
	}
	return out, rows.Err()
}

func filterAccountChannelTag(ctx context.Context, q *dbent.AccountQuery) *dbent.AccountQuery {
	id, ok := service.AccountChannelTagFilter(ctx)
	if !ok {
		return q
	}
	return q.Where(func(s *entsql.Selector) {
		s.Where(entsql.P(func(b *entsql.Builder) {
			b.WriteString("COALESCE(").Ident(s.C("parent_account_id")).WriteString(", ").Ident(s.C("id"))
			b.WriteString(") IN (SELECT id FROM accounts WHERE deleted_at IS NULL AND channel_tag_id ")
			if id == 0 {
				b.WriteString("IS NULL")
			} else {
				b.WriteString("= ").Arg(id)
			}
			b.WriteString(")")
		}))
	})
}

// Return shadow IDs so both the scheduler outbox and the synchronous Redis
// refresh see a changed attribution, even if the shadow belongs to another group.
func channelTagShadowIDs(ctx context.Context, exec sqlExecutor, ids []int64) ([]int64, error) {
	ph, args := buildInt64InClause(ids)
	rows, err := exec.QueryContext(ctx, `SELECT id FROM accounts WHERE parent_account_id IN (`+ph+`) AND deleted_at IS NULL`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var shadows []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		shadows = append(shadows, id)
	}
	return shadows, rows.Err()
}

func (r *accountRepository) AssignAccountChannelTag(ctx context.Context, req service.AccountChannelTagAssignment) (*service.AccountChannelTagAssignmentResult, error) {
	tagID := *req.ChannelTagID
	preview := *req.Preview
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	exec := &usageLogDialectExecutor{inner: tx.Client(), mysql: accountRepositoryDialect(r) == dialect.MySQL}
	if err := lockActiveChannelTag(ctx, exec, tagID); err != nil {
		return nil, err
	}
	ph, args := buildInt64InClause(req.AccountIDs)
	query := `SELECT id,COALESCE(channel_tag_id,0) FROM accounts
 WHERE id IN (` + ph + `) AND parent_account_id IS NULL AND deleted_at IS NULL ORDER BY id`
	if !preview {
		query += " FOR UPDATE"
	}
	rows, err := exec.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := &service.AccountChannelTagAssignmentResult{}
	ids := make([]int64, 0, len(req.AccountIDs))
	for rows.Next() {
		var id, current int64
		if err = rows.Scan(&id, &current); err != nil {
			return nil, err
		}
		result.Matched++
		if current == tagID || (req.OnlyUntagged && current != 0) {
			continue
		}
		if current != 0 {
			result.Overwritten++
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result.Changed = len(ids)
	if preview || result.Changed == 0 {
		return result, nil
	}
	ph, args = buildAccountInt64InClause(ids)
	if _, err := exec.ExecContext(ctx, `UPDATE accounts SET channel_tag_id=NULLIF(?,0),updated_at=NOW() WHERE id IN (`+ph+`)`, append([]any{tagID}, args...)...); err != nil {
		return nil, err
	}
	shadows, err := channelTagShadowIDs(ctx, exec, ids)
	if err != nil {
		return nil, err
	}
	ids = append(ids, shadows...)
	if err := enqueueSchedulerOutbox(ctx, tx.Client(), service.SchedulerOutboxEventAccountBulkChanged, nil, nil, map[string]any{"account_ids": ids}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	r.syncSchedulerAccountSnapshots(ctx, ids)
	return result, nil
}
