package qqcommunity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func analysisTestConfig() Config {
	c := replyTestConfig()
	c.RuntimeChat.Analysis = &AnalysisAccess{Owner: "789"}
	return c
}

func analysisTestRequest(t *testing.T, plan string) runtimeToolRequest {
	t.Helper()
	in := runtimeToolRequest{Tool: "community_analyze", MemberID: "789", MessageID: "42", AnalysisSession: "private-session"}
	require.NoError(t, json.Unmarshal([]byte(plan), &in.Analysis))
	return in
}

func analysisTestQQ(t *testing.T) oneBotCaller {
	t.Helper()
	replies := map[string]string{
		"get_group_list":  `[{"group_id":"456","group_name":"A群","member_count":5},{"group_id":900,"group_name":"B群","member_count":4},{"group_id":457,"group_name":"未授权群","member_count":1}]`,
		"456":             `[{"group_id":456,"user_id":123},{"group_id":456,"user_id":10001,"nickname":"不应输出的昵称"},{"group_id":456,"user_id":10002},{"group_id":456,"user_id":10002},{"group_id":456,"user_id":789},{"group_id":456,"user_id":10004}]`,
		"900":             `[{"group_id":900,"user_id":123},{"group_id":900,"user_id":"10002"},{"group_id":900,"user_id":789},{"group_id":900,"user_id":10005}]`,
		"info:456":        `{"group_id":"456","user_id":789}`,
		"info:900":        `{"group_id":900,"user_id":"789"}`,
		"info:457":        `{}`,
		"457":             `[{"group_id":457,"user_id":123}]`,
		"get_friend_list": `[{"user_id":10001},{"user_id":10002},{"user_id":10002},{"user_id":10005},{"user_id":123}]`,
	}
	var mu sync.Mutex
	return func(_ context.Context, _ Config, action string, params any) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		key := action
		switch action {
		case "get_group_member_list", "get_group_member_info":
			p := params.(map[string]any)
			key = p["group_id"].(string)
			if p["no_cache"] != true {
				t.Error("membership must be checked live")
			}
			if action == "get_group_member_info" {
				if p["user_id"] != "789" {
					t.Error("membership must use the authenticated sender")
				}
				key = "info:" + key
			}
		case "get_group_list":
			if !params.(map[string]bool)["no_cache"] {
				t.Error("group list must be fresh")
			}
		}
		data, ok := replies[key]
		if !ok {
			t.Errorf("unexpected or duplicate data request: %s", key)
			return nil, errors.New("unexpected source")
		}
		delete(replies, key)
		return json.RawMessage(data), nil
	}
}

func TestCommunityAnalysisComposesSetsWithoutExposingMembers(t *testing.T) {
	s := &Service{}
	c := analysisTestConfig()
	ctx := context.Background()
	sources, err := s.communityAnalysis(ctx, c, runtimeToolRequest{Tool: "community_sources", MemberID: "789"}, analysisTestQQ(t))
	require.NoError(t, err)
	raw, err := json.Marshal(sources)
	require.NoError(t, err)
	require.JSONEq(t, `{"bot_id":"123","groups":[{"group_id":"456","name":"A群","label":"工作群","available":true},{"group_id":"900","name":"B群","available":true}]}`, string(raw))
	in := analysisTestRequest(t, `{"steps":[
        {"op":"members","group_id":"456","as":"a"},
        {"op":"members","group_id":"900","as":"b"},
        {"op":"bot_friends","as":"f"},
        {"op":"intersect","inputs":["a","f"],"as":"a_friends"},
        {"op":"intersect","inputs":["a","b"],"as":"both"},
        {"op":"union","inputs":["a","b"],"as":"either"},
        {"op":"difference","inputs":["a","b","f"],"as":"only_a"},
        {"op":"at_least","inputs":["a","b","f"],"minimum":2,"as":"repeat"},
        {"op":"intersect","inputs":["both","f"],"as":"all_three"}],"compare_all":true}`)
	response, err := s.communityAnalysis(ctx, c, in, analysisTestQQ(t))
	require.NoError(t, err)
	got := response.(analysisResult)
	for i, count := range []int{4, 3, 3, 2, 2, 5, 1, 4, 1} {
		require.Equal(t, count, got.Steps[i].Count)
	}
	require.Equal(t, map[string]float64{"a": 50, "b": 66.67}, got.Steps[4].PercentOf)
	require.Equal(t, 1, got.Count)
	require.Equal(t, 1, *got.UniqueMatched)
	require.Len(t, got.Groups, 2)
	require.Equal(t, 25.0, *got.Groups[0].GroupPercent)
	require.NotEmpty(t, got.Dataset)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), got.Expires, time.Second)
	raw, err = json.Marshal(got)
	require.NoError(t, err)
	for _, sensitive := range []string{"\"10002\"", "不应输出的昵称", "user_id", "member_id", "private-session", "未授权群"} {
		require.NotContains(t, string(raw), sensitive)
	}
}

