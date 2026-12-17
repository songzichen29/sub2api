package qqcommunity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

func randomID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func codeHash(code string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(h[:])
}
func day(now time.Time) string {
	return now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
}

func (s *Service) Binding(ctx context.Context, app string, user int64) (*Binding, *BindRequest, error) {
	var b Binding
	err := s.db.QueryRowContext(ctx, `SELECT app_id,member_id,group_id,nickname,user_id,created_at FROM qqc_bindings WHERE app_id=$1 AND user_id=$2`, app, user).Scan(&b.AppID, &b.MemberID, &b.GroupID, &b.Nickname, &b.UserID, &b.CreatedAt)
	if err == nil {
		return &b, nil, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	var r BindRequest
	err = s.db.QueryRowContext(ctx, `SELECT member_id,group_id,nickname,expires_at FROM qqc_bind_requests WHERE user_id=$1 AND app_id=$2 AND expires_at>NOW()`, user, app).Scan(&r.MemberID, &r.GroupID, &r.Nickname, &r.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return nil, &r, nil
}
func (s *Service) CreateBindingCode(ctx context.Context, user int64) (BindRequest, error) {
	c, err := s.Config(ctx)
	if err != nil {
		return BindRequest{}, err
	}
	if !c.Enabled {
		return BindRequest{}, ErrDisabled
	}
	r := BindRequest{Code: randomID(), ExpiresAt: time.Now().Add(10 * time.Minute)}
	_, err = s.db.ExecContext(ctx, `INSERT INTO qqc_bind_requests(user_id,app_id,code_hash,expires_at) VALUES($1,$2,$3,$4)
 ON CONFLICT(user_id) DO UPDATE SET app_id=EXCLUDED.app_id,code_hash=EXCLUDED.code_hash,expires_at=EXCLUDED.expires_at,member_id='',nickname='',group_id=''`, user, c.AppID, codeHash(r.Code), r.ExpiresAt)
	return r, err
}
func (s *Service) claimBinding(ctx context.Context, c Config, e Event, code, requestID string) (string, bool) {
	if len(code) != 24 {
		return "绑定码格式无效，请从网站个人资料页复制。", false
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "绑定失败，请稍后重试。", false
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE qqc_bind_requests SET member_id=$1,nickname=$2,group_id=$3
WHERE app_id=$4 AND code_hash=$5 AND expires_at>clock_timestamp() AND member_id=''
AND EXISTS(SELECT 1 FROM qqc_private_bind_sessions s WHERE s.app_id=$4 AND s.member_id=$1 AND s.request_id=$6 AND s.group_id=$3 AND s.expires_at>clock_timestamp())
AND NOT EXISTS(SELECT 1 FROM qqc_binding_commands p WHERE p.app_id=$4 AND p.member_id=$1 AND p.request_id=$6 AND delivered=FALSE)`,
		e.Author.MemberID, limitText(e.Author.Username, 100), e.GroupID, c.AppID, codeHash(code), requestID)
	if err != nil {
		return "绑定失败，请稍后重试。", false
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return "绑定码或私聊会话无效、已使用或已过期，请在群里重新发送 /绑定 并使用最新绑定码。", false
	}
	// Consume the same session atomically with the code claim. Concurrent private
	// submissions must not claim multiple website accounts for one exchange.
	res, err = tx.ExecContext(ctx, `DELETE FROM qqc_private_bind_sessions WHERE app_id=$1 AND member_id=$2 AND request_id=$3`, c.AppID, e.Author.MemberID, requestID)
	if err != nil {
		return "绑定失败，请稍后重试。", false
	}
	n, err = res.RowsAffected()
	if err != nil || n != 1 {
		return "私聊会话已更新，请按最新私聊提示重新提交。", false
	}
	if _, err = tx.ExecContext(ctx, `UPDATE qqc_binding_commands SET user_id=(SELECT user_id FROM qqc_bind_requests WHERE app_id=$1 AND code_hash=$4) WHERE app_id=$1 AND member_id=$2 AND request_id=$3 AND delivered=TRUE`, c.AppID, e.Author.MemberID, requestID, codeHash(code)); err != nil {
		return "绑定失败，请稍后重试。", false
	}
	if err = tx.Commit(); err != nil {
		return "绑定失败，请稍后重试。", false
	}
	return "绑定申请已受理，请在网站个人资料页核对 QQ 号并确认。", true
}
func (s *Service) ConfirmBinding(ctx context.Context, user int64, member string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return err
	}
	if !c.Enabled {
		return ErrDisabled
	}
	var r BindRequest
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,273))`, c.AppID); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT r.member_id,r.group_id,r.nickname,r.expires_at FROM qqc_bind_requests r JOIN users u ON u.id=r.user_id
WHERE r.user_id=$1 AND r.app_id=$2 AND r.expires_at>clock_timestamp() AND u.status='active' AND u.deleted_at IS NULL
FOR UPDATE OF r FOR NO KEY UPDATE OF u`, user, c.AppID).Scan(&r.MemberID, &r.GroupID, &r.Nickname, &r.ExpiresAt)
	// Row locking can wait after the SQL expiry predicate has been evaluated.
	if err != nil || r.MemberID == "" || r.MemberID != member || !r.ExpiresAt.After(time.Now()) {
		return errors.New("绑定请求不存在、尚未收到私聊绑定码或已过期")
	}
	if !c.allows(r.GroupID) {
		return errors.New("该群已停止提供绑定服务")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO qqc_bindings(app_id,member_id,user_id,nickname,group_id) VALUES($1,$2,$3,$4,$5)`, c.AppID, r.MemberID, user, r.Nickname, r.GroupID)
	if err != nil {
		return errors.New("该 QQ 身份或网站账号已经绑定，不能重复绑定")
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM qqc_bind_requests WHERE user_id=$1`, user); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM qqc_email_bind_requests WHERE app_id=$1 AND (user_id=$2 OR member_id=$3)`, c.AppID, user, member); err != nil {
		return err
	}
	if err = enqueueBindingCommand(ctx, tx, c, user, member, r.GroupID); err != nil {
		return err
	}
	return tx.Commit()
}

func sanitizePublicBinding(e *Event, c Config) bool {
	cmd, arg := command(e.Content, c.CustomCommands...)
	if cmd != "绑定" || arg == "" {
		return false
	}
	// The code was already posted to QQ, but must not be copied into our
	// durable queue, message previews, or shared conversation history.
	e.Content = "/绑定 已公开"
	e.MsgElements = nil
	return true
}

func (s *Service) Enqueue(ctx context.Context, c Config, p Payload) (err error) {
	if p.Type == interactionCreate {
		return s.enqueueInteraction(ctx, c, p)
	}
	var e Event
	j := Job{AppID: c.AppID, EventType: p.Type}
	outcome, reason := "failed", "database_error"
	defer func() { logMembershipEvent(ctx, j, &e, "enqueue", outcome, reason) }()
	if err = json.Unmarshal(p.Data, &e); err != nil {
		reason = "invalid_payload"
		return err
	}
	if p.Type == runtimePrivateImageCreate {
		return s.enqueueRuntimePrivateImage(ctx, c, e, p.Data)
	}
	if isGroupMessageEvent(p.Type) {
		if sanitizePublicBinding(&e, c) {
			p.Data, err = json.Marshal(e)
			if err != nil {
				return err
			}
		}
	}
	j.GroupID, j.MemberID = e.GroupID, e.MemberID
	if e.GroupID == "" || len(e.GroupID) > 128 {
		outcome, reason = "ignored", "invalid_group"
		return nil
	}
	if isGroupMessageEvent(p.Type) {
		// Report evidence is independent of AI chat and shared-history settings.
		if err = s.rememberSpamReportSource(ctx, c, e, p.Type); err != nil {
			return err
		}
		blocked, moderationErr := s.moderateIncoming(ctx, c, e)
		if moderationErr != nil {
			return moderationErr
		}
		if blocked {
			outcome, reason = "ignored", "moderation_blocked"
			return nil
		}
	}
	// Disabled/unapproved ambient streams do not touch storage. Enabled groups
	// record their bounded shared context below without creating model jobs.
	if e.Author.Bot || (p.Type == groupMessageCreate && !shouldQueueGroupMessage(p.Type, e, c.CustomCommands...) && (!c.Enabled || !c.allows(e.GroupID) || (c.HistoryMessages == 0 && !c.autonomousGroup(e.GroupID) && !c.ImageEnabled))) {
		outcome, reason = "ignored", "bot_or_ambient_message"
		return nil
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO qqc_groups(app_id,group_id,last_event) VALUES($1,$2,$3) ON CONFLICT(app_id,group_id) DO UPDATE SET last_event=EXCLUDED.last_event,last_seen_at=NOW()`, c.AppID, e.GroupID, p.Type)
	if err != nil {
		return err
	}
	if !c.Enabled {
		outcome, reason = "ignored", "bot_disabled"
		return nil
	}
	if !c.allows(e.GroupID) {
		outcome, reason = "ignored", "group_not_allowed"
		return nil
	}
	switch p.Type {
	case groupAtMessageCreate, groupMessageCreate, "GROUP_JOIN_REQUEST", "GROUP_MEMBER_ADD", "GROUP_MEMBER_REMOVE":
	default:
		outcome, reason = "ignored", "unsupported_event"
		return nil
	}
	member := e.MemberID
	if isGroupMessageEvent(p.Type) {
		member = e.Author.MemberID
	}
	if member == "" || len(member) > 128 {
		outcome, reason = "ignored", "invalid_member"
		return nil
	}
	eventKey := p.ID
	if isGroupMessageEvent(p.Type) {
		if e.ID == "" {
			outcome, reason = "ignored", "missing_message_id"
			return nil
		}
		// Preserve existing keys and deduplicate delivery across both QQ events.
		eventKey = groupAtMessageCreate + ":" + e.ID
		if len(e.ID) > 1024 {
			outcome, reason = "ignored", "invalid_message_id"
			return nil
		}
		if err = s.recordGroupEvent(ctx, c, e); err != nil {
			return err
		}
		if err = s.rememberIncomingImages(ctx, c, e); err != nil {
			return err
		}
		// The external chat runtime owns the reply. Preserve moderation, history
		// and image references, then stop before model or business jobs are created.
		if ctx.Value(oneBotObserveOnlyKey{}) == true {
			outcome, reason = "ignored", "external_chat_observed"
			return nil
		}
		if c.RuntimeChat.Enabled && !isBuiltinOrCustomCommand(e, c.CustomCommands) && naturalAccountMessageCommand(e) == "" {
			outcome, reason = "ignored", "external_chat_runtime"
			return nil
		}
		if p.Type == groupMessageCreate && c.autonomousGroup(e.GroupID) && botNameCall(c.Autonomous, e) {
			return s.routeAutonomous(ctx, c, p, e, true)
		}
		if p.Type == groupMessageCreate && !unmentionedGroupCommand(e, c.CustomCommands...) && len(groupMentionIDs(e)) == 0 {
			ref, lookupErr := s.referencedMessage(ctx, c, e.GroupID, e.referenceID())
			if lookupErr != nil {
				return lookupErr
			}
			if ref == nil {
				if c.autonomousGroup(e.GroupID) {
					return s.routeAutonomous(ctx, c, p, e, true)
				}
				outcome, reason = "ignored", "ambient_message_recorded"
				return nil
			}
		}
		if c.autonomousGroup(e.GroupID) {
			if err := s.routeAutonomous(ctx, c, p, e, false); err != nil {
				return err
			}
		}
	}
	if eventKey == "" {
		reason = "missing_event_id"
		return errors.New("事件缺少唯一 ID")
	}
	// A bounded durable queue prevents unbounded work and acknowledges only after commit.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(71427102)`); err != nil {
		return err
	}
	var queued int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qqc_jobs WHERE status='queued'`).Scan(&queued); err != nil {
		return err
	}
	if queued >= 200 {
		reason = "queue_full"
		return errors.New("机器人队列已满")
	}
	jobID := randomID()
	if isGroupMessageEvent(p.Type) && containsRewardCode(e.Content) {
		clean := redactRewardCommand(e)
		p.Data, err = json.Marshal(clean)
		if err != nil {
			return err
		}
	}
	var nickname, preview string
	if isGroupMessageEvent(p.Type) {
		nickname, preview = groupMemberHint(e, c.CustomCommands...)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO qqc_jobs(id,app_id,event_key,event_type,group_id,member_id,message_id,payload,member_nickname,message_preview) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(app_id,event_key) DO UPDATE SET event_type=EXCLUDED.event_type,payload=EXCLUDED.payload,member_nickname=EXCLUDED.member_nickname,message_preview=EXCLUDED.message_preview,kind='event',trigger_reason='',decision_reason=''
 WHERE EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' AND qqc_jobs.kind='ambient_chat' AND qqc_jobs.status='queued' AND qqc_jobs.model_reserved_at IS NULL`, jobID, c.AppID, eventKey, p.Type, e.GroupID, member, e.ID, string(p.Data), nickname, preview)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if cmd, _ := command(e.Content); n > 0 && cmd == "生图" {
		if _, err = tx.ExecContext(ctx, `UPDATE qqc_jobs SET kind='image' WHERE app_id=$1 AND event_key=$2 AND status='queued'`, c.AppID, eventKey); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if n == 0 {
		outcome, reason = "duplicate", "event_already_queued"
	} else {
		j.ID = jobID
		outcome, reason = "queued", "event_accepted"
	}
	return nil
}

const jobColumns = `id,app_id,event_type,group_id,member_id,message_id,payload,kind,status,result_text,result_image,image_type,error,input_tokens,output_tokens,created_at,finished_at,trigger_reason,decision_reason,image_decision,site_query,chat_execution`

type scanner interface{ Scan(...any) error }

func nullableChatExecution(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

func scanJob(r scanner) (Job, error) {
	var j Job
	var chatExecution []byte
	err := r.Scan(&j.ID, &j.AppID, &j.EventType, &j.GroupID, &j.MemberID, &j.MessageID, &j.Payload, &j.Kind, &j.Status, &j.ResultText, &j.Image, &j.ImageType, &j.Error, &j.InputTokens, &j.OutputTokens, &j.CreatedAt, &j.FinishedAt, &j.TriggerReason, &j.DecisionReason, &j.ImageDecision, &j.SiteQuery, &chatExecution)
	j.ChatExecution = json.RawMessage(chatExecution)
	return j, err
}
func (s *Service) claimJob(ctx context.Context) (Job, error) {
	return s.claimJobLane(ctx, "")
}

func (s *Service) claimJobLane(ctx context.Context, lane string) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(71427102)`); err != nil {
		return Job{}, err
	}
	var n int
	countQuery := `SELECT COUNT(*) FROM qqc_jobs WHERE status='running'`
	filter := ""
	limit := 2
	if lane == "image" {
		countQuery += " AND kind='image'"
		filter = " AND q.kind='image'"
		limit = 1
	}
	if lane == "business" {
		countQuery += " AND kind<>'image'"
		filter = " AND q.kind<>'image'"
		limit = 1
	}
	if err = tx.QueryRowContext(ctx, countQuery).Scan(&n); err != nil {
		return Job{}, err
	}
	if n >= limit {
		return Job{}, sql.ErrNoRows
	}
	// Keep each member's turns ordered within a group without making other
	// members wait for a slow model call. Each production lane has a reserved
	// slot across service instances; notification pacing stays separate.
	j, err := scanJob(tx.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM qqc_jobs q WHERE status='queued'`+filter+`
 AND (q.started_at IS NULL OR q.started_at<=NOW())
 AND (q.kind<>'ambient_chat' OR NOT EXISTS(SELECT 1 FROM qqc_jobs a WHERE a.app_id=q.app_id AND a.group_id=q.group_id AND a.kind='ambient_chat' AND a.status='running'))
 AND (event_type NOT IN ('PRICE_CHANGE_NOTIFICATION','HEALTH_CHANGE_NOTIFICATION','RANKING_REWARD_NOTIFICATION') OR (
   NOT EXISTS(SELECT 1 FROM qqc_jobs p WHERE p.app_id=q.app_id AND p.event_type IN ('PRICE_CHANGE_NOTIFICATION','HEALTH_CHANGE_NOTIFICATION','RANKING_REWARD_NOTIFICATION') AND p.status='running')
   AND NOT EXISTS(SELECT 1 FROM qqc_jobs p WHERE p.app_id=q.app_id AND p.event_type IN ('PRICE_CHANGE_NOTIFICATION','HEALTH_CHANGE_NOTIFICATION','RANKING_REWARD_NOTIFICATION') AND p.started_at>NOW()-INTERVAL '3100 milliseconds')
 ))
 AND NOT EXISTS(SELECT 1 FROM qqc_jobs r WHERE r.status='running' AND r.app_id=q.app_id AND r.group_id=q.group_id AND r.member_id=q.member_id) ORDER BY (kind='ambient_chat'),created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`))
	if err != nil {
		return j, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE qqc_jobs SET status='running',started_at=NOW() WHERE id=$1`, j.ID); err != nil {
		return j, err
	}
	j.Status = "running"
	return j, tx.Commit()
}

var (
	errFeatureUnavailable = errors.New("功能未启用。")
	errUsageCooldown      = errors.New("请求频繁，请稍后再试。")
	errUsageLimit         = errors.New("今日使用次数已达上限。")
)

// Reserve a member quota once per user turn, before any upstream attempt.
// Explicit chat may retry transient failures inside siteChatTurn; those retries
// do not reserve an additional member quota.
func (s *Service) reserveUsage(ctx context.Context, c Config, j Job, kind string) error {
	minimum := minimumModelBudget
	if kind == "image" {
		minimum = minimumImageBudget
	}
	if err := checkModelBudget(ctx, minimum); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := s.lockConfig(ctx, tx)
	if err != nil {
		return err
	}
	allowed := current.allows(j.GroupID)
	if j.EventType == runtimePrivateImageCreate {
		allowed = kind == "image" && runtimePrivateImageAllowed(current, j)
	}
	if !current.Enabled || current.AppID != c.AppID || !allowed {
		return errFeatureUnavailable
	}
	c = current
	if j.TriggerReason == "name" && !c.autonomousGroup(j.GroupID) {
		return errFeatureUnavailable
	}
	per, total := c.DailyChatLimit, c.TotalDailyChatLimit
	if kind == "image" {
		if !c.ImageEnabled {
			return errFeatureUnavailable
		}
		per, total = c.DailyImageLimit, c.TotalDailyImageLimit
	} else if kind != "chat" {
		return errFeatureUnavailable
	}
	if per == 0 || total == 0 || (j.EventType != runtimePrivateImageCreate && c.groupLimit(j.GroupID, kind) == 0) {
		return errFeatureUnavailable
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,271))`, c.AppID); err != nil {
		return err
	}
	var recent int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qqc_jobs WHERE app_id=$1 AND member_id=$2 AND id<>$3 AND kind IN ('chat','image') AND started_at>NOW()-($4*INTERVAL '1 second')`, c.AppID, j.MemberID, j.ID, c.CooldownSeconds).Scan(&recent); err != nil {
		return err
	}
	if recent > 0 {
		return errUsageCooldown
	}
	usageDay := day(time.Now())
	scopes := []string{"all", "member:" + j.MemberID}
	if j.EventType != runtimePrivateImageCreate {
		scopes = append(scopes, "group:"+j.GroupID)
	}
	for i, scope := range scopes {
		limit := total
		if i == 1 {
			limit = per
		}
		if i == 2 {
			limit = c.groupLimit(j.GroupID, kind)
		}
		var count int
		err = tx.QueryRowContext(ctx, `INSERT INTO qqc_daily_usage(app_id,scope,day,kind,count) VALUES($1,$2,$3,$4,1)
  ON CONFLICT(app_id,scope,day,kind) DO UPDATE SET count=qqc_daily_usage.count+1 WHERE qqc_daily_usage.count<$5 RETURNING count`, c.AppID, scope, usageDay, kind, limit).Scan(&count)
		if errors.Is(err, sql.ErrNoRows) {
			return errUsageLimit
		}
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE qqc_jobs SET kind=$2 WHERE id=$1`, j.ID, kind); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) reward(ctx context.Context, c Config, j Job, kind string) (string, error) {
	return s.rewardForRecipient(ctx, c, j, kind, 0)
}

