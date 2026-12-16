package qqcommunity

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// RuntimeChatConfig is owned by the DSH runtime. Native model settings are
// retired when this is enabled; account, image and moderation services remain.
type RuntimeChatConfig struct {
	Enabled              bool     `json:"enabled"`
	PrivateChatEnabled   bool     `json:"private_chat_enabled"`
	PrivateUsers         []string `json:"private_users"`
	Names                []string `json:"names"`
	AmbientEnabled       bool     `json:"ambient_enabled"`
	AmbientGroups        []string `json:"ambient_groups"`
	SamplePercent        int      `json:"sample_percent"`
	StartHour            int      `json:"start_hour"`
	EndHour              int      `json:"end_hour"`
	DailyCalls           int      `json:"daily_calls"`
	HourlyReplies        int      `json:"hourly_replies"`
	DailyReplies         int      `json:"daily_replies"`
	ImageInputEnabled    bool     `json:"image_input_enabled"`
	WebEnabled           bool     `json:"web_enabled"`
	MemesEnabled         bool     `json:"memes_enabled"`
	CollectMemes         bool     `json:"collect_memes"`
	MediaSamplePercent   int      `json:"media_sample_percent"`
	MediaDailyCalls      int      `json:"media_daily_calls"`
	ContextWindowTokens  int      `json:"context_window_tokens"`
	WelcomeEnabled       bool     `json:"welcome_enabled"`
	WelcomeMessage       string   `json:"welcome_message"`
	ProactiveEnabled     bool     `json:"proactive_enabled"`
	ProactiveGroups      []string `json:"proactive_groups"`
	ProactiveTimes       []string `json:"proactive_times"`
	ProactiveIdleMinutes int      `json:"proactive_idle_minutes"`

	Analysis *AnalysisAccess `json:"analysis,omitempty"`
}

func DefaultRuntimeChatConfig() RuntimeChatConfig {
	return RuntimeChatConfig{PrivateUsers: []string{}, Names: []string{"小碗", "大碗"}, AmbientGroups: []string{}, SamplePercent: 100,
		StartHour: 8, EndHour: 2, DailyCalls: 1800, HourlyReplies: 100, DailyReplies: 1000,
		ImageInputEnabled: true, WebEnabled: true, MemesEnabled: true, CollectMemes: true,
		MediaSamplePercent: 10, MediaDailyCalls: 100, ContextWindowTokens: 65536,
		ProactiveGroups: []string{}, ProactiveTimes: []string{"12:00", "14:00", "18:00", "21:00"}, ProactiveIdleMinutes: 10,
		WelcomeEnabled: true, WelcomeMessage: "欢迎 {name} 加入本群！我是小碗，可以陪大家聊天，也能查询余额和今日用量。发送“帮助”查看功能，账户查询需要先绑定。"}
}