func TestCommunityAnalysisDiscoversSharedGroupsWithoutOpeningGroupChat(t *testing.T) {
	s := &Service{}
	c := analysisTestConfig()
	c.AllowedGroups, c.GroupPolicies = []string{}, nil
	require.NoError(t, validateConfig(c))
	require.Equal(t, []string{}, runtimePolicy(c)["groups"])
	require.Contains(t, configChecks(c, ""), DiagnosticCheck{"private_chat", true, "未开放群聊，已允许指定 QQ 私聊"})
	request := runtimeToolRequest{Tool: "community_sources", MemberID: "789"}
	// 群名相同也要保留不同群号，第二次查询无需改动配置就能发现新加入的群。
	for _, joined := range []bool{false, true} {
		call := func(_ context.Context, _ Config, action string, params any) (json.RawMessage, error) {
			if action == "get_group_list" {
				return json.RawMessage(`[{"group_id":456,"group_name":"同名群","member_count":2},{"group_id":900,"group_name":"同名群","member_count":2}]`), nil
			}
			id := params.(map[string]any)["group_id"].(string)
			if action == "get_group_member_info" {
				if id == "456" || joined {
					return json.RawMessage(`{"group_id":` + id + `,"user_id":789}`), nil
				}
				return json.RawMessage(`{"group_id":900,"user_id":790}`), nil
			}
			if action == "get_group_member_list" && id == "900" && !joined {
				return json.RawMessage(`[{"group_id":900,"user_id":123},{"group_id":900,"user_id":790}]`), nil
			}
			return nil, errors.New("unexpected request")
		}
		value, err := s.communityAnalysis(t.Context(), c, request, call)
		require.NoError(t, err)
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		want := `[{"group_id":"456","name":"同名群","available":true}]`
		if joined {
			want = `[{"group_id":"456","name":"同名群","available":true},{"group_id":"900","name":"同名群","available":true}]`
		}
		require.JSONEq(t, `{"bot_id":"123","groups":`+want+`}`, string(raw))
	}
	query := analysisTestRequest(t, `{"steps":[{"op":"members","as":"members","group_id":"900"}],"compare_groups":["456"]}`)
	value, err := s.communityAnalysis(t.Context(), c, query, analysisTestQQ(t))
	require.NoError(t, err)
	require.Equal(t, 2, *value.(analysisResult).UniqueMatched)
	query.GroupID = "900"
	require.False(t, runtimeToolScope(c, query))
	c.RuntimeChat.PrivateChatEnabled = false
	require.NoError(t, validateConfig(c), "停用私聊不应要求先开放一个群")
	require.NotContains(t, runtimePolicy(c), "analysis")
	legacy := DefaultConfig()
	legacy.Enabled, legacy.AppID, legacy.AppSecret = true, c.AppID, c.AppSecret
	require.ErrorContains(t, validateConfig(legacy), "允许使用的群")
}

