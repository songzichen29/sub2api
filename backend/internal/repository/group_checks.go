package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/go-sql-driver/mysql"
)

type groupCheckRepository struct{ db *sql.DB }

func NewGroupCheckRepository(db *sql.DB) service.GroupCheckRepository {
	return &groupCheckRepository{db}
}

const qualityFields = `id,account_id,model,auto_isolate,interval_minutes,cooldown_minutes,recovery_passes,blocked,passes,next_run,COALESCE(bank,''),streak`
const probeFields = `model,idle_window_minutes,min_requests,duration_minutes,interval_seconds,next_run`

func (r *groupCheckRepository) Operations(ctx context.Context, id int64) (service.GroupOperations, error) {
	out := service.GroupOperations{Members: []service.GroupPoolMember{}, Checks: []service.ModelCheck{}, History: []service.GroupCheckResult{}, Routing: service.StrictFailoverConfig{Tiers: [][]int64{}}}
	cfg, err := r.QualityConfig(ctx)
	if err != nil {
		return out, err
	}
	out.Budget = cfg
	out.Usage = []service.QualityBudgetUsage{}
	day := time.Now().UTC().Add(8 * time.Hour).Format(time.DateOnly)
	rows, err := r.db.QueryContext(ctx, `SELECT judge,account_id,requests,tokens,unknown_requests,estimated_usd,unpriced_requests
 FROM quality_budget_daily WHERE day_key=? AND (account_id=0 OR account_id IN
 (SELECT account_id FROM account_groups WHERE group_id=?)) ORDER BY account_id,judge`, day, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var usage service.QualityBudgetUsage
		if err = rows.Scan(&usage.Judge, &usage.AccountID, &usage.Requests, &usage.Tokens, &usage.UnknownRequests, &usage.EstimatedUSD, &usage.UnpricedRequests); err != nil {
			return out, err
		}
		out.Usage = append(out.Usage, usage)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = r.db.QueryContext(ctx, `SELECT a.id,a.name FROM account_groups ag JOIN accounts a ON a.id=ag.account_id WHERE ag.group_id=? AND a.deleted_at IS NULL ORDER BY a.id`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var x service.GroupPoolMember
		if err := rows.Scan(&x.ID, &x.Name); err != nil {
			return out, err
		}
		out.Members = append(out.Members, x)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	var data []byte
	err = r.db.QueryRowContext(ctx, "SELECT enabled,tiers FROM group_routing_tiers WHERE group_id=?", id).Scan(&out.Routing.Enabled, &data)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err == nil {
		if err = json.Unmarshal(data, &out.Routing.Tiers); err != nil {
			return out, err
		}
	}
	var p service.GroupProbe
	err = r.db.QueryRowContext(ctx, "SELECT "+probeFields+" FROM group_probes WHERE group_id=?", id).Scan(&p.Model, &p.Window, &p.MinRequests, &p.Duration, &p.Interval, &p.NextRun)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if err == nil {
		out.Probe = &p
	}
	rows, err = r.db.QueryContext(ctx, "SELECT "+qualityFields+" FROM account_model_checks WHERE group_id=? ORDER BY id", id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var x service.ModelCheck
		if err := rows.Scan(&x.ID, &x.AccountID, &x.Model, &x.AutoIsolate, &x.Interval, &x.Cooldown, &x.Recovery, &x.Blocked, &x.Passes, &x.NextRun, &x.Bank, &x.Streak); err != nil {
			return out, err
		}
		out.Checks = append(out.Checks, x)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = r.db.QueryContext(ctx, "SELECT kind,account_id,model,verdict,detail,latency_ms,created_at,tokens,COALESCE(answers,'') FROM group_check_history WHERE group_id=? ORDER BY id DESC LIMIT 50", id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var x service.GroupCheckResult
		if err := rows.Scan(&x.Kind, &x.AccountID, &x.Model, &x.Verdict, &x.Detail, &x.Latency, &x.CreatedAt, &x.Tokens, &x.Answers); err != nil {
			return out, err
		}
		out.History = append(out.History, x)
	}
	return out, rows.Err()
}

func requirePoolMembers(ctx context.Context, tx *sql.Tx, id int64, ids []int64) error {
	var platform string
	err := tx.QueryRowContext(ctx, "SELECT platform FROM `groups` WHERE id=? AND deleted_at IS NULL FOR UPDATE", id).Scan(&platform)
	if err != nil {
		return err
	}
	if platform == service.PlatformComposite {
		return infraerrors.BadRequest("COMPOSITE_GROUP", "复合分组请在实际账号分组配置")
	}
	if len(ids) == 0 {
		return nil
	}
	ph, args := buildAccountInt64InClause(ids)
	var count int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM account_groups ag JOIN accounts a ON a.id=ag.account_id WHERE a.deleted_at IS NULL AND ag.group_id=? AND ag.account_id IN (`+ph+")", append([]interface{}{id}, args...)...).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return infraerrors.BadRequest("INVALID_GROUP_MEMBERS", "请重新选择本分组的账号")
	}
	return nil
}

func (r *groupCheckRepository) SetTiers(ctx context.Context, id int64, cfg service.StrictFailoverConfig) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ids []int64
	for _, tier := range cfg.Tiers {
		ids = append(ids, tier...)
	}
	if err = requirePoolMembers(ctx, tx, id, ids); err != nil {
		return err
	}
	encoded, err := json.Marshal(cfg.Tiers)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO group_routing_tiers(group_id,enabled,tiers) VALUES(?,?,?) ON DUPLICATE KEY UPDATE enabled=?,tiers=?`, id, cfg.Enabled, encoded, cfg.Enabled, encoded)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *groupCheckRepository) AddChecks(ctx context.Context, id int64, ids []int64, c service.ModelCheck) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requirePoolMembers(ctx, tx, id, ids); err != nil {
		return err
	}
	for _, aid := range ids {
		_, err = tx.ExecContext(ctx, `INSERT INTO account_model_checks(group_id,account_id,model,auto_isolate,interval_minutes,cooldown_minutes,recovery_passes,next_run,bank) VALUES(?,?,?,?,?,?,?,?,?)`, id, aid, c.Model, c.AutoIsolate, c.Interval, c.Cooldown, c.Recovery, time.Now(), c.Bank)
		var dup *mysql.MySQLError
		if errors.As(err, &dup) && dup.Number == 1062 {
			return infraerrors.Conflict("CHECK_EXISTS", "同一账号和模型已有巡检，请勿跨分组重复添加")
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *groupCheckRepository) SetProbe(ctx context.Context, id int64, p *service.GroupProbe) error {
	if p == nil {
		_, err := r.db.ExecContext(ctx, "DELETE FROM group_probes WHERE group_id=?", id)
		return err
	}
	now := time.Now()
	_, err := r.db.ExecContext(ctx, `INSERT INTO group_probes(group_id,model,idle_window_minutes,min_requests,duration_minutes,interval_seconds,next_run,revision)
    VALUES(?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE model=?,idle_window_minutes=?,min_requests=?,duration_minutes=?,interval_seconds=?,next_run=?,revision=?,round_until=NULL,lease_until=NULL`,
		id, p.Model, p.Window, p.MinRequests, p.Duration, p.Interval, now, now.UnixNano(), p.Model, p.Window, p.MinRequests, p.Duration, p.Interval, now, now.UnixNano())
	return err
}

func (r *groupCheckRepository) ChangeCheck(ctx context.Context, gid, id int64, action string) error {
	stmt := "DELETE FROM account_model_checks WHERE group_id=? AND id=?"
	if action == "release" {
		stmt = "UPDATE account_model_checks SET blocked=0,passes=0,revision=revision+1,lease_until=NULL,next_run=DATE_ADD(NOW(),INTERVAL interval_minutes MINUTE) WHERE group_id=? AND id=?"
	}
	res, err := r.db.ExecContext(ctx, stmt, gid, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return infraerrors.NotFound("CHECK_NOT_FOUND", "巡检已删除")
	}
	return err
}

// 同一任务只交给一个实例。网络调用不持有事务，配置被删除或修改后拒绝旧结果。
func (r *groupCheckRepository) Claim(ctx context.Context, now time.Time) (*service.GroupCheckJob, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var j service.GroupCheckJob
	c := &j.Check
	lease := now.Add(2 * time.Minute)
	const due = ` WHERE next_run<=? AND (lease_until IS NULL OR lease_until<=?) ORDER BY next_run LIMIT 1 FOR UPDATE SKIP LOCKED`
	err = tx.QueryRowContext(ctx, "SELECT group_id,revision,"+qualityFields+" FROM account_model_checks"+due, now, now).Scan(&j.GroupID, &j.Revision, &c.ID, &c.AccountID, &c.Model, &c.AutoIsolate, &c.Interval, &c.Cooldown, &c.Recovery, &c.Blocked, &c.Passes, &c.NextRun, &c.Bank, &c.Streak)
	if err == nil {
		j.Kind = "quality"
		j.Revision++
		if _, err = tx.ExecContext(ctx, "UPDATE account_model_checks SET revision=?,lease_until=? WHERE id=?", j.Revision, lease, c.ID); err != nil {
			return nil, err
		}
		return &j, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	p := &j.Probe
	var until *time.Time
	j.Kind = "probe"
	err = tx.QueryRowContext(ctx, "SELECT group_id,revision,round_until,"+probeFields+" FROM group_probes"+due, now, now).Scan(&j.GroupID, &j.Revision, &until, &p.Model, &p.Window, &p.MinRequests, &p.Duration, &p.Interval, &p.NextRun)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if until == nil || !now.Before(*until) {
		var requests int
		window := time.Duration(p.Window) * time.Minute
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM usage_logs WHERE group_id=? AND created_at>=? AND effective_requested_model=? LIMIT ?) recent`, j.GroupID, now.Add(-window), p.Model, p.MinRequests).Scan(&requests)
		if err != nil {
			return nil, err
		}
		if requests >= p.MinRequests {
			if _, err = tx.ExecContext(ctx, "UPDATE group_probes SET next_run=?,round_until=NULL WHERE group_id=?", now.Add(time.Minute), j.GroupID); err != nil {
				return nil, err
			}
			return &service.GroupCheckJob{Kind: "idle"}, tx.Commit()
		}
		end := now.Add(time.Duration(p.Duration) * time.Minute)
		until = &end
	}
	p.NextRun = now.Add(time.Duration(p.Interval) * time.Second)
	if !p.NextRun.Before(*until) {
		p.NextRun = until.Add(time.Duration(p.Window) * time.Minute)
	}
	j.Revision++
	_, err = tx.ExecContext(ctx, "UPDATE group_probes SET round_until=?,revision=?,lease_until=? WHERE group_id=?", until, j.Revision, lease, j.GroupID)
	if err != nil {
		return nil, err
	}
	return &j, tx.Commit()
}

func (r *groupCheckRepository) Finish(ctx context.Context, j service.GroupCheckJob, out service.GroupCheckResult) error {
	if j.Check.Streak > 0 {
		cfg, err := r.QualityConfig(ctx)
		if err != nil {
			return err
		}
		next := out.CreatedAt.Add(cfg.HealthyDelay(j.Check.Streak))
		if next.After(j.Check.NextRun) {
			j.Check.NextRun = next
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var res sql.Result
	switch j.Kind {
	case "quality":
		c := j.Check
		res, err = tx.ExecContext(ctx, `UPDATE account_model_checks SET next_run=?,blocked=?,passes=?,streak=?,lease_until=NULL WHERE id=? AND revision=? AND lease_until>?`, c.NextRun, c.Blocked, c.Passes, c.Streak, c.ID, j.Revision, out.CreatedAt)
	case "probe":
		res, err = tx.ExecContext(ctx, `UPDATE group_probes SET next_run=?,lease_until=NULL WHERE group_id=? AND revision=? AND lease_until>?`, j.Probe.NextRun, j.GroupID, j.Revision, out.CreatedAt)
	default:
		return errors.New("unknown group check type")
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("group check lease or revision changed")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO group_check_history(group_id,account_id,model,kind,verdict,detail,latency_ms,created_at,tokens,answers) VALUES(?,?,?,?,?,?,?,?,?,?)`, j.GroupID, out.AccountID, out.Model, out.Kind, out.Verdict, out.Detail, out.Latency, out.CreatedAt, out.Tokens, out.Answers)
	if err != nil {
		return err
	}
	return tx.Commit()
}
