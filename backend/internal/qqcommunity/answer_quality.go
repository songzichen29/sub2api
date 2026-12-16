package qqcommunity

// 对应 DeanZFC/sub2api-custom 15bde9a07 的回答反馈与复测，在本站由 DSH 回执确认群聊归属。
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type ReviewCase struct {
	ID         int64     `json:"id"`
	Group      string    `json:"group_id"`
	Question   string    `json:"question"`
	Expected   string    `json:"expected"`
	Keyword    string    `json:"keyword"`
	Status     string    `json:"status"`
	ModelRoute string    `json:"model_route"`
	Actual     string    `json:"actual"`
	Answer     string    `json:"answer"`
	Updated    time.Time `json:"updated_at"`
}

type AnswerFeedback struct {
	Group    string    `json:"group_id"`
	Question string    `json:"question"`
	Answer   string    `json:"answer"`
	Reason   string    `json:"reason"`
	Updated  time.Time `json:"updated_at"`
}

type AnswerQuality struct {
	Feedback []AnswerFeedback `json:"feedback"`
	Cases    []ReviewCase     `json:"cases"`
}

func (s *Service) AnswerQuality(ctx context.Context) (AnswerQuality, error) {
	out := AnswerQuality{Feedback: []AnswerFeedback{}, Cases: []ReviewCase{}}
	c, err := s.Config(ctx)
	if err != nil {
		return out, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT group_id,question,answer,reason,updated_at FROM qqc_answer_feedback WHERE app_id=$1 ORDER BY updated_at DESC LIMIT 100`, c.AppID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var x AnswerFeedback
		if err := rows.Scan(&x.Group, &x.Question, &x.Answer, &x.Reason, &x.Updated); err != nil {
			return out, err
		}
		if c.allows(x.Group) {
			out.Feedback = append(out.Feedback, x)
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT id,group_id,question,expected,keyword,status,actual,answer,model_route,updated_at FROM qqc_review_cases WHERE app_id=$1 ORDER BY id DESC`, c.AppID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var x ReviewCase
		if err := rows.Scan(&x.ID, &x.Group, &x.Question, &x.Expected, &x.Keyword, &x.Status, &x.Actual, &x.Answer, &x.ModelRoute, &x.Updated); err != nil {
			return out, err
		}
		if (x.Status == "queued" || x.Status == "running") && time.Since(x.Updated) > 5*time.Minute {
			x.Status = "expired"
		}
		out.Cases = append(out.Cases, x)
	}
	return out, rows.Err()
}

func reviewEnabled(c Config, group string) bool {
	return c.Enabled && c.RuntimeChat.Enabled && !c.ChatDisabled && c.allows(group) && !c.groupPolicy(group).DisableChat
}

func (s *Service) SaveReviewCase(ctx context.Context, item ReviewCase) error {
	c, err := s.Config(ctx)
	if err != nil {
		return err
	}
	item.Question = strings.TrimSpace(item.Question)
	item.Keyword = strings.TrimSpace(item.Keyword)
	if !reviewEnabled(c, item.Group) || item.Question == "" || utf8.RuneCountInString(item.Question) > 6000 || utf8.RuneCountInString(item.Keyword) > 255 {
		return errors.New("请选择已启用 DSH 聊天的群，检查问题和关键词长度")
	}
	if item.Expected != "chat" && item.Expected != "business" && item.Expected != "drop" {
		return errors.New("请选择预期处理方式")
	}
	if item.Expected != "chat" && item.Keyword != "" {
		return errors.New("仅聊天可检查回答关键词")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO qqc_review_cases(app_id,group_id,question,expected,keyword,answer,updated_at) VALUES($1,$2,$3,$4,$5,'',$6)`, c.AppID, item.Group, item.Question, item.Expected, item.Keyword, time.Now())
	return err
}

func (s *Service) ChangeReviewCase(ctx context.Context, id int64, remove bool) error {
	c, err := s.Config(ctx)
	if err != nil {
		return err
	}
	if remove {
		_, err = s.db.ExecContext(ctx, `DELETE FROM qqc_review_cases WHERE app_id=$1 AND id=$2`, c.AppID, id)
		return err
	}
	var group string
	err = s.db.QueryRowContext(ctx, `SELECT group_id FROM qqc_review_cases WHERE app_id=$1 AND id=$2`, c.AppID, id).Scan(&group)
	if err != nil {
		return err
	}
	if !reviewEnabled(c, group) {
		return errors.New("请先启用该群的 DSH 聊天")
	}
	now := time.Now()
	res, err := s.db.ExecContext(ctx, `UPDATE qqc_review_cases SET status='queued',run_id=$3,updated_at=$4,actual='',answer='',model_route='' WHERE app_id=$1 AND id=$2 AND (status NOT IN ('queued','running') OR updated_at<$5)`, c.AppID, id, randomID(), now, now.Add(-5*time.Minute))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("已有测试正在运行")
	}
	return err
}

type reviewTask struct {
	ID         int64  `json:"id"`
	Run        string `json:"run"`
	Group      string `json:"group_id"`
	Question   string `json:"question"`
	TestAnswer bool   `json:"test_answer"`
}

func (s *Service) claimReview(ctx context.Context, c Config) (*reviewTask, error) {
	var task reviewTask
	now := time.Now()
	err := s.db.QueryRowContext(ctx, `SELECT id,run_id,group_id,question,keyword<>'' FROM qqc_review_cases WHERE app_id=$1 AND status='queued' AND updated_at>=$2 ORDER BY updated_at LIMIT 1`, c.AppID, now.Add(-5*time.Minute)).Scan(&task.ID, &task.Run, &task.Group, &task.Question, &task.TestAnswer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !reviewEnabled(c, task.Group) {
		return nil, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE qqc_review_cases SET status='running',updated_at=$4 WHERE app_id=$1 AND id=$2 AND run_id=$3 AND status='queued'`, c.AppID, task.ID, task.Run, now)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return nil, err
	}
	return &task, nil
}