func TestCommunityAnalysisRejectsNonSharedTargetsAndUnverifiableMembership(t *testing.T) {
	s := &Service{}
	c := analysisTestConfig()
	for _, plan := range []string{
		`{"steps":[{"op":"members","as":"a","group_id":"457"}]}`,
		`{"steps":[{"op":"members","as":"a","group_id":"888"}]}`,
		`{"steps":[{"op":"site_bound","as":"site"}],"compare_groups":["457","900"]}`,
		`{"steps":[{"op":"members","as":"a","group_id":"457"}],"compare_all":true}`,
	} {
		value, err := s.communityAnalysis(t.Context(), c, analysisTestRequest(t, plan), analysisTestQQ(t))
		require.Nil(t, value)
		require.ErrorAs(t, err, &invalidAnalysisPlan{})
		require.ErrorContains(t, err, "共同群")
		require.NotContains(t, err.Error(), "457")
		require.NotContains(t, err.Error(), "未授权群")
	}
	directory := runtimeToolRequest{Tool: "community_sources", MemberID: "789"}
	all := analysisTestRequest(t, `{"steps":[{"op":"site_bound","as":"site"}],"compare_all":true}`)
	for _, in := range []runtimeToolRequest{directory, all} {
		for _, complete := range []bool{false, true} {
			value, err := s.communityAnalysis(t.Context(), c, in, func(_ context.Context, _ Config, action string, _ any) (json.RawMessage, error) {
				switch action {
				case "get_group_list":
					return json.RawMessage(`[{"group_id":457,"group_name":"未授权群","member_count":2}]`), nil
				case "get_group_member_info":
					return nil, errors.New("not confirmed")
				case "get_group_member_list":
					if complete {
						return json.RawMessage(`[{"group_id":457,"user_id":123},{"group_id":457,"user_id":790}]`), nil
					}
					return json.RawMessage(`[{"group_id":457,"user_id":123}]`), nil
				}
				return nil, errors.New("unexpected request")
			})
			if !complete {
				require.Nil(t, value)
				require.ErrorContains(t, err, "群人数不符")
				require.NotContains(t, err.Error(), "457")
				continue
			}
			if in.Tool == "community_analyze" {
				require.Nil(t, value)
				require.ErrorContains(t, err, "没有共同群")
				continue
			}
			require.NoError(t, err)
			raw, err := json.Marshal(value)
			require.NoError(t, err)
			require.JSONEq(t, `{"bot_id":"123","groups":[]}`, string(raw))
		}
	}
}

