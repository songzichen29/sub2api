package qqcommunity

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"
)

func (s *Service) analysisOneBotCall(ctx context.Context, c Config, action string, params any) (json.RawMessage, error) {
	// NapCat 进程仍可能在 QQ 掉线后返回已有缓存，不能把它当作实时名单。
	switch s.sessionHealth(c.AppID).State {
	case "offline_reported", "authentication_failed", "disconnected":
		return nil, errors.New("QQ 会话不可用")
	}
	return s.oneBotCall(ctx, c, action, params)
}

type analysisGroup struct {
	ID        string `json:"group_id"`
	Name      string `json:"name"`
	Label     string `json:"label,omitempty"`
	Available bool   `json:"available"`
	reported  int
	members   map[string]analysisMember
}

type analysisMember struct {
	ID       obID   `json:"user_id"`
	Group    obID   `json:"group_id"`
	Role     string `json:"role"`
	Joined   *int64 `json:"join_time"`
	LastSent *int64 `json:"last_sent_time"`
}

// required 的键是本轮必须仍属共同群的群号；值为 false 时只复核快照权限。
func loadAnalysisGroups(ctx context.Context, c Config, in runtimeToolRequest, required map[string]bool, call oneBotCaller) ([]*analysisGroup, error) {
	directory := in.Tool == "community_sources"
	compareAll := !directory && in.Analysis.CompareAll
	if !directory && !compareAll && len(required) == 0 {
		return nil, nil
	}
	raw, err := call(ctx, c, "get_group_list", map[string]bool{"no_cache": true})
	var list []struct {
		ID    obID   `json:"group_id"`
		Name  string `json:"group_name"`
		Count int    `json:"member_count"`
	}
	if err != nil || json.Unmarshal(raw, &list) != nil || list == nil {
		return nil, errors.New("无法读取机器人当前群列表，请检查 QQ 登录和连接")
	}
	candidates := make([]*analysisGroup, 0, len(list))
	byID := make(map[string]*analysisGroup, len(list))
	for _, row := range list {
		id := string(row.ID)
		if _, needed := required[id]; !directory && !compareAll && !needed {
			continue
		}
		if !runtimeNumericID.MatchString(id) || byID[id] != nil {
			return nil, errors.New("机器人群列表包含无效或重复的群号，无法核实共同群")
		}
		group := &analysisGroup{ID: id, Name: row.Name, reported: row.Count}
		byID[id] = group
		candidates = append(candidates, group)
	}
	// 对未加入和非共同群给出相同提示，不披露机器人单独加入的群。
	notShared := invalidAnalysisPlan{errors.New("目标群或快照涉及的群不在当前共同群中，请重新查询共同群")}
	for id := range required {
		if byID[id] == nil {
			return nil, notShared
		}
	}
	jobs, work := errgroup.WithContext(ctx)
	jobs.SetLimit(4)
	for _, group := range candidates {
		jobs.Go(func() error {
			if work.Err() != nil {
				return work.Err()
			}
			needMembers := compareAll || required[group.ID]
			if !needMembers && groupMemberInfoMatches(work, c, group.ID, in.MemberID, call) {
				group.Available = true
				return nil
			}
			if work.Err() != nil {
				return work.Err()
			}
			// 统计时直接用同一份完整名单核对双方身份，避免重复取数和两次查询间的退群竞态。
			raw, err := call(work, c, "get_group_member_list", map[string]any{"group_id": group.ID, "no_cache": true})
			var rows []analysisMember
			if err != nil || json.Unmarshal(raw, &rows) != nil {
				return errors.New("群成员读取失败，无法核实共同群，未生成统计")
			}
			members := make(map[string]analysisMember, len(rows))
			for _, row := range rows {
				id := string(row.ID)
				if string(row.Group) != group.ID || !runtimeNumericID.MatchString(id) {
					return errors.New("群成员身份不完整，无法核实共同群，未生成统计")
				}
				members[id] = row
			}
			if _, self := members[c.AppID]; !self || len(members) != group.reported {
				return errors.New("成员列表与群人数不符或缺少机器人，无法核实共同群，未生成统计")
			}
			_, group.Available = members[in.MemberID]
			if group.Available && needMembers {
				delete(members, c.AppID)
				group.members = members
			}
			return nil
		})
	}
	if err := jobs.Wait(); err != nil {
		return nil, err
	}
	for id := range required {
		if !byID[id].Available {
			return nil, notShared
		}
	}
	shared := make([]*analysisGroup, 0, len(candidates))
	for _, group := range candidates {
		if group.Available {
			group.Label = c.groupPolicy(group.ID).Label
			shared = append(shared, group)
		}
	}
	if compareAll && len(shared) == 0 {
		return nil, invalidAnalysisPlan{errors.New("你和机器人当前没有共同群，无法进行群对比")}
	}
	return shared, nil
}

