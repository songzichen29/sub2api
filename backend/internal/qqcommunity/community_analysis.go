package qqcommunity

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// AnalysisAccess 独立于群聊和回复管理权限，仅指定的私聊用户可关联站点数据。
type AnalysisAccess struct {
	Owner string `json:"owner"`
}

func (c Config) allowsAnalysis(sender string) bool {
	a := c.RuntimeChat.Analysis
	return a != nil && sender != "" && sender == a.Owner && c.allowsPrivateChat(sender)
}

// 配置版本只绑定机器人和负责人；共同群由每次查询按实际发送者核实。
func (c Config) analysisVersion() string {
	return runtimeRevision(map[string]any{"bot_id": c.AppID, "access": c.RuntimeChat.Analysis})
}

type invalidAnalysisPlan struct{ error }

type analysisRequest struct {
	Steps         []analysisStep `json:"steps"`
	CompareGroups []string       `json:"compare_groups,omitempty"`
	CompareAll    bool           `json:"compare_all,omitempty"`
	UsageDays     *int           `json:"usage_days,omitempty"`
}

type analysisStep struct {
	As         string   `json:"as"`
	Op         string   `json:"op"`
	GroupID    string   `json:"group_id,omitempty"`
	Role       string   `json:"role,omitempty"`
	JoinedDays *int     `json:"joined_days,omitempty"`
	ActiveDays *int     `json:"active_days,omitempty"`
	Model      string   `json:"model,omitempty"`
	Dataset    string   `json:"dataset,omitempty"`
	Inputs     []string `json:"inputs,omitempty"`
	Minimum    *int     `json:"minimum,omitempty"`
}

type memberSet map[string]bool

type analysisSnapshot struct {
	bot, owner, session string
	groups              []string
	members             memberSet
	expires             time.Time
}

type analysisCount struct {
	Name      string             `json:"name"`
	Count     int                `json:"count"`
	PercentOf map[string]float64 `json:"percent_of,omitempty"`
}

type groupOverlap struct {
	GroupID        string   `json:"group_id"`
	Name           string   `json:"name"`
	Members        int      `json:"members"`
	Matched        int      `json:"matched"`
	GroupPercent   *float64 `json:"group_percent"`
	DatasetPercent *float64 `json:"dataset_percent"`
}

type analysisResult struct {
	BotID          string          `json:"bot_id"`
	MatchedDataset string          `json:"matched_dataset,omitempty"`
	AsOf           time.Time       `json:"as_of"`
	Steps          []analysisCount `json:"steps"`
	Count          int             `json:"count"`
	Dataset        string          `json:"dataset"`
	Expires        time.Time       `json:"expires_at"`
	Groups         []groupOverlap  `json:"groups,omitempty"`
	UniqueMatched  *int            `json:"unique_matched,omitempty"`
	Site           *siteCoverage   `json:"site,omitempty"`
	Usage          *analysisUsage  `json:"usage,omitempty"`
}