func TestCommunityAnalysisCoverageAndFollowupUseMatchedSnapshot(t *testing.T) {
	s, mock, _, _ := observationFixture(t)
	c := analysisTestConfig()
	mock.ExpectQuery(`SELECT b.member_id,COUNT\(\*\) FROM users u LEFT JOIN qqc_bindings b ON b.app_id=\$1 AND b.user_id=u.id WHERE u.status='active' AND u.deleted_at IS NULL`).WithArgs("123").WillReturnRows(sqlmock.NewRows([]string{"member_id", "accounts"}).AddRow(nil, 3).AddRow("10002", 1).AddRow("789", 1).AddRow("10005", 1).AddRow("10006", 1))
	in := analysisTestRequest(t, `{"steps":[{"op":"site_bound","as":"site"}],"compare_all":true}`)
	value, err := s.communityAnalysis(t.Context(), c, in, analysisTestQQ(t))
	require.NoError(t, err)
	got := value.(analysisResult)
	require.Equal(t, &siteCoverage{Active: 7, Bound: 4, Unbound: 3}, got.Site)
	require.Equal(t, 4, got.Count)
	require.Equal(t, 3, *got.UniqueMatched)
	require.Equal(t, "900", got.Groups[0].GroupID)
	require.Equal(t, 3, got.Groups[0].Matched)
	require.Equal(t, 75.0, *got.Groups[0].DatasetPercent)
	require.Equal(t, 2, got.Groups[1].Matched)
	require.NotEmpty(t, got.MatchedDataset)
	require.NotEqual(t, got.Dataset, got.MatchedDataset)
	// 只看上一轮落在共同群里的三人。复核本人群籍，不重算原人群。
	follow := analysisTestRequest(t, `{"steps":[{"op":"previous","as":"matched","dataset":"`+got.MatchedDataset+`"}],"usage_days":30}`)
	mock.ExpectQuery(`SELECT b.member_id,l.model,COUNT\(\*\),COALESCE\(SUM\(l.actual_cost\),0\).*b.member_id=ANY\(\$4\) GROUP BY b.member_id,l.model`).WithArgs("123", sqlmock.AnyArg(), sqlmock.AnyArg(), `{"10002","10005","789"}`).WillReturnRows(sqlmock.NewRows([]string{"member_id", "model", "requests", "cost"}).AddRow("10002", "m1", 4, 1.5).AddRow("10002", "m2", 2, 0.25).AddRow("10005", "m1", 5, 2.0))
	value, err = s.communityAnalysis(t.Context(), c, follow, analysisTestQQ(t))
	require.NoError(t, err)
	again := value.(analysisResult)
	require.Equal(t, 3, again.Count)
	require.Equal(t, &analysisUsage{Days: 30, Users: 2, Requests: 11, Cost: 3.75, Models: []modelUsage{{Model: "m1", Requests: 9, Cost: 3.5}, {Model: "m2", Requests: 2, Cost: 0.25}}}, again.Usage)
	next := analysisTestRequest(t, `{"steps":[{"op":"previous","as":"last","dataset":"`+again.Dataset+`"}]}`)
	for _, left := range []string{"bot", "sender"} {
		t.Run("left_"+left, func(t *testing.T) {
			call := analysisTestQQ(t)
			value, err := s.communityAnalysis(t.Context(), c, next, func(ctx context.Context, c Config, action string, params any) (json.RawMessage, error) {
				if action == "get_group_list" {
					if left == "bot" {
						return json.RawMessage(`[{"group_id":456,"member_count":5}]`), nil
					}
					return json.RawMessage(`[{"group_id":456,"member_count":5},{"group_id":900,"member_count":1}]`), nil
				}
				if params.(map[string]any)["group_id"] == "900" {
					if action == "get_group_member_info" {
						return nil, errors.New("not found")
					}
					return json.RawMessage(`[{"group_id":900,"user_id":123}]`), nil
				}
				return call(ctx, c, action, params)
			})
			require.Nil(t, value)
			require.ErrorContains(t, err, "共同群")
		})
	}
	for _, change := range []string{"session", "bot", "owner", "expired"} {
		t.Run(change, func(t *testing.T) {
			request, cfg := follow, analysisTestConfig()
			switch change {
			case "session":
				request.AnalysisSession = "another-session"
			case "bot":
				cfg.AppID = "888"
			case "owner":
				request.MemberID = "790"
				cfg.RuntimeChat.Analysis.Owner = "790"
			case "expired":
				cached, _ := s.analysisSnapshots.Load(got.MatchedDataset)
				snap := cached.(analysisSnapshot)
				snap.expires = time.Now().Add(-time.Minute)
				s.analysisSnapshots.Store(got.MatchedDataset, snap)
			}
			result, err := s.communityAnalysis(t.Context(), cfg, request, nil)
			require.ErrorContains(t, err, "快照")
			require.Nil(t, result)
		})
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCommunityAnalysisActivityUsesOneWindowAndCountsEachUserOnce(t *testing.T) {
	s, mock, _, _ := observationFixture(t)
	mock.ExpectQuery(`FROM qqc_bindings b JOIN users u ON u.id=b.user_id JOIN usage_logs l ON l.user_id=u.id WHERE b.app_id=\$1.*l.created_at >= \$2 AND l.created_at <= \$3 GROUP BY b.member_id,l.model`).WithArgs("123", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"member_id", "model", "requests", "cost"}).AddRow("10002", "m1", 3, 0.5).AddRow("10002", "m2", 4, 2.0).AddRow("10003", "m2", 1, 0.25).AddRow("10006", "m1", 7, 42.0))
	in := analysisTestRequest(t, `{"steps":[{"op":"site_active","as":"using","active_days":30,"model":"m1"},{"op":"members","group_id":"456","as":"members"},{"op":"intersect","inputs":["using","members"],"as":"selected"}],"usage_days":30}`)
	value, err := s.communityAnalysis(t.Context(), analysisTestConfig(), in, analysisTestQQ(t))
	require.NoError(t, err)
	got := value.(analysisResult)
	require.Equal(t, 2, got.Steps[0].Count)
	require.Equal(t, 1, got.Count)
	require.Equal(t, 1, got.Usage.Users)
	require.Equal(t, int64(7), got.Usage.Requests)
	require.Equal(t, 2.5, got.Usage.Cost)
	require.Equal(t, "m2", got.Usage.Models[0].Model)
	mock.ExpectQuery(`FROM qqc_bindings b JOIN users`).WillReturnError(errors.New("raw private failure"))
	value, err = s.communityAnalysis(t.Context(), analysisTestConfig(), in, analysisTestQQ(t))
	require.Nil(t, value)
	require.ErrorContains(t, err, "用量查询失败")
	require.NotContains(t, err.Error(), "raw private failure")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCommunityAnalysisRejectsInvalidPlansBeforeAnyDataAccess(t *testing.T) {
	for _, plan := range []string{
		`{"steps":[]}`, `{"steps":[{"op":"sql","as":"a"}]}`, `{"steps":[{"op":"members","as":"a","group_id":"+457"}]}`,
		`{"steps":[{"op":"members","as":"a"}]}`, `{"steps":[{"op":"site_bound","as":"s"}],"compare_groups":["not-a-number"]}`,
		`{"steps":[{"op":"members","as":"a","group_id":"456","role":"other"}]}`, `{"steps":[{"op":"bot_friends","as":"a","joined_days":1}]}`,
		`{"steps":[{"op":"site_active","as":"a"}]}`, `{"steps":[{"op":"site_active","as":"a","active_days":0}]}`,
		`{"steps":[{"op":"site_bound","as":"a"},{"op":"bot_friends","as":"a"}]}`, `{"steps":[{"op":"bot_friends","as":"a"},{"op":"intersect","as":"b","inputs":["a","c"]}]}`,
		`{"steps":[{"op":"site_bound","as":"a"},{"op":"union","as":"b","inputs":["a","a"]}]}`, `{"steps":[{"op":"site_bound","as":"a"}],"compare_groups":["456","456"]}`,
		`{"steps":[{"op":"site_bound","as":"a"}],"compare_groups":["456"],"compare_all":true}`, `{"steps":[{"op":"site_bound","as":"a"}],"usage_days":-1}`,
		`{"steps":[{"op":"site_bound","as":"a"},{"op":"bot_friends","as":"b"},{"op":"at_least","inputs":["a","b"],"as":"c","minimum":3}]}`,
	} {
		s := &Service{}
		value, err := s.communityAnalysis(t.Context(), analysisTestConfig(), analysisTestRequest(t, plan), nil)
		require.ErrorAs(t, err, &invalidAnalysisPlan{}, plan)
		require.Nil(t, value)
	}
}

func TestCommunityAnalysisMemberFiltersAndEmptyDenominator(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	week, month := 7, 30
	lastWeek, lastMonth, earlier := now.AddDate(0, 0, -week).Unix(), now.AddDate(0, 0, -month).Unix(), now.AddDate(0, 0, -31).Unix()
	g := analysisGroup{ID: "456", members: map[string]analysisMember{
		"1": {Role: "admin", Joined: &lastMonth, LastSent: &lastWeek},
		"2": {Role: "admin", Joined: &earlier, LastSent: &lastWeek},
		"3": {Role: "member", Joined: &lastMonth, LastSent: &lastWeek},
		"4": {Role: "admin", Joined: &lastMonth, LastSent: &lastMonth},
	}}
	got, err := g.selectMembers(analysisStep{Role: "admin", JoinedDays: &month, ActiveDays: &week}, now)
	require.NoError(t, err)
	require.Equal(t, memberSet{"1": true}, got)
	require.Nil(t, percent(0, 0))
	require.Equal(t, 0.0, *percent(0, 4))
}

func TestCommunityAnalysisHandlesMissingAndIncompleteData(t *testing.T) {
	s := &Service{}
	c := analysisTestConfig()
	for _, tc := range []struct{ name, catalog, members, want string }{
		{"offline", "", "", "群列表"}, {"not joined", `[]`, "", "共同群"},
		{"missing bot", `[{"group_id":456,"member_count":1}]`, `[{"group_id":456,"user_id":10001}]`, "缺少机器人"},
		{"partial", `[{"group_id":456,"member_count":2}]`, `[{"group_id":456,"user_id":123}]`, "群人数不符"},
		{"wrong group", `[{"group_id":456,"member_count":1}]`, `[{"group_id":900,"user_id":123}]`, "身份不完整"},
		{"missing timestamp", `[{"group_id":456,"member_count":2}]`, `[{"group_id":456,"user_id":123},{"group_id":456,"user_id":789}]`, "最后发言时间"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(_ context.Context, _ Config, action string, _ any) (json.RawMessage, error) {
				if tc.catalog == "" {
					return nil, errors.New("offline")
				}
				if action == "get_group_list" {
					return json.RawMessage(tc.catalog), nil
				}
				return json.RawMessage(tc.members), nil
			}
			in := analysisTestRequest(t, `{"steps":[{"op":"members","as":"a","group_id":"456","active_days":7}]}`)
			value, err := s.communityAnalysis(t.Context(), c, in, call)
			require.Nil(t, value)
			require.ErrorContains(t, err, tc.want)
		})
	}
	for _, friends := range []string{`null`, `[]`, `[{"user_id":0}]`} {
		value, err := s.communityAnalysis(t.Context(), c, analysisTestRequest(t, `{"steps":[{"op":"bot_friends","as":"f"}]}`), func(context.Context, Config, string, any) (json.RawMessage, error) {
			return json.RawMessage(friends), nil
		})
		if friends == "[]" {
			require.NoError(t, err)
			require.Zero(t, value.(analysisResult).Count)
			continue
		}
		require.ErrorContains(t, err, "好友列表")
		require.Nil(t, value)
	}
}