func (g *analysisGroup) selectMembers(step analysisStep, now time.Time) (memberSet, error) {
	result := memberSet{}
	for id, m := range g.members {
		if step.Role != "" {
			if !slices.Contains([]string{"owner", "admin", "member"}, m.Role) {
				return nil, fmt.Errorf("群 %s 缺少成员角色，无法完整筛选", g.ID)
			}
			if m.Role != step.Role {
				continue
			}
		}
		if step.JoinedDays != nil {
			if m.Joined == nil || *m.Joined <= 0 {
				return nil, fmt.Errorf("群 %s 缺少入群时间，无法完整筛选", g.ID)
			}
			if *m.Joined < now.AddDate(0, 0, -*step.JoinedDays).Unix() {
				continue
			}
		}
		if step.ActiveDays != nil {
			if m.LastSent == nil || *m.LastSent <= 0 {
				return nil, fmt.Errorf("群 %s 存在未知的最后发言时间，无法准确统计活跃人数", g.ID)
			}
			if *m.LastSent < now.AddDate(0, 0, -*step.ActiveDays).Unix() {
				continue
			}
		}
		result[id] = true
	}
	return result, nil
}

func analysisFriends(ctx context.Context, c Config, call oneBotCaller) (memberSet, error) {
	raw, err := call(ctx, c, "get_friend_list", map[string]bool{"no_cache": true})
	var friends []struct {
		ID obID `json:"user_id"`
	}
	if err != nil || json.Unmarshal(raw, &friends) != nil || friends == nil {
		return nil, errors.New("机器人好友列表读取失败，请检查 QQ 登录和连接")
	}
	result := memberSet{}
	for _, f := range friends {
		id := string(f.ID)
		if !runtimeNumericID.MatchString(id) {
			return nil, errors.New("机器人好友列表不完整，未生成统计")
		}
		if id != c.AppID {
			result[id] = true
		}
	}
	return result, nil
}

type siteCoverage struct {
	Active  int `json:"enabled_accounts"`
	Bound   int `json:"bound_accounts"`
	Unbound int `json:"unmatched_accounts"`
}

func (s *Service) analysisBindings(ctx context.Context, bot string) (memberSet, *siteCoverage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.member_id,COUNT(*) FROM users u
        LEFT JOIN qqc_bindings b ON b.app_id=$1 AND b.user_id=u.id
        WHERE u.status='active' AND u.deleted_at IS NULL GROUP BY b.member_id`, bot)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	result, coverage := memberSet{}, &siteCoverage{}
	for rows.Next() {
		var id sql.NullString
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, nil, err
		}
		coverage.Active += n
		if !id.Valid || !runtimeNumericID.MatchString(id.String) {
			coverage.Unbound += n
			continue
		}
		result[id.String] = true
		coverage.Bound += n
	}
	return result, coverage, rows.Err()
}

type modelUsage struct {
	Model    string  `json:"model"`
	Requests int64   `json:"requests"`
	Cost     float64 `json:"cost_usd"`
}
type memberUsage struct {
	member string
	modelUsage
}
type analysisUsage struct {
	Days     int          `json:"days"`
	Users    int          `json:"active_bound_users"`
	Requests int64        `json:"requests"`
	Cost     float64      `json:"cost_usd"`
	Models   []modelUsage `json:"models"`
}

func (s *Service) analysisUsageRows(ctx context.Context, bot string, since, until time.Time, selected memberSet) ([]memberUsage, error) {
	query := `SELECT b.member_id,l.model,COUNT(*),COALESCE(SUM(l.actual_cost),0)
        FROM qqc_bindings b JOIN users u ON u.id=b.user_id JOIN usage_logs l ON l.user_id=u.id
        WHERE b.app_id=$1 AND u.status='active' AND u.deleted_at IS NULL AND l.created_at >= $2 AND l.created_at <= $3`
	args := []any{bot, since, until}
	if selected != nil {
		if len(selected) == 0 {
			return nil, nil
		}
		query += ` AND b.member_id=ANY($4)`
		args = append(args, pq.Array(slices.Sorted(maps.Keys(selected))))
	}
	rows, err := s.db.QueryContext(ctx, query+` GROUP BY b.member_id,l.model`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []memberUsage
	for rows.Next() {
		var row memberUsage
		if err := rows.Scan(&row.member, &row.Model, &row.Requests, &row.Cost); err != nil {
			return nil, err
		}
		if runtimeNumericID.MatchString(row.member) {
			result = append(result, row)
		}
	}
	return result, rows.Err()
}

func summarizeUsage(rows []memberUsage, selected memberSet, days int) *analysisUsage {
	out := &analysisUsage{Days: days, Models: []modelUsage{}}
	users := memberSet{}
	models := map[string]modelUsage{}
	for _, row := range rows {
		if !selected[row.member] {
			continue
		}
		users[row.member] = true
		out.Requests += row.Requests
		out.Cost += row.Cost
		total := models[row.Model]
		total.Model = row.Model
		total.Requests += row.Requests
		total.Cost += row.Cost
		models[row.Model] = total
	}
	out.Users = len(users)
	for _, m := range models {
		out.Models = append(out.Models, m)
	}
	slices.SortFunc(out.Models, func(a, b modelUsage) int {
		if a.Requests != b.Requests {
			return cmp.Compare(b.Requests, a.Requests)
		}
		return cmp.Compare(a.Model, b.Model)
	})
	return out
}
