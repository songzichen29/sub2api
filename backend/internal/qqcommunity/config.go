package qqcommunity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

const configKey = "qqc_config"

// Accept saved settings and older clients using turns without copying any old
// per-member conversations into the new shared group history. Explicit zero
// still disables history; the new message count takes precedence when present.
func (c *Config) UnmarshalJSON(data []byte) error {
	type configJSON Config
	decoded := configJSON(*c)
	decoded.CommandReplyFormat = "image"
	decoded.Moderation = DefaultModerationConfig()
	decoded.Autonomous = DefaultAutonomousConfig()
	decoded.HealthNotifications = DefaultHealthNotificationConfig()
	decoded.RuntimeChat = DefaultRuntimeChatConfig()
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	// 只开私聊时仍向管理页和桥提供空数组，空名单不授予任何群权限。
	if decoded.AllowedGroups == nil {
		decoded.AllowedGroups = []string{}
	}
	// Spam reporting is retired. Ignore the old switch in saved settings and
	// requests so it cannot collect evidence or authorize queued punishments.
	decoded.Moderation.ReportEnabled = false
	var history struct {
		RewardBudget json.RawMessage `json:"reward_budget_daily"`
		Messages     *int            `json:"history_messages"`
		Turns        *int            `json:"history_turns"`
		RuntimeChat  struct {
			PrivateChatEnabled *bool    `json:"private_chat_enabled"`
			PrivateUsers       []string `json:"private_users"`
		} `json:"runtime_chat"`
	}
	if err := json.Unmarshal(data, &history); err != nil {
		return err
	}
	// 老配置仅允许群管理员私聊；升级保留原名单，显式开关和空名单不再继承管理员。
	if history.RuntimeChat.PrivateChatEnabled == nil && history.RuntimeChat.PrivateUsers == nil {
		seen := map[string]bool{}
		for _, admin := range decoded.GroupAdmins {
			if admin.AppID == decoded.AppID && runtimeNumericID.MatchString(admin.MemberID) && !seen[admin.MemberID] {
				decoded.RuntimeChat.PrivateUsers = append(decoded.RuntimeChat.PrivateUsers, admin.MemberID)
				seen[admin.MemberID] = true
			}
		}
		decoded.RuntimeChat.PrivateChatEnabled = len(decoded.RuntimeChat.PrivateUsers) > 0
	}
	switch {
	case history.Messages != nil:
		decoded.HistoryMessages = *history.Messages
	case history.Turns != nil:
		if *history.Turns < 0 || *history.Turns > 20 {
			return errors.New("历史轮数超出范围")
		}
		decoded.HistoryMessages = *history.Turns * 2
	default:
		decoded.HistoryMessages = 12
	}
	// 旧客户端没有预算字段；只有明确提交 null 才能取消已有上限。
	decoded.rewardBudgetOmitted = history.RewardBudget == nil
	*c = Config(decoded)
	c.retireNativeChat()
	return nil
}

type Encryptor interface {
	Encrypt(string) (string, error)
	Decrypt(string) (string, error)
}
type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *row
}

func (s *Service) loadConfig(ctx context.Context, db queryRower) (Config, error) {
	c := DefaultConfig()
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, configKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal([]byte(raw), &c); err != nil {
		return c, fmt.Errorf("QQ 配置读取失败")
	}
	for _, p := range []*string{&c.AppSecret, &c.APIKey, &c.ImageAPIKey, &c.BackupAPIKey} {
		if *p != "" {
			*p, err = s.encryptor.Decrypt(*p)
			if err != nil {
				return c, fmt.Errorf("QQ 凭据解密失败，请检查固定加密密钥")
			}
		}
	}
	return c, nil
}
func (s *Service) Config(ctx context.Context) (Config, error) { return s.loadConfig(ctx, s.db) }

