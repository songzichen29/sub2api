package service

// 适配 DeanZFC/sub2api-custom 15bde9a07 的分组探测和账号模型隔离。检测走本站账号测试通道，不借用用户 Key。
import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type GroupPoolMember struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ModelCheck struct {
	Bank        string    `json:"bank"`
	Streak      int       `json:"streak"`
	ID          int64     `json:"id"`
	AccountID   int64     `json:"account_id"`
	Model       string    `json:"model"`
	AutoIsolate bool      `json:"auto_isolate"`
	Interval    int       `json:"interval_minutes"`
	Cooldown    int       `json:"cooldown_minutes"`
	Recovery    int       `json:"recovery_passes"`
	Blocked     bool      `json:"blocked"`
	Passes      int       `json:"passes"`
	NextRun     time.Time `json:"next_run"`
}

type GroupProbe struct {
	Model       string    `json:"model"`
	Window      int       `json:"idle_window_minutes"`
	MinRequests int       `json:"min_requests"`
	Duration    int       `json:"duration_minutes"`
	Interval    int       `json:"interval_seconds"`
	NextRun     time.Time `json:"next_run"`
}

type GroupCheckJob struct {
	GroupID  int64
	Kind     string
	Revision int64
	Check    ModelCheck
	Probe    GroupProbe
}

type GroupCheckResult struct {
	Answers   string    `json:"answers"`
	Tokens    int64     `json:"tokens"`
	Kind      string    `json:"kind"`
	AccountID int64     `json:"account_id"`
	Model     string    `json:"model"`
	Verdict   string    `json:"verdict"`
	Detail    string    `json:"detail"`
	Latency   int64     `json:"latency_ms"`
	CreatedAt time.Time `json:"created_at"`
}

type GroupOperations struct {
	Usage   []QualityBudgetUsage    `json:"usage"`
	Budget  QualityOperationsConfig `json:"budget"`
	Members []GroupPoolMember       `json:"members"`
	Routing StrictFailoverConfig    `json:"routing"`
	Checks  []ModelCheck            `json:"checks"`
	Probe   *GroupProbe             `json:"probe"`
	History []GroupCheckResult      `json:"history"`
}

type GroupCheckRepository interface {
	QualityBudgetRepository
	Operations(context.Context, int64) (GroupOperations, error)
	SetTiers(context.Context, int64, StrictFailoverConfig) error
	AddChecks(context.Context, int64, []int64, ModelCheck) error
	SetProbe(context.Context, int64, *GroupProbe) error
	ChangeCheck(context.Context, int64, int64, string) error
	Claim(context.Context, time.Time) (*GroupCheckJob, error)
	Finish(context.Context, GroupCheckJob, GroupCheckResult) error
}

type GroupCheckService struct {
	repo        GroupCheckRepository
	accounts    AccountRepository
	groups      GroupRepository
	tests       *AccountTestService
	gateway     *GatewayService
	openai      *OpenAIGatewayService
	concurrency *ConcurrencyService
}

func NewGroupCheckService(repo GroupCheckRepository, accounts AccountRepository, groups GroupRepository, tests *AccountTestService, gateway *GatewayService, openai *OpenAIGatewayService, concurrency *ConcurrencyService) *GroupCheckService {
	return &GroupCheckService{repo, accounts, groups, tests, gateway, openai, concurrency}
}

func (s *GroupCheckService) Operations(ctx context.Context, groupID int64) (GroupOperations, error) {
	return s.repo.Operations(ctx, groupID)
}

func (s *GroupCheckService) SetTiers(ctx context.Context, groupID int64, cfg StrictFailoverConfig) error {
	if err := validateStrictFailoverShape(cfg); err != nil {
		return err
	}
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = [][]int64{}
	}
	return s.repo.SetTiers(ctx, groupID, cfg)
}

func (s *GroupCheckService) ChangeCheck(ctx context.Context, groupID, id int64, action string) error {
	return s.repo.ChangeCheck(ctx, groupID, id, action)
}

func invalidCheck(message string) error {
	return infraerrors.BadRequest("INVALID_GROUP_CHECK", message)
}

