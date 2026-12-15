package qqcommunity

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Identities are supplied by the authenticated bridge, never by model arguments.
type runtimeToolRequest struct {
	Version      string                `json:"version,omitempty"`
	OperationID  string                `json:"operation_id,omitempty"`
	Updates      []ReplySettingsUpdate `json:"updates,omitempty"`
	Tool         string                `json:"tool"`
	GroupID      string                `json:"group_id"`
	MemberID     string                `json:"member_id"`
	MessageID    string                `json:"message_id"`
	Prompt       string                `json:"prompt,omitempty"`
	OutputFormat string                `json:"output_format,omitempty"`
	Keyword      string                `json:"keyword,omitempty"`
	Query        string                `json:"query,omitempty"`
	URL          string                `json:"url,omitempty"`
	SourceImage  *runtimeSourceImage   `json:"source_image,omitempty"`

	JobID           string `json:"job_id,omitempty"`
	SourceMessageID string `json:"source_message_id,omitempty"`

	AnalysisSession string           `json:"analysis_session,omitempty"`
	Analysis        *analysisRequest `json:"analysis,omitempty"`
}

type runtimeSourceImage struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

var runtimeNumericID = regexp.MustCompile(`^[1-9][0-9]{0,23}$`)
var runtimeMessageID = regexp.MustCompile(`^-?[0-9]{1,24}$`)

const runtimePrivateImageCreate = "RUNTIME_PRIVATE_IMAGE_CREATE"

func runtimeToolScope(c Config, in runtimeToolRequest) bool {
	if !c.Enabled || !c.RuntimeChat.Enabled || c.ChatDisabled || !runtimeNumericID.MatchString(in.MemberID) || !runtimeMessageID.MatchString(in.MessageID) {
		return false
	}
	if in.GroupID != "" {
		return c.allows(in.GroupID) && !c.groupPolicy(in.GroupID).DisableChat
	}
	return c.allowsPrivateChat(in.MemberID)
}

func runtimeImageEvent(in runtimeToolRequest) (Event, error) {
	if in.OutputFormat != "auto" && !validImageOutputFormat(in.OutputFormat) {
		return Event{}, errors.New("不支持的图片输出格式")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" || len([]rune(prompt)) > 6000 {
		return Event{}, errors.New("请描述要画的图片，最多6000字")
	}
	e := Event{ID: in.MessageID, GroupID: in.GroupID, MemberID: in.MemberID, Content: "/生图 " + prompt}
	e.RuntimeImageFormat = in.OutputFormat
	if in.Tool == "edit_image" {
		if in.SourceImage == nil || len(in.SourceImage.Data) > 8<<20 {
			return Event{}, errors.New("改图必须提供有效原图，单张最多6MB")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(in.SourceImage.Data)
		if err != nil || len(data) > 6<<20 || base64.StdEncoding.EncodeToString(data) != in.SourceImage.Data {
			return Event{}, errors.New("原图编码或大小无效")
		}
		dataURL, err := inputImageDataURL(data)
		if err != nil || !strings.HasPrefix(dataURL, "data:"+in.SourceImage.MimeType+";base64,") {
			return Event{}, errors.New("原图格式或内容无效")
		}
		e.RuntimeEditImage = dataURL
	} else if in.SourceImage != nil {
		return Event{}, errors.New("带原图的请求必须使用改图工具")
	}
	e.Author.MemberID = in.MemberID
	e.Timestamp, _ = json.Marshal(time.Now().UTC().Format(time.RFC3339))
	return e, nil
}

func (s *Service) runtimeImage(ctx context.Context, c Config, e Event, prompt string) ([]byte, error) {
	c = imageOutputConfig(c, e.RuntimeImageFormat)
	if e.RuntimeEditImage != "" {
		return s.editImage(ctx, c, prompt, e.RuntimeEditImage)
	}
	return s.generateImage(ctx, c, prompt)
}

func runtimePrivateImageAllowed(c Config, j Job) bool {
	return j.EventType == runtimePrivateImageCreate && j.GroupID == "" && c.AppID == j.AppID && c.ImageEnabled && c.allowsPrivateChat(j.MemberID)
}

// 私聊生图复用持久任务队列和去重，不写入群发现、群历史或群图片缓存。
func (s *Service) enqueueRuntimePrivateImage(ctx context.Context, c Config, e Event, raw json.RawMessage) error {
	cmd, _ := command(e.Content)
	if e.GroupID != "" || !c.ImageEnabled || !c.allowsPrivateChat(e.MemberID) || e.Author.MemberID != e.MemberID || cmd != "生图" {
		return ErrDisabled
	}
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
		return errors.New("机器人队列已满")
	}
	key := runtimePrivateImageCreate + ":" + e.MemberID + ":" + e.ID
	if _, err = tx.ExecContext(ctx, `INSERT INTO qqc_jobs(id,app_id,event_key,event_type,group_id,member_id,message_id,payload,kind) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(app_id,event_key) DO NOTHING`, randomID(), c.AppID, key, runtimePrivateImageCreate, "", e.MemberID, e.ID, string(raw), "image"); err != nil {
		return err
	}
	return tx.Commit()
}