// 取数前一次校验完整计划，只允许引用已有集合，不执行模型提供的代码或接口名。
func (q analysisRequest) validate(now time.Time) (map[string]bool, error) {
	if len(q.Steps) == 0 {
		return nil, errors.New("请提供至少一个数据来源")
	}
	if q.CompareAll && len(q.CompareGroups) != 0 {
		return nil, errors.New("compare_all 和 compare_groups 只能选一个")
	}
	groups := map[string]bool{}
	for _, group := range q.CompareGroups {
		if !runtimeNumericID.MatchString(group) || groups[group] {
			return nil, errors.New("对比群号无效或重复，请核对共同群")
		}
		groups[group] = true
	}
	validDays := func(d *int) bool { return d == nil || *d > 0 && int64(*d) <= now.Unix()/86400 }
	if !validDays(q.UsageDays) {
		return nil, errors.New("用量天数必须为正整数且起点不早于 1970 年")
	}
	names := map[string]bool{}
	for i, step := range q.Steps {
		invalid := fmt.Errorf("第 %d 步的操作与参数不匹配，请核对工具说明", i+1)
		if strings.TrimSpace(step.As) == "" || names[step.As] {
			return nil, fmt.Errorf("第 %d 步需要唯一的结果名称", i+1)
		}
		if !validDays(step.JoinedDays) || !validDays(step.ActiveDays) {
			return nil, invalid
		}
		if step.Op != "members" && (step.GroupID != "" || step.Role != "" || step.JoinedDays != nil) {
			return nil, invalid
		}
		if step.Op != "site_active" && step.Model != "" {
			return nil, invalid
		}
		if step.Op != "members" && step.Op != "site_active" && step.ActiveDays != nil {
			return nil, invalid
		}
		if (step.Op == "previous") != (step.Dataset != "") || (step.Op == "at_least") != (step.Minimum != nil) {
			return nil, invalid
		}
		switch step.Op {
		case "intersect", "union", "difference", "at_least":
			if len(step.Inputs) < 2 {
				return nil, invalid
			}
			if step.Minimum != nil && (*step.Minimum < 1 || *step.Minimum > len(step.Inputs)) {
				return nil, invalid
			}
			inputs := map[string]bool{}
			for _, name := range step.Inputs {
				if !names[name] || inputs[name] {
					return nil, fmt.Errorf("第 %d 步只能引用不同的已有结果", i+1)
				}
				inputs[name] = true
			}
		default:
			if step.Inputs != nil {
				return nil, invalid
			}
			switch step.Op {
			case "members":
				if !runtimeNumericID.MatchString(step.GroupID) || !slices.Contains([]string{"", "owner", "admin", "member"}, step.Role) {
					return nil, invalid
				}
				groups[step.GroupID] = true
			case "site_active":
				if step.ActiveDays == nil {
					return nil, invalid
				}
			case "bot_friends", "site_bound", "previous":
			default:
				return nil, invalid
			}
		}
		names[step.As] = true
	}
	return groups, nil
}

func combineMembers(step analysisStep, sets map[string]memberSet) memberSet {
	hits := map[string]int{}
	for _, name := range step.Inputs {
		for id := range sets[name] {
			hits[id]++
		}
	}
	result := memberSet{}
	for id, count := range hits {
		switch step.Op {
		case "intersect":
			if count != len(step.Inputs) {
				continue
			}
		case "difference":
			if count != 1 || !sets[step.Inputs[0]][id] {
				continue
			}
		case "at_least":
			if count < *step.Minimum {
				continue
			}
		}
		result[id] = true
	}
	return result
}

func percent(n, total int) *float64 {
	if total == 0 {
		return nil
	}
	value := math.Round(float64(n)*10000/float64(total)) / 100
	return &value
}