func (s *GroupCheckService) checkModel(ctx context.Context, groupID int64, model string) (*Group, error) {
	if !isCheckTextModel(model) {
		return nil, invalidCheck("请输入可用的文本模型名称")
	}
	group, err := s.groups.GetByID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if !group.IsActive() || group.Platform == PlatformComposite || !group.ModelAllowlist.Allows(model) {
		return nil, invalidCheck("分组未启用或不允许此文本模型")
	}
	return group, nil
}

func isCheckTextModel(model string) bool {
	if model == "" || utf8.RuneCountInString(model) > 100 || strings.ContainsAny(model, " \t\r\n*") {
		return false
	}
	for _, part := range []string{"image", "video", "embedding", "audio", "tts", "whisper", "sora", "moderation"} {
		if strings.Contains(strings.ToLower(model), part) {
			return false
		}
	}
	return true
}

func (s *GroupCheckService) AddChecks(ctx context.Context, groupID int64, ids []int64, c ModelCheck) error {
	c.Model = strings.TrimSpace(c.Model)
	if _, err := s.checkModel(ctx, groupID, c.Model); err != nil {
		return err
	}
	if c.Interval < 1 || c.Interval > 1440 || c.Cooldown < 1 || c.Cooldown > 1440 || c.Recovery < 1 || c.Recovery > 10 {
		return invalidCheck("巡检和静置时间须为 1–1440 分钟，恢复轮数须为 1–10")
	}
	if c.Bank != "" {
		if _, err := ParseQualityCapabilityConfig(c.Bank); err != nil {
			return invalidCheck(err.Error())
		}
	}
	accounts, err := s.accounts.GetByIDs(ctx, ids)
	if err != nil {
		return err
	}
	if len(accounts) != len(ids) {
		return invalidCheck("检测账号不存在")
	}
	for _, a := range accounts {
		if !a.IsModelSupported(c.Model) || !isCheckTextModel(a.GetMappedModel(c.Model)) {
			return invalidCheck("账号不支持此文本模型：" + a.Name)
		}
	}
	return s.repo.AddChecks(ctx, groupID, ids, c)
}

func (s *GroupCheckService) SetProbe(ctx context.Context, id int64, p *GroupProbe) error {
	if p == nil {
		return s.repo.SetProbe(ctx, id, nil)
	}
	p.Model = strings.TrimSpace(p.Model)
	if _, err := s.checkModel(ctx, id, p.Model); err != nil {
		return err
	}
	if p.Window < 1 || p.Window > 1440 || p.MinRequests < 1 || p.Duration < 1 || p.Duration > 1440 || p.Interval < 15 || p.Interval > 86400 {
		return invalidCheck("请检查流量窗口、请求数、持续时间和探测间隔")
	}
	return s.repo.SetProbe(ctx, id, p)
}

// 只有明确的错误答案启动隔离。限流、空响应和协议错误不能当作错误答案或回池凭据。
func (c *ModelCheck) Record(verdict string, now time.Time) {
	c.NextRun = now.Add(time.Duration(c.Interval) * time.Minute)
	if verdict != "normal" {
		c.Passes = 0
	}
	if c.AutoIsolate && verdict == "degraded" {
		c.Blocked = true
		c.NextRun = now.Add(time.Duration(c.Cooldown) * time.Minute)
		return
	}
	if !c.Blocked {
		return
	}
	if verdict == "normal" {
		c.Passes++
	}
	if c.Passes >= c.Recovery {
		c.Blocked = false
		c.Passes = 0
		return
	}
	c.NextRun = now.Add(5 * time.Minute)
}

func (s *GroupCheckService) selectProbe(ctx context.Context, g *Group, model string) (*AccountSelectionResult, error) {
	if g.Platform == PlatformOpenAI {
		return s.openai.SelectAccountWithLoadAwareness(ctx, &g.ID, "", model, nil)
	}
	return s.gateway.SelectAccountWithLoadAwareness(ctx, &g.ID, "", model, nil, "", 0)
}