func TestCommunityAnalysisRuntimeConfigurationAndRevocation(t *testing.T) {
	s, mock, _, _ := observationFixture(t)
	s.encryptor, s.encryptionReady = previewEncryptor{}, true
	c := analysisTestConfig()
	c.AllowedGroups, c.GroupPolicies = []string{}, nil
	initial := c
	initial.RuntimeChat.Analysis = nil
	var saved Config
	expectReplyConfigLock(mock, initial)
	expectReplyConfigCommit(mock, &saved, true)
	_, err := s.SaveConfigSection(t.Context(), "runtime-chat", sectionVersion(initial, "runtime-chat"), c)
	require.NoError(t, err)
	require.Equal(t, []string{}, saved.AllowedGroups)
	require.Equal(t, &AnalysisAccess{Owner: "789"}, saved.RuntimeChat.Analysis)
	require.NoError(t, validateRuntimeChat(c))
	require.True(t, c.allowsAnalysis("789"))
	require.False(t, c.allowsAnalysis("790"))
	require.False(t, c.allows("900"))
	require.Equal(t, map[string]string{"owner": "789", "version": c.analysisVersion()}, runtimePolicy(c)["analysis"])
	c.RuntimeChat.PrivateChatEnabled = false
	require.NotContains(t, runtimePolicy(c), "analysis")
	c.RuntimeChat.PrivateChatEnabled = true
	invalid := analysisTestConfig()
	invalid.RuntimeChat.Analysis.Owner = "999"
	require.Error(t, validateRuntimeChat(invalid))
	oldClient := c
	oldClient.RuntimeChat.Analysis = nil
	expectReplyConfigLock(mock, c)
	expectReplyConfigCommit(mock, &saved, true)
	_, err = s.SaveConfigSection(t.Context(), "runtime-chat", sectionVersion(c, "runtime-chat"), oldClient)
	require.NoError(t, err)
	require.Equal(t, c.RuntimeChat.Analysis, saved.RuntimeChat.Analysis)
	oldClient.RuntimeChat.PrivateUsers = []string{"790"}
	expectReplyConfigLock(mock, c)
	expectReplyConfigCommit(mock, &saved, true)
	_, err = s.SaveConfigSection(t.Context(), "runtime-chat", sectionVersion(c, "runtime-chat"), oldClient)
	require.NoError(t, err)
	require.Empty(t, saved.RuntimeChat.Analysis.Owner)
	require.NotContains(t, runtimePolicy(saved), "analysis")
	changeBot := c
	changeBot.AppID = "4567"
	expectReplyConfigLock(mock, c)
	mock.ExpectRollback()
	_, err = s.SaveConfig(t.Context(), changeBot)
	require.ErrorContains(t, err, "关闭私聊数据分析")
	off := c
	off.RuntimeChat.Analysis = &AnalysisAccess{}
	expectReplyConfigLock(mock, c)
	expectReplyConfigCommit(mock, &saved, true)
	_, err = s.SaveConfigSection(t.Context(), "runtime-chat", sectionVersion(c, "runtime-chat"), off)
	require.NoError(t, err)
	require.Equal(t, &AnalysisAccess{}, saved.RuntimeChat.Analysis)
	require.NotContains(t, runtimePolicy(saved), "analysis")
	require.NoError(t, mock.ExpectationsWereMet())
}