type runtimeImageResult struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// 额度不足等提示也可能以 completed 结束。仅当生图成功且 QQ 投递完成时才确认已发送。
func (s *Service) runtimeImageStatus(ctx context.Context, c Config, in runtimeToolRequest) (runtimeImageResult, error) {
	var status, execution string
	err := s.db.QueryRowContext(ctx, `SELECT status,COALESCE(image_decision->>'execution','') FROM qqc_jobs
 WHERE app_id=$1 AND group_id=$2 AND member_id=$3 AND kind='image' AND (group_id<>'' OR event_type=$4)
 AND ($5='' OR id=$5) AND ($6='' OR message_id=$6) ORDER BY created_at DESC,id DESC LIMIT 1`,
		c.AppID, in.GroupID, in.MemberID, runtimePrivateImageCreate, in.JobID, in.SourceMessageID).Scan(&status, &execution)
	if errors.Is(err, sql.ErrNoRows) {
		return runtimeImageResult{"not_found", "在当前会话里没查到对应的生图记录，无法确认生成和发送情况。"}, nil
	}
	if err != nil {
		return runtimeImageResult{}, err
	}
	switch {
	case execution == "succeeded" && status == "completed":
		return runtimeImageResult{"sent", "图片已经生成，QQ 已确认发送成功。"}, nil
	case execution == "succeeded":
		return runtimeImageResult{"generated", "图片已经生成，暂时还没有确认 QQ 发送成功的记录。"}, nil
	case execution == "failed":
		return runtimeImageResult{"failed", "这次图片生成失败了。"}, nil
	case status == "queued":
		return runtimeImageResult{"queued", "生图任务还在排队。"}, nil
	case status == "running":
		return runtimeImageResult{"running", "生图任务正在处理，还没有生成结果。"}, nil
	case status == "completed":
		return runtimeImageResult{"no_image", "任务已结束，记录里没有生成成功的图片。"}, nil
	case status == "failed":
		return runtimeImageResult{"failed", "生图任务执行失败，没有确认出图。"}, nil
	case status == "expired":
		return runtimeImageResult{"expired", "生图任务已超时，无法确认是否生成成功。"}, nil
	case status == "interrupted":
		return runtimeImageResult{"interrupted", "生图任务中断了，无法确认是否生成成功。"}, nil
	default:
		return runtimeImageResult{"unconfirmed", "这次任务没有可确认的出图或发送记录。"}, nil
	}
}