func (s *GroupCheckService) execute(ctx context.Context, job GroupCheckJob, out *GroupCheckResult) error {
	group, err := s.checkModel(ctx, job.GroupID, out.Model)
	if err != nil {
		return err
	}
	prompt := "Reply with OK."
	if job.Kind == "quality" {
		a, err := s.accounts.GetByID(ctx, job.Check.AccountID)
		if err != nil {
			return err
		}
		if !a.matchesSchedulingGroup(&group.ID) || !a.IsSchedulableForModelWithContext(ctx, out.Model) || !a.IsModelSupported(out.Model) || !isCheckTextModel(a.GetMappedModel(out.Model)) {
			return errors.New("账号不在分组内、暂不可用或不支持此模型")
		}
		slot, err := s.concurrency.AcquireAccountSlot(ctx, a.ID, a.Concurrency)
		if err != nil {
			return err
		}
		if !slot.Acquired {
			return errors.New("账号并发已满")
		}
		defer slot.ReleaseFunc()
		prompt = qualityCandyPrompt
	}
	if job.Kind == "probe" {
		pick, err := s.selectProbe(ctx, group, out.Model)
		if err != nil {
			return err
		}
		if !pick.Acquired {
			return errors.New("分组无空闲并发")
		}
		defer pick.ReleaseFunc()
		out.AccountID = pick.Account.ID
		if !isCheckTextModel(pick.Account.GetMappedModel(out.Model)) {
			return errors.New("目标模型不是文本模型")
		}
	}
	if job.Check.Bank != "" {
		bank, err := ParseQualityCapabilityConfig(job.Check.Bank)
		if err != nil {
			return err
		}
		return s.runCapability(ctx, bank, out)
	}
	result, err := s.runMeteredCheck(ctx, out, prompt)
	if err != nil {
		return err
	}
	if job.Kind == "probe" {
		out.Verdict = "success"
		out.Detail = "已收到文本响应"
		return nil
	}
	answer, err := parseQualityCandy(qualityStripFence(result.ResponseText))
	if err != nil {
		out.Verdict = "unknown"
		out.Detail = err.Error()
		return nil
	}
	out.Verdict, out.Detail = assessStructuredCandy(&ModelQualityResult{Candy: answer})
	return nil
}

func (s *GroupCheckService) runJob(ctx context.Context, job GroupCheckJob) {
	out := GroupCheckResult{Kind: job.Kind, AccountID: job.Check.AccountID, Model: job.Check.Model}
	if job.Kind == "probe" {
		out.Model = job.Probe.Model
	}
	run, cancel := context.WithTimeout(ctx, 75*time.Second)
	err := s.execute(run, job, &out)
	cancel()
	if errors.Is(err, ErrQualityBudget) {
		out.Verdict = "deferred"
		out.Detail = err.Error()
	} else if err != nil {
		out.Verdict = "error"
		out.Detail = "执行失败，未取得有效结果"
		slog.Warn("group_check_failed", "group_id", job.GroupID, "account_id", out.AccountID, "model", out.Model, "error", err)
	}
	out.CreatedAt = time.Now()
	streak := job.Check.Streak
	job.Check.Record(out.Verdict, out.CreatedAt)
	job.Check.Streak = 0
	if out.Verdict == "normal" && !job.Check.Blocked {
		job.Check.Streak = streak + 1
	}
	if err = s.repo.Finish(ctx, job, out); err != nil {
		slog.Error("group_check_save_failed", "error", err)
		return
	}
}

func (s *GroupCheckService) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	slots := make(chan struct{}, scheduledTestDefaultMaxWorkers)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		// 空闲时只由一个调度器查询；有空位再领取，避免任务排队消耗租期。
		for len(slots) < cap(slots) && ctx.Err() == nil {
			job, err := s.repo.Claim(ctx, time.Now())
			if err != nil {
				slog.Error("group_check_claim_failed", "error", err)
				break
			}
			if job == nil {
				break
			}
			if job.Kind == "idle" {
				continue
			}
			slots <- struct{}{}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { <-slots }()
				s.runJob(ctx, *job)
			}()
		}
	}
}