func analysisHTTPRequest(s *Service, c Config, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/runtime/tools", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+c.AppSecret)
	r.Header.Set("X-Self-ID", c.AppID)
	w := httptest.NewRecorder()
	s.ServeRuntimeTools(w, r)
	return w
}

func TestCommunityAnalysisRuntimeScopeAndFailures(t *testing.T) {
	s, mock, _, _ := observationFixture(t)
	s.encryptor = previewEncryptor{}
	c := analysisTestConfig()
	for _, tc := range []struct {
		member, group, plan string
		code                int
	}{
		{"789", "456", `{}`, 403}, {"790", "", `{}`, 403}, {"888", "", `{}`, 400},
		{"789", "", `{"member_id":"790","steps":[{"op":"bot_friends","as":"a"}]}`, 400},
		{"789", "", `{"steps":[{"op":"members","as":"a","group_id":"+457"}]}`, 400},
		{"789", "", `{"steps":[{"op":"bot_friends","as":"a"}]}`, 503},
	} {
		expectObservationConfig(mock, c)
		w := analysisHTTPRequest(s, c, fmt.Sprintf(`{"tool":"community_analyze","member_id":"%s","group_id":"%s","message_id":"42","analysis_session":"test","version":"%s","analysis":%s}`, tc.member, tc.group, c.analysisVersion(), tc.plan))
		require.Equal(t, tc.code, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "\"count\"")
	}
	body := `{"tool":"community_sources","member_id":"789","message_id":"42","analysis_session":"test","version":"` + c.analysisVersion() + `"}`
	expectObservationConfig(mock, c)
	require.Equal(t, 403, analysisHTTPRequest(s, c, strings.Replace(body, c.analysisVersion(), "stale", 1)).Code)
	revoked := replyTestConfig()
	expectObservationConfig(mock, revoked)
	require.Equal(t, 403, analysisHTTPRequest(s, revoked, body).Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestCommunityAnalysisRejectsOfflineQQEvenWithConnectedTransport(t *testing.T) {
	c := analysisTestConfig()
	s := &Service{}
	s.onebot.conn = &oneBotConnection{bot: c.AppID, credential: codeHash(c.AppSecret), health: oneBotHealth{offlineNotice: true}}
	_, err := s.communityAnalysis(t.Context(), c, analysisTestRequest(t, `{"steps":[{"op":"bot_friends","as":"f"}]}`), s.analysisOneBotCall)
	require.ErrorContains(t, err, "好友列表读取失败")
}

func TestCommunityAnalysisLargeOneBotReplyKeepsConnectionOpen(t *testing.T) {
	s, mock, _, _ := observationFixture(t)
	s.encryptor = previewEncryptor{}
	c := analysisTestConfig()
	expectObservationConfig(mock, c)
	server := httptest.NewServer(http.HandlerFunc(s.ServeOneBot))
	t.Cleanup(server.Close)
	t.Cleanup(s.closeOneBot)
	headers := http.Header{"Authorization": {"Bearer " + c.AppSecret}, "X-Self-ID": {c.AppID}, "X-Client-Role": {"Universal"}}
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), headers)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ws.Close() })
	require.Eventually(t, func() bool { return s.ConnectionStatus()["connected"] == true }, time.Second, time.Millisecond)
	expectObservationConfig(mock, c)
	expectObservationConfig(mock, c)
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response <- analysisHTTPRequest(s, c, `{"tool":"community_analyze","member_id":"789","message_id":"42","analysis_session":"large","version":"`+c.analysisVersion()+`","analysis":{"steps":[{"as":"all","op":"members","group_id":"456"},{"as":"friends","op":"bot_friends"},{"as":"both","op":"intersect","inputs":["all","friends"]}]}}`)
	}()
	members := []analysisMember{{ID: "123", Group: "456"}, {ID: "789", Group: "456"}}
	for i := 0; i < 1499; i++ {
		members = append(members, analysisMember{ID: obID(fmt.Sprint(10000 + i)), Group: "456", Role: "member"})
	}
	raw, err := json.Marshal(members)
	require.NoError(t, err)
	raw = []byte(strings.ReplaceAll(string(raw), `"role":"member"`, `"role":"member","nickname":"`+strings.Repeat("昵称", 20)+`"`))
	require.Greater(t, len(raw), 256<<10)
	require.NoError(t, ws.SetReadDeadline(time.Now().Add(4*time.Second)))
	for _, pair := range []struct {
		action string
		data   json.RawMessage
	}{
		{"get_group_list", json.RawMessage(`[{"group_id":456,"member_count":1501}]`)},
		{"get_group_member_list", raw},
		{"get_friend_list", json.RawMessage(`[{"user_id":10001},{"user_id":10003}]`)},
	} {
		var request struct{ Action, Echo string }
		require.NoError(t, ws.ReadJSON(&request))
		require.Equal(t, pair.action, request.Action)
		require.NoError(t, ws.WriteJSON(oneBotAck{Status: "ok", Echo: request.Echo, Data: pair.data}))
	}
	select {
	case w := <-response:
		require.Equal(t, 200, w.Code, w.Body.String())
		var got analysisResult
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Equal(t, 1500, got.Steps[0].Count)
		require.Equal(t, 2, got.Count)
		require.NotContains(t, w.Body.String(), "昵称")
	case <-time.After(4 * time.Second):
		t.Fatal("no analysis result after correlated replies")
	}
	// 目录取回前如果后台撤销了负责人，不能返回已查到的群名。
	expectObservationConfig(mock, c)
	expectObservationConfig(mock, replyTestConfig())
	go func() {
		response <- analysisHTTPRequest(s, c, `{"tool":"community_sources","member_id":"789","message_id":"43","analysis_session":"large","version":"`+c.analysisVersion()+`"}`)
	}()
	var req struct {
		Action, Echo string
		Params       map[string]json.RawMessage
	}
	require.NoError(t, ws.ReadJSON(&req))
	require.Equal(t, "get_group_list", req.Action)
	require.NoError(t, ws.WriteJSON(oneBotAck{Status: "ok", Echo: req.Echo, Data: json.RawMessage(`[{"group_id":456,"group_name":"撤权前的群","member_count":2}]`)}))
	require.NoError(t, ws.ReadJSON(&req))
	require.Equal(t, "get_group_member_info", req.Action)
	require.JSONEq(t, `"789"`, string(req.Params["user_id"]))
	require.NoError(t, ws.WriteJSON(oneBotAck{Status: "ok", Echo: req.Echo, Data: json.RawMessage(`{"group_id":456,"user_id":789}`)}))
	select {
	case w := <-response:
		require.Equal(t, 403, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "撤权前的群")
	case <-time.After(4 * time.Second):
		t.Fatal("no response after revocation")
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