func (s *Service) ServeRuntimeTools(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, text string) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": text})
	}
	c, err := s.Config(req.Context())
	if err != nil {
		fail(503, "运行配置暂不可用")
		return
	}
	if !runtimeAuthorized(c, req, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")) {
		fail(401, "unauthorized")
		return
	}
	if req.Method != http.MethodPost {
		fail(405, "method_not_allowed")
		return
	}
	var in runtimeToolRequest
	d := json.NewDecoder(http.MaxBytesReader(w, req.Body, (8<<20)+(32<<10)))
	d.DisallowUnknownFields()
	var extra any
	if d.Decode(&in) != nil || d.Decode(&extra) != io.EOF || !runtimeToolScope(c, in) {
		fail(400, "工具参数或会话范围无效")
		return
	}
	timeout := 25 * time.Second
	if in.Tool == "search_meme" {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(req.Context(), timeout)
	defer cancel()
	var out any
	switch in.Tool {
	case "community_sources", "community_analyze":
		if in.GroupID != "" || !c.allowsAnalysis(in.MemberID) {
			fail(403, "仅数据分析负责人可在本人私聊中查询")
			return
		}
		if in.Version != c.analysisVersion() {
			fail(403, "分析授权已变化，请同步配置后重新查询")
			return
		}
		if in.AnalysisSession == "" || (in.Tool == "community_analyze") != (in.Analysis != nil) {
			fail(400, "分析请求缺少会话或查询计划有误")
			return
		}
		out, err = s.communityAnalysis(ctx, c, in, s.analysisOneBotCall)
		if err != nil {
			var invalid invalidAnalysisPlan
			if errors.As(err, &invalid) {
				fail(400, err.Error())
				return
			}
			fail(503, err.Error())
			return
		}
		// 成员查询期间可能发生撤权；在汇总交给模型之前重新读取正式配置。
		current, loadErr := s.Config(ctx)
		if loadErr != nil {
			fail(503, "无法确认分析授权，未返回结果")
			return
		}
		if !runtimeAuthorized(current, req, c.AppSecret) || !current.allowsAnalysis(in.MemberID) || in.Version != current.analysisVersion() {
			fail(403, "数据分析授权已变化，未返回结果")
			return
		}
	case "list_reply_groups", "get_reply_settings", "update_reply_settings":
		if in.GroupID != "" || !c.allowsPrivateChat(in.MemberID) {
			fail(403, "只有私聊名单内用户在私聊中可以管理回复设置")
			return
		}
		if in.Tool == "list_reply_groups" {
			out = struct {
				Groups []replyGroup `json:"groups"`
			}{replyGroups(c)}
			break
		}
		if in.Tool == "get_reply_settings" {
			out = struct {
				Version    string            `json:"version"`
				Settings   replySettingsView `json:"settings"`
				BasePrompt string            `json:"base_prompt"`
			}{sectionVersion(c, "reply-settings"), replySettingsForUser(c.ReplySettings, in.MemberID), c.SystemPrompt}
			break
		}
		result, updateErr := s.updateReplySettings(ctx, c.AppID, in)
		if updateErr != nil {
			if errors.Is(updateErr, ErrConfigConflict) {
				fail(409, "回复设置已被更新，请重新查询后核对本次修改")
				return
			}
			fail(400, updateErr.Error())
			return
		}
		out = result
	case "query_my_account":
		if in.GroupID != "" {
			fail(403, "本人账户工具只在私聊中开放")
			return
		}
		kind := privateAccountKinds[in.Query]
		if kind == "" {
			fail(400, "仅支持查询本人余额、今日用量和抽奖次数")
			return
		}
		e := Event{ID: in.MessageID, MemberID: in.MemberID, Content: "/" + in.Query}
		e.Author.MemberID = in.MemberID
		if err = s.enqueueRuntimePrivateQuery(ctx, c, e, kind); err != nil {
			fail(503, "账户查询提交失败，未取得账户数据")
			return
		}
		out = map[string]string{"status": "queued", "message": "已提交" + in.Query + "查询，站点会单独私聊回复。"}
	case "get_image_status":
		if in.SourceMessageID != "" && !runtimeMessageID.MatchString(in.SourceMessageID) {
			fail(400, "原消息编号无效")
			return
		}
		out, err = s.runtimeImageStatus(ctx, c, in)
		if err != nil {
			fail(503, "暂时无法读取原图的任务记录，本次没有重新生成图片")
			return
		}
	case "generate_image", "edit_image":
		if !c.ImageEnabled || (in.GroupID != "" && c.groupPolicy(in.GroupID).DisableImages) {
			fail(400, "当前会话未启用生图")
			return
		}
		e, eventErr := runtimeImageEvent(in)
		if eventErr != nil {
			fail(400, eventErr.Error())
			return
		}
		raw, _ := json.Marshal(e)
		eventType, eventKey := groupAtMessageCreate, groupAtMessageCreate+":"+in.MessageID
		if in.GroupID == "" {
			eventType = runtimePrivateImageCreate
			eventKey = runtimePrivateImageCreate + ":" + in.MemberID + ":" + in.MessageID
		}
		// Use the original QQ message id. The normal durable queue deduplicates
		// this request and owns image quotas, generation and the QQ receipt.
		if err = s.Enqueue(ctx, c, Payload{ID: eventKey, Type: eventType, Data: raw}); err != nil {
			fail(503, "生图任务提交失败，请稍后再试")
			return
		}
		var jobID, jobStatus string
		if err = s.db.QueryRowContext(ctx, `SELECT id,status FROM qqc_jobs WHERE app_id=$1 AND event_key=$2`, c.AppID, eventKey).Scan(&jobID, &jobStatus); err != nil || (jobStatus != "queued" && jobStatus != "running" && jobStatus != "completed") {
			fail(400, "生图请求未受理或此前已失败，请检查会话权限后重新发送")
			return
		}
		out = map[string]string{"status": "queued", "job_id": jobID, "job_status": jobStatus, "message": "生图请求已交给站点，稍后由站点发送图片或失败说明。当前仅已提交，不能声称画好或发送成功。"}
	case "search_meme":
		if !c.RuntimeChat.MemesEnabled || c.groupPolicy(in.GroupID).DisableImages {
			fail(400, "表情包功能已关闭")
			return
		}
		raw, _ := json.Marshal(memeRequest{Keyword: in.Keyword})
		m, parseErr := parseMemeRequest(string(raw))
		if parseErr != nil {
			fail(400, parseErr.Error())
			return
		}
		memeConfig := c
		memeConfig.MemeEnabled = true // Runtime toggle owns this call; no retired setting is restored.
		text, data, mime := s.resolveMemeReply(ctx, memeConfig, *m)
		if len(data) == 0 {
			fail(503, text)
			return
		}
		out = map[string]string{"mimeType": mime, "data": base64.StdEncoding.EncodeToString(data), "description": text}
	case "web_search":
		if !c.RuntimeChat.WebEnabled {
			fail(400, "联网查询已关闭")
			return
		}
		out, err = runtimeWebSearch(ctx, in.Query)
	case "web_fetch":
		if !c.RuntimeChat.WebEnabled {
			fail(400, "联网查询已关闭")
			return
		}
		out, err = runtimeWebFetch(ctx, in.URL)
	default:
		fail(400, "unknown_tool")
		return
	}
	if err != nil {
		fail(503, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}