func validateRuntimeChat(c Config) error {
	r := c.RuntimeChat
	if !r.Enabled {
		return nil
	}
	seenUsers := map[string]bool{}
	for _, user := range r.PrivateUsers {
		if !runtimeNumericID.MatchString(user) || user == c.AppID || seenUsers[user] {
			return errors.New("私聊用户须为不重复的有效 QQ 号，不能填写机器人自身")
		}
		seenUsers[user] = true
	}
	if access := r.Analysis; access != nil && access.Owner != "" && !seenUsers[access.Owner] {
		return errors.New("数据分析负责人须在私聊名单内")
	}
	if len(r.ProactiveGroups) > 100 || len(r.ProactiveTimes) > 24 || r.ProactiveIdleMinutes < 0 || r.ProactiveIdleMinutes > 1440 {
		return errors.New("热群最多配置 100 个群、24 个时间点，安静时长须为 0～1440 分钟")
	}
	if r.ProactiveEnabled && (len(r.ProactiveGroups) == 0 || len(r.ProactiveTimes) == 0) {
		return errors.New("启用指定时点热群时请选择已开放群并填写北京时间点")
	}
	seenTimes := map[string]bool{}
	for _, slot := range r.ProactiveTimes {
		if parsed, err := time.Parse("15:04", slot); err != nil || parsed.Format("15:04") != slot || seenTimes[slot] {
			return errors.New("热群时间须为不重复的北京时间 HH:MM，例如 12:00")
		}
		seenTimes[slot] = true
	}
	for _, group := range r.ProactiveGroups {
		if !c.allows(group) {
			return errors.New("热群只能选择已开放群")
		}
	}
	if len(r.Names) == 0 || len(r.Names) > 12 || len(r.AmbientGroups) > 100 {
		return errors.New("机器人称呼须为 1～12 个，接话群最多 100 个")
	}
	for _, name := range r.Names {
		if strings.TrimSpace(name) == "" || len([]rune(name)) > 40 || strings.ContainsAny(name, "\r\n") {
			return errors.New("机器人称呼须为 1～40 字")
		}
	}
	for _, group := range r.AmbientGroups {
		if !c.allows(group) {
			return errors.New("自主接话群须属于已开放群")
		}
	}
	if r.SamplePercent < 0 || r.SamplePercent > 100 || r.MediaSamplePercent < 0 || r.MediaSamplePercent > 100 ||
		r.StartHour < 0 || r.StartHour > 23 || r.EndHour < 0 || r.EndHour > 23 ||
		r.DailyCalls < 0 || r.DailyCalls > 100000 || r.HourlyReplies < 0 || r.HourlyReplies > 100000 ||
		r.DailyReplies < 0 || r.DailyReplies > 100000 || r.MediaDailyCalls < 0 || r.MediaDailyCalls > 100000 ||
		r.ContextWindowTokens < 8192 || r.ContextWindowTokens > 262144 {
		return errors.New("群聊时段、比例、额度或模型上下文容量超出范围")
	}
	if len([]rune(r.WelcomeMessage)) > 1000 || (r.WelcomeEnabled && strings.TrimSpace(r.WelcomeMessage) == "") {
		return errors.New("启用新人欢迎时请填写欢迎语，最多 1000 字")
	}
	return nil
}

func (c *Config) retireNativeChat() {
	if c.RuntimeChat.Enabled {
		c.Autonomous = AutonomousConfig{}
		c.HistoryMessages = 0
		c.MemeEnabled = false
	}
}

// Omit obsolete controls from saved JSON and public API responses. Old jobs
// remain inspectable, but cannot re-enable the retired model path.
func (c Config) MarshalJSON() ([]byte, error) {
	type plainConfig Config
	raw, err := json.Marshal(plainConfig(c))
	if err != nil || (!c.RuntimeChat.Enabled && !c.rewardBudgetOmitted) {
		return raw, err
	}
	var values map[string]json.RawMessage
	if err = json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	if c.rewardBudgetOmitted && c.RewardBudgetDaily == nil {
		delete(values, "reward_budget_daily")
	}
	if c.RuntimeChat.Enabled {
		for _, name := range []string{"autonomous", "history_messages", "meme_enabled"} {
			delete(values, name)
		}
	}
	return json.Marshal(values)
}