// Authorize writes against the current settings, then keep them stable until
// commit. Always take this lock before any binding, reward or usage lock.
func (s *Service) lockConfig(ctx context.Context, tx *transaction) (Config, error) {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(71427101)`); err != nil {
		return Config{}, err
	}
	return s.loadConfig(ctx, tx)
}

func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("地址必须是完整的 HTTP(S) URL，不能包含密码、查询参数或片段")
	}
	return nil
}
func validateConfig(c Config) error {
	if err := validateReplySettings(c.ReplySettings); err != nil {
		return err
	}
	if err := validateRuntimeChat(c); err != nil {
		return err
	}
	if c.CommandReplyFormat != "" && c.CommandReplyFormat != "image" && c.CommandReplyFormat != "text" {
		return errors.New("指令回复方式必须为图片或文字")
	}
	q := c.NotificationQuietHours
	if q.StartHour < 0 || q.StartHour > 23 || q.EndHour < 0 || q.EndHour > 23 || (q.Enabled && q.StartHour == q.EndHour) {
		return errors.New("通知静默开始与结束小时须在 0～23 之间且不能相同")
	}
	if c.Enabled && c.ImageEnabled {
		base, key := imageConnection(c)
		if base == "" || key == "" {
			return errors.New("启用生图须配置可用的生图地址和密钥（或复用聊天连接）")
		}
	}
	if err := validateGroupPolicies(c); err != nil {
		return err
	}
	if budget := c.RewardBudgetDaily; budget != nil && (math.IsNaN(*budget) || math.IsInf(*budget, 0) || *budget < 0 || *budget > 1000000) {
		return errors.New("每日余额奖励上限须在 0 到 1000000 USD 之间")
	}
	if math.IsNaN(c.RewardAlertDaily) || math.IsInf(c.RewardAlertDaily, 0) || c.RewardAlertDaily < 0 || c.RewardAlertDaily > 1000000 {
		return errors.New("每日奖励预警线须在 0 到 1000000 USD 之间")
	}
	if err := validateModeration(c); err != nil {
		return err
	}
	if err := validateHealthNotifications(c); err != nil {
		return err
	}
	if err := validateAutonomous(c); err != nil {
		return err
	}
	if err := validatePriceNotifications(c); err != nil {
		return err
	}
	if err := validateCustomCommands(c.CustomCommands); err != nil {
		return err
	}
	if err := validateGroupAdmins(c); err != nil {
		return err
	}
	if err := validateSiteKnowledge(c.SiteKnowledge); err != nil {
		return err
	}
	if c.ChatProtocol != "responses" && c.ChatProtocol != "chat_completions" {
		return errors.New("聊天接口模式不正确")
	}
	for scene, model := range c.SceneModels {
		switch scene {
		case "ambient", "query", "analysis", "vision", "web":
		default:
			return errors.New("未知的聊天场景")
		}
		if len(model) > 200 || strings.TrimSpace(model) != model {
			return errors.New("场景模型名称无效")
		}
	}
	if len(c.BackupModel) > 200 || (c.BackupEnabled && (c.BackupBaseURL == "" || c.BackupAPIKey == "" || c.BackupModel == "")) {
		return errors.New("启用备用连接须填写地址、独立 API Key 和模型")
	}
	for _, u := range []string{c.BaseURL, c.ImageBaseURL, c.BackupBaseURL} {
		if u != "" {
			if err := validateURL(u); err != nil {
				return err
			}
		}
	}
	for _, n := range []int{c.DailyChatLimit, c.DailyImageLimit, c.TotalDailyChatLimit, c.TotalDailyImageLimit, c.InviteDailyLimit} {
		if n < 0 || n > 100000 {
			return errors.New("每日次数必须在 0 到 100000 之间；0 表示禁止")
		}
	}
	if c.MaxOutputTokens < 64 || c.MaxOutputTokens > 8192 || c.HistoryMessages < 0 || c.HistoryMessages > 100 || c.CooldownSeconds < 0 || c.CooldownSeconds > 3600 {
		return errors.New("输出长度、历史消息条数（0～100）或冷却时间超出范围")
	}
	for _, n := range []float64{c.CheckinReward, c.InviteReward} {
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1000 || math.Abs(n*1e8-math.Round(n*1e8)) > 0.001 {
			return errors.New("奖励需为 0 到 1000 之间的数值，最多 8 位小数；0 表示关闭")
		}
	}
	if err := validateRechargeRequirement(c.inviteRechargeRequirement()); err != nil {
		return err
	}
	if math.IsNaN(c.TransferFeePercent) || math.IsInf(c.TransferFeePercent, 0) || c.TransferFeePercent < 0 || c.TransferFeePercent > 100 {
		return errors.New("手续费比例须在 0 到 100 之间")
	}
	if math.IsNaN(c.TransferMinAmount) || math.IsInf(c.TransferMinAmount, 0) || c.TransferMinAmount < 0 || c.TransferMinAmount > 1000000 {
		return errors.New("最小转账金额须在 0 到 1000000 之间")
	}
	if math.IsNaN(c.TransferMaxAmount) || math.IsInf(c.TransferMaxAmount, 0) || c.TransferMaxAmount < 0 {
		return errors.New("最大转账金额不能为负数")
	}
	if c.TransferMaxAmount > 0 && c.TransferMaxAmount < c.TransferMinAmount {
		return errors.New("最大转账金额不能小于最小转账金额")
	}
	promptLimit := 8000
	if c.RuntimeChat.Enabled {
		promptLimit = 64000
	}
	if len(c.SystemPrompt) > promptLimit || len(c.ChatModel) > 200 || len(c.ImageModel) > 200 || len(c.AllowedGroups) > 100 {
		return errors.New("配置内容过长")
	}
	for _, g := range c.AllowedGroups {
		if len(g) < 1 || len(g) > 128 || strings.ContainsAny(g, " \r\n\t") {
			return errors.New("群 OpenID 格式不正确")
		}
	}
	if c.ImageSize != "1024x1024" && c.ImageSize != "1536x1024" && c.ImageSize != "1024x1536" && c.ImageSize != "auto" {
		return errors.New("图片尺寸不正确")
	}
	if !validImageOutputFormat(c.ImageOutputFormat) {
		return errors.New("生图格式须为默认、png、jpeg、webp 或 gif")
	}
	if c.Enabled && (c.AppID == "" || c.AppSecret == "") {
		return errors.New("启用前请填写机器人 QQ 和 OneBot Token")
	}
	if c.Enabled && !c.RuntimeChat.Enabled && len(c.AllowedGroups) == 0 {
		return errors.New("启用群机器人前请配置允许使用的群")
	}
	if c.Enabled && !c.ChatDisabled && (c.BaseURL == "" || c.APIKey == "" || c.ChatModel == "") {
		return errors.New("启用 AI 聊天前请填写中转地址、API Key 和聊天模型；也可先关闭 AI 聊天")
	}
	if c.Enabled && c.ImageEnabled && c.ImageModel == "" {
		return errors.New("请填写生图模型")
	}
	if c.ImageBaseURL != "" && c.ImageAPIKey == "" {
		return errors.New("使用独立生图地址时，请填写独立生图 API Key")
	}
	return nil
}

func (s *Service) SaveConfig(ctx context.Context, c Config) (Config, error) {
	return s.saveConfig(ctx, func(Config) Config { return c })
}

// SaveBasicConfig preserves activity settings under the same lock as invitation edits.
func (s *Service) SaveBasicConfig(ctx context.Context, c Config) (Config, error) {
	return s.saveConfigChecked(ctx, func(old Config) (Config, error) {
		if err := checkConfigVersion(ctx, old); err != nil {
			return old, err
		}
		// Knowledge has its own independently versioned module. Legacy clients
		// saving the full basic configuration must not erase or overwrite it.
		if c.rewardBudgetOmitted && c.RewardBudgetDaily == nil {
			c.RewardBudgetDaily = old.RewardBudgetDaily
		}
		c.SiteKnowledge = old.SiteKnowledge
		c.ReplySettings = old.ReplySettings
		c.InviteReward = old.InviteReward
		c.InviteDailyLimit = old.InviteDailyLimit
		c.InviteMinRechargeTotal = old.InviteMinRechargeTotal
		c.InviteMinRecharge30d = old.InviteMinRecharge30d
		c.InviteRechargeWindowDays = old.InviteRechargeWindowDays
		c.CheckinReward = old.CheckinReward
		c.TransferEnabled = old.TransferEnabled
		c.TransferFeePercent = old.TransferFeePercent
		c.TransferMinAmount = old.TransferMinAmount
		c.TransferMaxAmount = old.TransferMaxAmount
		return c, nil
	}, "")
}

func (s *Service) saveConfig(ctx context.Context, update func(Config) Config) (Config, error) {
	return s.saveConfigChecked(ctx, func(c Config) (Config, error) { return update(c), nil }, "")
}

func (s *Service) saveConfigChecked(ctx context.Context, update func(Config) (Config, error), section string) (Config, error) {
	return s.saveConfigTransaction(ctx, update, section, nil)
}

func (s *Service) saveConfigTransaction(ctx context.Context, update func(Config) (Config, error), section string, beforeCommit func(*transaction, Config) error) (Config, error) {
	var c Config
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(71427101)`); err != nil {
		return c, err
	}
	old, err := s.loadConfig(ctx, tx)
	if err != nil {
		return c, err
	}
	c, err = update(old)
	if err != nil {
		return c, err
	}
	if section == "reply-settings" {
		c.ReplySettings.Revision = old.ReplySettings.Revision + 1
	}
	if old.RuntimeChat.Enabled && !c.RuntimeChat.Enabled {
		c.RuntimeChat = old.RuntimeChat
	}
	// 旧版页面不认识分析授权；显式提交空负责人表示关闭。
	if prior := old.RuntimeChat.Analysis; c.RuntimeChat.Analysis == nil && prior != nil {
		c.RuntimeChat.Analysis = prior
		if prior.Owner != "" && !slices.Contains(c.RuntimeChat.PrivateUsers, prior.Owner) {
			c.RuntimeChat.Analysis = &AnalysisAccess{}
		}
	}
	c.retireNativeChat()
	c.SectionVersions = nil
	c.Moderation.ReportEnabled = false
	c.CustomCommands = normalizeCustomCommands(c.CustomCommands)
	c.SiteKnowledge = normalizeSiteKnowledge(old.SiteKnowledge, c.SiteKnowledge)
	c.AppID = strings.TrimSpace(c.AppID)
	if old.AppID != "" && old.AppID != c.AppID && c.RuntimeChat.Analysis != nil && c.RuntimeChat.Analysis.Owner != "" {
		return c, errors.New("更换机器人前请先关闭私聊数据分析，再为新账号单独授权")
	}
	c.GroupAdmins = normalizeGroupAdmins(c.GroupAdmins)
	c.Moderation.Exemptions = normalizeModerationExemptions(c.Moderation.Exemptions)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.BackupBaseURL = strings.TrimRight(strings.TrimSpace(c.BackupBaseURL), "/")
	c.BackupModel = strings.TrimSpace(c.BackupModel)
	c.ImageBaseURL = strings.TrimRight(strings.TrimSpace(c.ImageBaseURL), "/")
	// Exemptions predate per-entry AppID fields. Never reinterpret an existing
	// member OpenID under a different application, including an unassigned legacy
	// config. The operator must explicitly clear and then reselect identities.
	if old.AppID != c.AppID && len(c.Moderation.Exemptions) > 0 {
		return c, errors.New("更换机器人 AppID 前请先清空消息治理白名单，保存后再更换机器人并重新选择成员")
	}
	if old.AppID != "" && old.AppID != c.AppID {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qqc_bindings WHERE app_id=$1`, old.AppID).Scan(&n); err != nil {
			return c, err
		}
		if n > 0 {
			return c, errors.New("已有账号绑定，不能直接更换机器人 AppID")
		}
		if c.AppSecret == "" && !c.ClearAppSecret {
			return c, errors.New("更换 AppID 时请同时填写新的 AppSecret")
		}
	}
	if old.BaseURL != "" && old.BaseURL != c.BaseURL && c.APIKey == "" && !c.ClearAPIKey {
		return c, errors.New("修改中转地址时请重新填写 API Key")
	}
	if old.BackupBaseURL != c.BackupBaseURL && old.BackupAPIKey != "" && c.BackupAPIKey == "" && !c.ClearBackupAPIKey {
		return c, errors.New("修改备用地址时请重新填写或清除备用 API Key")
	}
	if old.ImageBaseURL != "" && old.ImageBaseURL != c.ImageBaseURL && c.ImageAPIKey == "" && !c.ClearImageAPIKey {
		return c, errors.New("修改生图地址时请重新填写或清除生图 API Key")
	}
	merge := func(dst *string, prev string, clear bool) {
		if clear {
			*dst = ""
		} else if *dst == "" {
			*dst = prev
		}
	}
	merge(&c.AppSecret, old.AppSecret, c.ClearAppSecret)
	merge(&c.APIKey, old.APIKey, c.ClearAPIKey)
	merge(&c.BackupAPIKey, old.BackupAPIKey, c.ClearBackupAPIKey)
	c.ClearBackupAPIKey = false
	merge(&c.ImageAPIKey, old.ImageAPIKey, c.ClearImageAPIKey)
	c.ClearAppSecret = false
	c.ClearAPIKey = false
	c.ClearImageAPIKey = false
	if err = validateConfig(c); err != nil {
		return c, err
	}
	if err = resetSpamReports(ctx, tx, old, c); err != nil {
		return c, err
	}
	if (old.Moderation.Enabled || c.Moderation.Enabled) && moderationPolicy(old) != moderationPolicy(c) {
		// Retain replay tombstones, but never reuse old counting windows after a
		// disable/enable cycle or policy change. Successful mutes are not lifted.
		if _, err = tx.ExecContext(ctx, `UPDATE qqc_moderation_events SET policy_hash='' WHERE app_id=$1`, old.AppID); err != nil {
			return c, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE qqc_moderation_members m SET cooldown_until=LEAST(cooldown_until,NOW()),active_incident_id='' WHERE app_id=$1 AND NOT EXISTS(SELECT 1 FROM qqc_moderation_operations o WHERE o.incident_id=m.active_incident_id AND o.kind='mute' AND o.status IN ('started','succeeded','unconfirmed'))`, old.AppID); err != nil {
			return c, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE qqc_moderation_operations o SET status='cancelled',error='配置或白名单已变更，取消处罚',finished_at=NOW() FROM qqc_moderation_incidents i WHERE i.id=o.incident_id AND i.app_id=$1 AND o.status='queued'`, old.AppID); err != nil {
			return c, err
		}
	}
	if err = resetAutonomous(ctx, tx, old, c); err != nil {
		return c, err
	}
	if err = s.resetHealthNotifications(ctx, tx, old, c); err != nil {
		return c, err
	}
	if err = s.resetPriceNotifications(ctx, tx, old, c); err != nil {
		return c, err
	}
	if c.AppID != "" && (c.HistoryMessages == 0 || !c.Enabled) {
		if _, err = tx.ExecContext(ctx, `DELETE FROM qqc_group_messages WHERE app_id=$1`, c.AppID); err != nil {
			return c, err
		}
	}
	if section != "" {
		history := []ConfigChange{}
		if _, err = readActivityConfig(ctx, tx, configHistoryKey, &history); err != nil {
			return c, err
		}
		change := ConfigChange{At: time.Now(), Section: section, Before: publicSection(old, section), After: publicSection(c, section)}
		if section == "reply-settings" && c.ReplySettings.LastOperation != nil {
			change.Actor = c.ReplySettings.LastOperation.Actor
		}
		history = append([]ConfigChange{change}, history...)
		if len(history) > 30 {
			history = history[:30]
		}
		rawHistory, marshalErr := json.Marshal(history)
		if marshalErr != nil {
			return c, marshalErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, configHistoryKey, string(rawHistory)); err != nil {
			return c, err
		}
	}
	stored := c
	for _, p := range []*string{&stored.AppSecret, &stored.APIKey, &stored.ImageAPIKey, &stored.BackupAPIKey} {
		if *p != "" {
			if !s.encryptionReady {
				return c, errors.New("请先配置固定 TOTP_ENCRYPTION_KEY，再保存机器人密钥")
			}
			*p, err = s.encryptor.Encrypt(*p)
			if err != nil {
				return c, errors.New("凭据加密失败")
			}
		}
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return c, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, configKey, string(raw))
	if err != nil {
		return c, err
	}
	if beforeCommit != nil {
		if err = beforeCommit(tx, old); err != nil {
			return c, err
		}
	}
	if err = tx.Commit(); err != nil {
		return c, err
	}
	s.wakePriceMonitor()
	return c.Public(), nil
}