func (s *Service) communityAnalysis(ctx context.Context, c Config, in runtimeToolRequest, call oneBotCaller) (any, error) {
	now := time.Now().UTC()
	if in.Tool == "community_sources" {
		groups, err := loadAnalysisGroups(ctx, c, in, nil, call)
		if err != nil {
			return nil, err
		}
		return struct {
			Bot    string           `json:"bot_id"`
			Groups []*analysisGroup `json:"groups"`
		}{c.AppID, groups}, nil
	}
	plan := in.Analysis
	required, err := plan.validate(now)
	if err != nil {
		return nil, invalidAnalysisPlan{err}
	}
	sets := make(map[string]memberSet)
	for _, step := range plan.Steps {
		if step.Op != "previous" {
			continue
		}
		cached, _ := s.analysisSnapshots.Load(step.Dataset)
		snap, ok := cached.(analysisSnapshot)
		if !ok || !now.Before(snap.expires) || snap.bot != c.AppID || snap.owner != in.MemberID || snap.session != in.AnalysisSession {
			return nil, invalidAnalysisPlan{errors.New("该人群快照已过期或不属于当前授权会话，需重新查询原条件")}
		}
		// 快照只能复用当时的人群，不能复用当时的访问权限。保留跨轮依赖。
		for _, id := range snap.groups {
			if _, exists := required[id]; !exists {
				required[id] = false
			}
		}
		sets[step.As] = snap.members
	}
	catalog, err := loadAnalysisGroups(ctx, c, in, required, call)
	if err != nil {
		return nil, err
	}
	groups := make(map[string]*analysisGroup, len(catalog))
	scope := make([]string, 0, len(catalog))
	for _, group := range catalog {
		groups[group.ID] = group
		scope = append(scope, group.ID)
	}
	var friends, bound memberSet
	out := analysisResult{BotID: c.AppID, AsOf: now}
	usage := make(map[int][]memberUsage)
	loadUsage := func(days int, selected memberSet) ([]memberUsage, error) {
		if rows, ok := usage[days]; ok {
			return rows, nil
		}
		rows, err := s.analysisUsageRows(ctx, c.AppID, now.AddDate(0, 0, -days), now, selected)
		if err != nil {
			return nil, errors.New("站点用量查询失败，无法确定活跃人数或消费")
		}
		if selected == nil {
			usage[days] = rows
		}
		return rows, nil
	}
	var result memberSet
	for _, step := range plan.Steps {
		if ctx.Err() != nil {
			return nil, errors.New("分析超时或已取消")
		}
		switch step.Op {
		case "previous":
			result = sets[step.As]
		case "members":
			result, err = groups[step.GroupID].selectMembers(step, now)
		case "bot_friends":
			if friends == nil {
				friends, err = analysisFriends(ctx, c, call)
			}
			result = friends
		case "site_bound":
			if bound == nil {
				bound, out.Site, err = s.analysisBindings(ctx, c.AppID)
				if err != nil {
					return nil, errors.New("无法核实站点有效用户及 QQ 绑定")
				}
			}
			result = bound
		case "site_active":
			rows, loadErr := loadUsage(*step.ActiveDays, nil)
			if loadErr != nil {
				return nil, loadErr
			}
			result = memberSet{}
			for _, row := range rows {
				if step.Model == "" || row.Model == step.Model {
					result[row.member] = true
				}
			}
		default:
			result = combineMembers(step, sets)
		}
		if err != nil {
			return nil, err
		}
		sets[step.As] = result
		count := analysisCount{Name: step.As, Count: len(result)}
		if step.Op == "intersect" || step.Op == "difference" {
			count.PercentOf = map[string]float64{}
			for _, input := range step.Inputs {
				if ratio := percent(len(result), len(sets[input])); ratio != nil {
					count.PercentOf[input] = *ratio
				}
				if step.Op == "difference" {
					break
				}
			}
		}
		out.Steps = append(out.Steps, count)
	}
	compare := plan.CompareGroups
	if plan.CompareAll {
		compare = scope
	}
	var matched memberSet
	if len(compare) > 0 {
		matched = memberSet{}
		for _, id := range compare {
			g := groups[id]
			overlap := groupOverlap{GroupID: id, Name: g.Name, Members: len(g.members)}
			for member := range g.members {
				if result[member] {
					overlap.Matched++
					matched[member] = true
				}
			}
			overlap.GroupPercent = percent(overlap.Matched, overlap.Members)
			overlap.DatasetPercent = percent(overlap.Matched, len(result))
			out.Groups = append(out.Groups, overlap)
		}
		slices.SortStableFunc(out.Groups, func(a, b groupOverlap) int { return b.Matched - a.Matched })
		n := len(matched)
		out.UniqueMatched = &n
	}
	if plan.UsageDays != nil {
		rows, loadErr := loadUsage(*plan.UsageDays, result)
		if loadErr != nil {
			return nil, loadErr
		}
		out.Usage = summarizeUsage(rows, result, *plan.UsageDays)
	}
	if ctx.Err() != nil {
		return nil, errors.New("分析超时或已取消")
	}
	// “这些人”可能指全部分析对象，也可能是进入任一对比群的去重子集。
	const lifetime = 30 * time.Minute
	out.Expires = time.Now().UTC().Add(lifetime)
	snapshot := func(members memberSet) string {
		key := randomID()
		s.analysisSnapshots.Store(key, analysisSnapshot{c.AppID, in.MemberID, in.AnalysisSession, scope, members, out.Expires})
		time.AfterFunc(lifetime, func() { s.analysisSnapshots.Delete(key) })
		return key
	}
	out.Count, out.Dataset = len(result), snapshot(result)
	if matched != nil {
		out.MatchedDataset = snapshot(matched)
	}
	return out, nil
}