func runtimePolicy(c Config) map[string]any {
	r := c.RuntimeChat
	privateUsers := []string{}
	if r.PrivateChatEnabled {
		privateUsers = append(privateUsers, r.PrivateUsers...)
	}
	sort.Strings(privateUsers)
	commands := []string{"帮助", "签到", "我的余额", "余额", "今日用量", "用量", "今日排行榜", "今日排行版", "成长任务", "邀请奖励", "邀请活动", "我的邀请", "我的奖励", "抽奖", "抽奖次数", "我的抽奖", "抽奖活动", "渠道状态", "渠道", "监控", "渠道监控", "生图", "画图", "价格", "绑定", "确认", "解绑", "转账", "领码"}
	for _, command := range c.CustomCommands {
		if command.Enabled {
			commands = append(commands, strings.TrimPrefix(command.Command, "/"))
		}
	}
	knowledgePrompt := ""
	if c.SiteKnowledge.Enabled {
		knowledgePrompt += "\n\n站点公开知识：\n" + c.SiteKnowledge.Content
		for _, entry := range c.SiteKnowledge.Entries {
			if entry.Enabled {
				knowledgePrompt += "\n" + entry.Title + "\n" + entry.Content + "\n" + entry.URL
			}
		}
	}
	api := "openai-completions"
	if c.ChatProtocol == "responses" {
		api = "openai-responses"
	}
	policy := map[string]any{
		"enabled": c.Enabled && r.Enabled, "chat_disabled": c.ChatDisabled,
		"bot_id": c.AppID, "groups": c.AllowedGroups, "group_policies": c.GroupPolicies,
		// Group administrators are not global owners. Keep the exact bot/group scope.
		"owners": []string{}, "group_admins": c.GroupAdmins, "private_users": privateUsers, "business_commands": commands, "business_observation": true,
		"private_chat_enabled": r.PrivateChatEnabled,
		"model":                c.ChatModel, "scene_models": c.SceneModels, "model_base_url": c.BaseURL, "model_api": api, "model_api_key": c.APIKey,
		"persona": c.SystemPrompt + knowledgePrompt, "base_persona": c.SystemPrompt, "knowledge_prompt": knowledgePrompt,
		"reply_settings": c.ReplySettings, "reply_settings_version": sectionVersion(c, "reply-settings"),
		"max_output_tokens": c.MaxOutputTokens, "context_window_tokens": r.ContextWindowTokens,
		"daily_chat_limit": c.DailyChatLimit, "total_daily_chat_limit": c.TotalDailyChatLimit,
		"cooldown_seconds": c.CooldownSeconds, "user_hourly_limit": 60,
		"names": r.Names, "ambient_enabled": r.AmbientEnabled, "ambient_groups": r.AmbientGroups,
		"ambient_sample_percent": r.SamplePercent, "active_start_hour": r.StartHour, "active_end_hour": r.EndHour,
		"ambient_daily_calls": r.DailyCalls, "ambient_hourly_replies": r.HourlyReplies, "ambient_daily_replies": r.DailyReplies,
		"image_input_enabled": r.ImageInputEnabled, "ambient_media_daily_calls": r.MediaDailyCalls,
		"moderation_enabled": c.Moderation.Enabled, "moderation_groups": c.Moderation.Groups,
		"web_enabled": r.WebEnabled, "memes_enabled": r.MemesEnabled, "collect_memes": r.CollectMemes, "image_generation_enabled": c.ImageEnabled,
		"timezone": "Asia/Shanghai", "proactive_enabled": r.ProactiveEnabled,
		"proactive_groups": r.ProactiveGroups, "proactive_times": r.ProactiveTimes,
		"proactive_idle_minutes": r.ProactiveIdleMinutes, "welcome_enabled": r.WelcomeEnabled,
	}
	if c.BackupEnabled {
		policy["backup_connection"] = map[string]string{"model": c.BackupModel, "model_base_url": c.BackupBaseURL, "model_api_key": c.BackupAPIKey}
	}
	if r.Analysis != nil && c.allowsAnalysis(r.Analysis.Owner) {
		policy["analysis"] = map[string]string{"owner": r.Analysis.Owner, "version": c.analysisVersion()}
	}
	return policy
}

func (c Config) allowsPrivateChat(member string) bool {
	if !c.Enabled || !c.RuntimeChat.Enabled || c.ChatDisabled || !c.RuntimeChat.PrivateChatEnabled {
		return false
	}
	for _, user := range c.RuntimeChat.PrivateUsers {
		if user == member {
			return true
		}
	}
	return false
}