func (s *Service) rewardForRecipient(ctx context.Context, c Config, j Job, kind string, recipient int64) (string, error) {
	if kind != "checkin" && kind != "invite" {
		return "", errors.New("奖励类型不正确")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := s.lockConfig(ctx, tx)
	if err != nil {
		return "", err
	}
	if !current.Enabled || current.AppID != c.AppID || (!current.allows(j.GroupID) || current.groupPolicy(j.GroupID).DisableActivities) {
		return "当前群未启用机器人。", nil
	}
	c = current
	amount := c.CheckinReward
	var requirement RechargeRequirement
	var checkin CheckinConfig
	counted := true
	var streakDays int
	var streakReward GrowthReward
	if kind == "invite" {
		if c.InviteReward <= 0 || c.InviteDailyLimit <= 0 {
			return "邀请奖励未开启。", nil
		}
		amount = c.InviteReward
		requirement = c.inviteRechargeRequirement()
	}
	// Serialize reward eligibility and balance writes, including across replicas.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, c.AppID); err != nil {
		return "", err
	}
	// Use one settlement instant for both the daily key and ledger timestamp;
	// NOW() would retain the transaction's pre-lock date across midnight.
	rewardAt := time.Now()
	rewardDay := day(rewardAt)
	if kind == "checkin" {
		if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, checkinConfigLock); err != nil {
			return "", err
		}
		cfg, loadErr := loadCheckinConfig(ctx, tx, c.CheckinReward)
		if loadErr != nil {
			return "", loadErr
		}
		if !cfg.Enabled {
			return "签到活动未开启。", nil
		}
		checkin = cfg
		streakReward = cfg.streakReward()
		streakDays = cfg.streakDays()
	}
	var userID int64
	err = tx.QueryRowContext(ctx, `SELECT b.user_id FROM qqc_bindings b JOIN users u ON u.id=b.user_id WHERE b.app_id=$1 AND b.member_id=$2 AND u.status='active' AND u.deleted_at IS NULL`, c.AppID, j.MemberID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return bindFirst, nil
	}
	if err != nil {
		return "", err
	}
	// Admin-assisted rebinding must not reset a QQ identity's reward eligibility.
	if err = ensureResumedBinding(ctx, tx, c, j); err != nil {
		return "", err
	}
	var rewarded bool
	if kind == "checkin" {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM qqc_rewards WHERE app_id=$1 AND member_id=$2 AND kind='checkin' AND (created_at AT TIME ZONE 'Asia/Shanghai')::date=$3::date)`, c.AppID, j.MemberID, rewardDay).Scan(&rewarded)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM qqc_rewards WHERE app_id=$1 AND source_member_id=$2 AND kind='invite')`, c.AppID, j.MemberID).Scan(&rewarded)
	}
	if err != nil {
		return "", err
	}
	if rewarded {
		if kind == "checkin" {
			return "今日已签到。", nil
		}
		return "该邀请奖励已发放。", nil
	}
	if kind == "checkin" {
		eligible, detail, e := checkin.checkEligibility(ctx, tx, userID, rewardAt, true)
		if e != nil {
			return "", e
		}
		if !eligible {
			return detail, nil
		}
		tier, e := checkin.matchRewardTier(ctx, tx, userID, rewardAt, true, nil)
		if e != nil {
			return "", e
		}
		amount, err = randomCheckinAmount(checkin.rewardForTier(tier))
		if err != nil {
			return "", err
		}
		counted, _, err = checkin.checkCountingEligibility(ctx, tx, userID, rewardAt, true)
		if err != nil {
			return "", err
		}
	}
	key := fmt.Sprintf("checkin:%d:%s", userID, rewardDay)
	sourceUser := int64(0)
	sourceMember := ""
	recipientMember := j.MemberID
	if kind == "invite" {
		sourceUser = userID
		sourceMember = j.MemberID
		err = tx.QueryRowContext(ctx, `SELECT m.inviter_id,b.user_id FROM qqc_members m JOIN qqc_bindings b ON b.app_id=m.app_id AND b.member_id=m.inviter_id JOIN users u ON u.id=b.user_id
   WHERE m.app_id=$1 AND m.group_id=$2 AND m.member_id=$3 AND m.joined_at IS NOT NULL AND m.left_at IS NULL AND m.invited_at<=m.joined_at AND m.invited_at>m.joined_at-INTERVAL '7 days' AND u.status='active' AND u.deleted_at IS NULL FOR SHARE OF m`, c.AppID, j.GroupID, j.MemberID).Scan(&recipientMember, &userID)
		if errors.Is(err, sql.ErrNoRows) {
			return "暂无符合条件的邀请记录。", nil
		}
		if err != nil {
			return "", err
		}
		if recipient > 0 && recipient != userID {
			return "", ErrBindingChanged
		}
		if userID == sourceUser {
			return "本人邀请不计奖励。", nil
		}
		if requirement.enabled() {
			eligibility, eligibilityErr := requirement.eligibility(ctx, tx, userID, true)
			if eligibilityErr != nil {
				return "", eligibilityErr
			}
			if !requirement.satisfied(eligibility) {
				return requirement.failure("邀请奖励", eligibility), nil
			}
		}
		key = fmt.Sprintf("invite:%d", sourceUser)
		var count int
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qqc_rewards WHERE kind='invite' AND user_id=$1 AND (created_at AT TIME ZONE 'Asia/Shanghai')::date=$2::date`, userID, rewardDay).Scan(&count); err != nil {
			return "", err
		}
		if count >= c.InviteDailyLimit {
			return "邀请人今日奖励次数已达上限。", nil
		}
	}
	if err = checkRewardBudget(ctx, tx, c, amount, rewardAt); err != nil {
		return "", err
	}
	var rewardID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO qqc_rewards(reward_key,app_id,group_id,member_id,user_id,kind,source_user_id,source_member_id,amount,created_at,counts_for_streak) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,0),$8,$9,$10,$11) ON CONFLICT(reward_key) DO NOTHING RETURNING id`, key, c.AppID, j.GroupID, recipientMember, userID, kind, sourceUser, sourceMember, amount, rewardAt, counted).Scan(&rewardID)
	if errors.Is(err, sql.ErrNoRows) {
		if kind == "checkin" {
			return "今日已签到。", nil
		}
		return "该邀请奖励已发放。", nil
	}
	if err != nil {
		return "", err
	}
	if kind == "checkin" {
		if err = issueRewardCoupon(ctx, tx, userID, kind, key, rewardAt); err != nil {
			return "", err
		}
	}
	// Ledger, user balance, and visible balance history commit together. No recharge rebate.
	result, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$1,updated_at=NOW() WHERE id=$2 AND status='active' AND deleted_at IS NULL`, amount, userID)
	if err != nil {
		return "", err
	}
	n, _ := result.RowsAffected()
	if n == 0 && amount == 0 {
		var active int64
		if err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE`, userID).Scan(&active); err != nil {
			return "", err
		}
		n = 1
	}
	if n != 1 {
		return "", errors.New("账户不可用")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO redeem_codes(code,type,value,status,used_by,used_at,notes,created_at) VALUES($1,'admin_balance',$2,'used',$3,NOW(),$4,NOW())`, "QQ"+randomID(), amount, userID, fmt.Sprintf("QQ %s reward #%d", kind, rewardID))
	if err != nil {
		return "", err
	}
	var streak int
	var bonus bool
	if kind == "checkin" {
		if counted {
			streak, bonus, err = grantStreak(ctx, tx, c, j, userID, rewardAt, streakReward, streakDays)
			if err != nil {
				return "", err
			}
		}
		if _, _, _, err = settleGrowthForUser(ctx, tx, c, j, userID, checkin, rewardAt); err != nil {
			return "", err
		}
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	s.invalidate(ctx, userID)
	if kind == "invite" {
		return fmt.Sprintf("🎁 邀请奖励已发放：USD %.2f", amount), nil
	}
	text := fmt.Sprintf("✅ **签到成功**\n到账：USD %.2f\n连签 %d 天", amount, streak)
	if !counted {
		return fmt.Sprintf("✅ 签到成功，到账 USD %.2f。本次未满足天数计入条件，不计连签。", amount), nil
	}
	if bonus {
		text += "\n\n连签奖励：" + streakReward.description() + "\n" + streakReward.deliveryNote()
	}
	if streakReward.enabled() {
		text += fmt.Sprintf("\n距下次奖励 %d 天", streakDays-streak%streakDays)
	}
	return text, nil
}

func (s *Service) Runtime(ctx context.Context, c Config) (Runtime, error) {
	out := Runtime{Groups: []Group{}, Jobs: []Job{}, Rewards: []Reward{}, EncryptionReady: s.encryptionReady}
	out.ChatRuntime = s.ChatRuntimeStatus(c)
	var err error
	out.RecentMembers, err = s.recentMembers(ctx, c)
	if err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT group_id,last_event,last_seen_at FROM qqc_groups WHERE app_id=$1 ORDER BY last_seen_at DESC LIMIT 100`, c.AppID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var g Group
		if err = rows.Scan(&g.ID, &g.LastEvent, &g.LastSeenAt); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Groups = append(out.Groups, g)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT id,app_id,event_type,group_id,member_id,kind,status,error,input_tokens,output_tokens,created_at,finished_at,trigger_reason,decision_reason,image_decision,site_query,chat_execution FROM qqc_jobs WHERE app_id=$1 ORDER BY created_at DESC LIMIT 50`, c.AppID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var j Job
		var chatExecution []byte
		if err = rows.Scan(&j.ID, &j.AppID, &j.EventType, &j.GroupID, &j.MemberID, &j.Kind, &j.Status, &j.Error, &j.InputTokens, &j.OutputTokens, &j.CreatedAt, &j.FinishedAt, &j.TriggerReason, &j.DecisionReason, &j.ImageDecision, &j.SiteQuery, &chatExecution); err != nil {
			_ = rows.Close()
			return out, err
		}
		j.ChatExecution = json.RawMessage(chatExecution)
		out.Jobs = append(out.Jobs, j)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT id,user_id,kind,amount,created_at FROM qqc_rewards WHERE app_id=$1 ORDER BY created_at DESC LIMIT 50`, c.AppID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var r Reward
		if err = rows.Scan(&r.ID, &r.UserID, &r.Kind, &r.Amount, &r.CreatedAt); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Rewards = append(out.Rewards, r)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return out, err
	}
	out.AutonomousStats, err = s.autonomousStats(ctx, c)
	if err != nil {
		return out, err
	}
	out.ModerationRecords, err = s.moderationRecords(ctx, c)
	if err != nil {
		return out, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM qqc_bindings WHERE app_id=$1`, c.AppID).Scan(&out.Bindings)
	return out, err
}

// DeleteDiscoveredGroup removes a group's automatically discovered runtime
// record for the current bot application. It does not change the allowlist.
func (s *Service) DeleteDiscoveredGroup(ctx context.Context, appID, groupID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM qqc_groups WHERE app_id=$1 AND group_id=$2`, appID, groupID)
	return err
}
