// Adapted from DeanZFC/sub2api-custom 15bde9a07 (LGPL-3.0).
package repository

import (
	"context"
	"database/sql"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/go-sql-driver/mysql"
)

type userTagRepository struct{ db *sql.DB }

func NewUserTagRepository(db *sql.DB) service.UserTagRepository { return &userTagRepository{db} }

func (r *userTagRepository) List(ctx context.Context) ([]service.UserTagConfig, error) {
	rows, err := r.db.QueryContext(ctx, `WITH members AS (
		SELECT m.tag_id, count(*) AS n FROM user_tag_members m JOIN users u ON u.id=m.user_id
		WHERE u.deleted_at IS NULL GROUP BY m.tag_id
	) SELECT t.id,t.name,t.color,coalesce(m.n,0),g.id,gr.rate_multiplier
	FROM user_tags t LEFT JOIN members m ON m.tag_id=t.id
	LEFT JOIN user_tag_group_rates gr ON gr.tag_id=t.id
	LEFT JOIN `+"`groups`"+` g ON g.id=gr.group_id AND g.deleted_at IS NULL ORDER BY t.id,g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []service.UserTagConfig{}
	for rows.Next() {
		var tag service.UserTagConfig
		var group sql.NullInt64
		var rate sql.NullFloat64
		if err := rows.Scan(&tag.ID, &tag.Name, &tag.Color, &tag.Members, &group, &rate); err != nil {
			return nil, err
		}
		if len(tags) == 0 || tags[len(tags)-1].ID != tag.ID {
			tag.Rates = map[int64]float64{}
			tags = append(tags, tag)
		}
		if group.Valid {
			tags[len(tags)-1].Rates[group.Int64] = rate.Float64
		}
	}
	return tags, rows.Err()
}

var (
	errTagNotFound = infraerrors.NotFound("USER_TAG_NOT_FOUND", "User tag not found")
	errTagExists   = infraerrors.Conflict("USER_TAG_EXISTS", "A tag with this name already exists")
)

func (r *userTagRepository) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM user_tags WHERE id=?", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errTagNotFound
	}
	return err
}

func (r *userTagRepository) Save(ctx context.Context, id int64, name, color string) (service.UserTag, error) {
	var result service.UserTag
	query := "INSERT INTO user_tags(name,color) VALUES(?,?)"
	args := []interface{}{name, color}
	if id != 0 {
		query = "UPDATE user_tags SET name=?,color=? WHERE id=?"
		args = append(args, id)
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return result, errTagExists
	}
	if err != nil {
		return result, err
	}
	if id == 0 {
		id, err = res.LastInsertId()
		if err != nil {
			return result, err
		}
	}
	err = r.db.QueryRowContext(ctx, "SELECT id,name,color FROM user_tags WHERE id=?", id).Scan(&result.ID, &result.Name, &result.Color)
	if errors.Is(err, sql.ErrNoRows) {
		return result, errTagNotFound
	}
	return result, err
}

func (r *userTagRepository) Members(ctx context.Context, id int64) ([]service.TagMember, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT u.id,u.username,u.email FROM user_tag_members m JOIN users u ON u.id=m.user_id WHERE m.tag_id=? AND u.deleted_at IS NULL ORDER BY u.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []service.TagMember{}
	for rows.Next() {
		var x service.TagMember
		if err := rows.Scan(&x.ID, &x.Username, &x.Email); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	return list, rows.Err()
}

func (r *userTagRepository) SetMembers(ctx context.Context, id int64, users []int64, add bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tag int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM user_tags WHERE id=? FOR UPDATE", id).Scan(&tag)
	if errors.Is(err, sql.ErrNoRows) {
		return errTagNotFound
	}
	if err != nil {
		return err
	}
	ph, args := buildAccountInt64InClause(users)
	if add {
		var n int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE deleted_at IS NULL AND id IN ("+ph+")", args...).Scan(&n); err != nil {
			return err
		}
		if n != len(users) {
			return infraerrors.BadRequest("INVALID_TAG_USER", "用户不存在或已删除")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO user_tag_members(tag_id,user_id) SELECT ?,id FROM users WHERE deleted_at IS NULL AND id IN (`+ph+`) ON DUPLICATE KEY UPDATE tag_id=?`, append(append([]interface{}{id}, args...), id)...)
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM user_tag_members WHERE tag_id=? AND user_id IN ("+ph+")", append([]interface{}{id}, args...)...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *userTagRepository) SetRate(ctx context.Context, id, groupID int64, rate *float64) error {
	if rate == nil {
		_, err := r.db.ExecContext(ctx, "DELETE FROM user_tag_group_rates WHERE tag_id=? AND group_id=?", id, groupID)
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO user_tag_group_rates(tag_id,group_id,rate_multiplier) VALUES(?,?,?) ON DUPLICATE KEY UPDATE rate_multiplier=?`, id, groupID, *rate, *rate)
	return err
}

// 个人单独定价优先；只设置 RPM 的行不覆盖标签，同组多个标签取最低价。
const tagPrices = `SELECT gr.group_id, MIN(gr.rate_multiplier) AS rate_multiplier
 FROM user_tag_members m JOIN user_tag_group_rates gr ON gr.tag_id=m.tag_id WHERE m.user_id=?`

func (r *userGroupRateRepository) EffectiveRates(ctx context.Context, id int64) (map[int64]float64, error) {
	rates, err := r.GetByUserID(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := r.sql.QueryContext(ctx, tagPrices+" GROUP BY gr.group_id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var groupID int64
		var rate float64
		if err := rows.Scan(&groupID, &rate); err != nil {
			return nil, err
		}
		if _, ok := rates[groupID]; !ok {
			rates[groupID] = rate
		}
	}
	return rates, rows.Err()
}

func (r *userGroupRateRepository) RequestRates(ctx context.Context, userID int64, ids []int64) (map[int64]float64, error) {
	ph, args := buildAccountInt64InClause(ids)
	query := `SELECT g.id, COALESCE(personal.rate_multiplier,
        (SELECT MIN(gr.rate_multiplier) FROM user_tag_members m
         JOIN user_tag_group_rates gr ON gr.tag_id=m.tag_id
         WHERE m.user_id=? AND gr.group_id=g.id),
        g.rate_multiplier)
        FROM ` + "`groups`" + ` g LEFT JOIN user_group_rate_multipliers personal
        ON personal.user_id=? AND personal.group_id=g.id
        WHERE g.deleted_at IS NULL AND g.id IN (` + ph + ")"
	rows, err := r.sql.QueryContext(ctx, query, append([]interface{}{userID, userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rates := make(map[int64]float64, len(ids))
	for rows.Next() {
		var id int64
		var rate float64
		if err := rows.Scan(&id, &rate); err != nil {
			return nil, err
		}
		rates[id] = rate
	}
	return rates, rows.Err()
}