func runtimeRevision(policy map[string]any) string {
	raw, _ := json.Marshal(policy)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type ChatRuntimeStatus struct {
	Enabled          bool                `json:"enabled"`
	Connected        bool                `json:"connected"`
	Revision         string              `json:"revision"`
	ExpectedRevision string              `json:"expected_revision"`
	LastSeenAt       *time.Time          `json:"last_seen_at,omitempty"`
	Sessions         int64               `json:"sessions"`
	Messages         int64               `json:"messages"`
	Summaries        int64               `json:"summaries"`
	Day              string              `json:"day"`
	DailyCalls       int64               `json:"daily_calls"`
	DailySent        int64               `json:"daily_sent"`
	DailyFailed      int64               `json:"daily_failed"`
	Unconfirmed      int64               `json:"unconfirmed"`
	Queued           int64               `json:"queued"`
	Active           int64               `json:"active"`
	MetricsAvailable bool                `json:"metrics_available"`
	Recent           []ChatRuntimeRecord `json:"recent"`
}

// Deliberately excludes message contents, model output and credentials.
type ChatRuntimeRecord struct {
	ID        string `json:"id"`
	Scope     string `json:"scope"`
	Sender    string `json:"sender"`
	MessageID string `json:"message_id"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
}

func (s *Service) ChatRuntimeStatus(c Config) ChatRuntimeStatus {
	s.chatRuntimeMu.Lock()
	out := s.chatRuntimeStatus
	s.chatRuntimeMu.Unlock()
	out.Enabled = c.RuntimeChat.Enabled
	out.ExpectedRevision = runtimeRevision(runtimePolicy(c))
	out.Connected = out.Enabled && out.LastSeenAt != nil && time.Since(*out.LastSeenAt) < 45*time.Second && out.Revision == out.ExpectedRevision
	out.MetricsAvailable = out.Connected && out.Day == day(time.Now())
	return out
}

func (s *Service) ServeRuntime(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, err := s.Config(req.Context())
	if err != nil {
		http.Error(w, "runtime configuration unavailable", http.StatusServiceUnavailable)
		return
	}
	provided := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	if !runtimeAuthorized(c, req, provided) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if req.Method == http.MethodGet {
		policy := runtimePolicy(c)
		policy["revision"] = runtimeRevision(policy)
		_ = json.NewEncoder(w).Encode(policy)
		return
	}
	if req.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if strings.HasSuffix(req.URL.Path, "/answer-quality") {
		s.recordQuality(w, req, c)
		return
	}
	var report ChatRuntimeStatus
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 32<<10))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(&report) != nil || decoder.Decode(&extra) != io.EOF || !validRuntimeReport(report) {
		http.Error(w, "invalid runtime report", http.StatusBadRequest)
		return
	}
	now := time.Now()
	report.LastSeenAt = &now
	s.chatRuntimeMu.Lock()
	s.chatRuntimeStatus = report
	s.chatRuntimeMu.Unlock()
	if req.Header.Get("X-QQ-Review") == "1" && report.Revision == runtimeRevision(runtimePolicy(c)) {
		task, err := s.claimReview(req.Context(), c)
		if err != nil {
			http.Error(w, "review_unavailable", 500)
			return
		}
		if task != nil {
			_ = json.NewEncoder(w).Encode(map[string]*reviewTask{"review": task})
			return
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func validRuntimeReport(r ChatRuntimeStatus) bool {
	if len(r.Revision) != 64 || len(r.Recent) > 20 {
		return false
	}
	if r.Day != "" {
		if _, err := time.Parse("2006-01-02", r.Day); err != nil {
			return false
		}
	}
	for _, n := range []int64{r.Sessions, r.Messages, r.Summaries, r.DailyCalls, r.DailySent, r.DailyFailed, r.Unconfirmed, r.Queued, r.Active} {
		if n < 0 {
			return false
		}
	}
	for _, item := range r.Recent {
		if len(item.ID) > 128 || len(item.Scope) > 128 || len(item.Sender) > 128 || len(item.MessageID) > 128 || len(item.Reason) > 100 || item.Created < 0 || item.Updated < item.Created {
			return false
		}
		switch item.Status {
		case "queued", "running", "generated", "skipped", "sent", "sending", "unconfirmed", "partial", "failed", "interrupted", "expired", "rejected", "cancelled":
		default:
			return false
		}
	}
	return true
}

func runtimeAuthorized(c Config, req *http.Request, provided string) bool {
	return strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") && c.AppSecret != "" &&
		subtle.ConstantTimeCompare([]byte(provided), []byte(c.AppSecret)) == 1 && req.Header.Get("X-Self-ID") == c.AppID
}