type qualityReport struct {
	Group      string `json:"group_id"`
	Turn       string `json:"turn"`
	Voter      string `json:"voter"`
	Reason     string `json:"reason"`
	Question   string `json:"question"`
	Answer     string `json:"answer"`
	ID         int64  `json:"id"`
	Run        string `json:"run"`
	ModelRoute string `json:"model_route"`
	Actual     string `json:"actual"`
}

var feedbackReasons = map[string]bool{"这个回答不错": true, "答非所问": true, "没解决": true, "回答错误": true, "太啰嗦了": true, "误插话": true}
var feedbackDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func (s *Service) recordQuality(w http.ResponseWriter, req *http.Request, c Config) {
	ctx := req.Context()
	var in qualityReport
	d := json.NewDecoder(http.MaxBytesReader(w, req.Body, 96<<10))
	d.DisallowUnknownFields()
	var extra json.RawMessage
	if d.Decode(&in) != nil || d.Decode(&extra) != io.EOF || !reviewEnabled(c, in.Group) || len(in.ModelRoute) > 255 || len(in.Answer) > 60000 || len(in.Question) > 24000 {
		http.Error(w, "invalid_answer_report", 400)
		return
	}
	if in.Run == "" {
		if !feedbackReasons[in.Reason] || !feedbackDigest.MatchString(in.Turn) || !feedbackDigest.MatchString(in.Voter) || in.Answer == "" {
			http.Error(w, "invalid_feedback", 400)
			return
		}
		_, err := s.db.ExecContext(ctx, `INSERT INTO qqc_answer_feedback(app_id,group_id,turn_id,voter_hash,reason,question,answer,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(app_id,group_id,turn_id,voter_hash) DO UPDATE SET reason=EXCLUDED.reason,updated_at=EXCLUDED.updated_at`, c.AppID, in.Group, in.Turn, in.Voter, in.Reason, in.Question, in.Answer, time.Now())
		if err != nil {
			http.Error(w, "feedback_write_failed", 500)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if in.Actual != "business" && in.Actual != "chat" && in.Actual != "drop" && in.Actual != "error" {
		http.Error(w, "invalid_result", 400)
		return
	}
	res, err := s.db.ExecContext(ctx, `UPDATE qqc_review_cases SET status=CASE WHEN $5='error' THEN 'error' WHEN expected=$5 AND (keyword='' OR LOCATE(keyword,$6)>0) THEN 'passed' ELSE 'failed' END,actual=$5,answer=$6,model_route=$9,updated_at=$7 WHERE app_id=$1 AND id=$2 AND run_id=$3 AND group_id=$4 AND status='running' AND updated_at>=$8`, c.AppID, in.ID, in.Run, in.Group, in.Actual, in.Answer, time.Now(), time.Now().Add(-5*time.Minute), in.ModelRoute)
	if err != nil {
		http.Error(w, "result_write_failed", 500)
		return
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		http.Error(w, "stale_review", 409)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
