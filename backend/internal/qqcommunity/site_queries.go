package qqcommunity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

// siteQuery contains only public query arguments. Account identity always comes
// from the QQ job and is never accepted from model-generated arguments.
type siteQuery struct {
	Kind     string `json:"kind"`
	Model    string `json:"model"`
	Activity string `json:"activity"`
	Page     int    `json:"page"`
}

func validateSiteQuery(q siteQuery) error { return q.validate() }

func (q siteQuery) validate() error {
	if q.Page < 0 || q.Page > 10000 {
		return errors.New("查询页码须为 1 到 10000 的整数")
	}
	switch q.Kind {
	case "channel_status":
		if q.Model != "" || q.Activity != "" {
			return errors.New("渠道状态查询不接受模型或活动参数")
		}
	case "account_balance", "today_usage", "lottery_chances":
		if q.Model != "" || q.Activity != "" || q.Page > 1 {
			return errors.New("本人账户查询不接受模型或活动参数，页码须为1")
		}
	case "activity_rules":
		if q.Model != "" {
			return errors.New("活动规则查询不能指定模型")
		}
		switch q.Activity {
		case "", "all", "checkin", "lottery", "growth":
		default:
			return errors.New("活动类型仅支持签到、抽奖、成长任务或全部规则")
		}
	default:
		return errors.New("仅支持渠道状态、活动规则、本人余额、今日用量和抽奖次数查询")
	}
	return nil
}

// SiteQueryDecision contains safe metadata, separate from delivery status.
type SiteQueryDecision struct {
	Kind       string `json:"kind"`
	Model      string `json:"model"`
	Activity   string `json:"activity"`
	Page       int    `json:"page"`
	Status     string `json:"status"`
	ErrorCode  string `json:"error_code,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}
type SiteQueryResult struct {
	Page     *ReplyPage        `json:"-"`
	Text     string            `json:"text"`
	Decision SiteQueryDecision `json:"decision"`
}

func siteQueryOutcome(text, status, code string) SiteQueryResult {
	return SiteQueryResult{Text: text, Decision: SiteQueryDecision{Status: status, ErrorCode: code}}
}
func (s *Service) querySiteInfo(ctx context.Context, c Config, j Job, q siteQuery) (string, error) {
	result, err := s.querySiteInfoDetailed(ctx, c, j, q)
	return result.Text, err
}
func (s *Service) querySiteInfoDetailed(ctx context.Context, c Config, j Job, q siteQuery) (SiteQueryResult, error) {
	if err := q.validate(); err != nil {
		return SiteQueryResult{}, err
	}
	if q.Page == 0 {
		q.Page = 1
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	now := time.Now()
	var result SiteQueryResult
	switch q.Kind {
	case "channel_status":
		if s.monitorPages != nil {
			page, e := s.prepareMonitorPage(queryCtx, c, j)
			if e == nil {
				result = siteQueryOutcome("渠道状态 · 查看完整监控页面", "succeeded", "")
				result.Page = page
			} else if errors.Is(e, ErrChannelStatusDisabled) {
				result = siteQueryOutcome("渠道监控未开启，请管理员在系统设置中开启渠道监控。", "unavailable", "monitor_disabled")
			} else {
				result = siteQueryOutcome("渠道状态查询失败，请稍后重试。", "failed", "provider_failed")
			}
		} else {
			result = s.querySiteChannelStatus(queryCtx, q)
		}
	case "activity_rules":
		result = s.querySiteActivityRules(queryCtx, c, j, q)
	case "account_balance", "today_usage", "lottery_chances":
		result = s.querySiteAccount(queryCtx, c, j, q, now)
	}
	result.Decision.Kind, result.Decision.Model, result.Decision.Activity, result.Decision.Page = q.Kind, q.Model, q.Activity, q.Page
	result.Decision.DurationMS = time.Since(now).Milliseconds()
	result.Text += "\n\n查询时间：" + time.Now().In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02 15:04:05（北京时间）")
	return result, nil
}

func (s *Service) querySiteChannelStatus(ctx context.Context, q siteQuery) SiteQueryResult {
	if s.channelStatus == nil {
		return siteQueryOutcome("渠道状态暂时不可用，请稍后重试。", "unavailable", "provider_unavailable")
	}
	report, err := s.channelStatus.ChannelStatus(ctx)
	if err != nil || report == nil {
		switch {
		case errors.Is(err, ErrChannelStatusDisabled):
			return siteQueryOutcome("渠道监控未开启。", "unavailable", "monitor_disabled")
		case errors.Is(err, ErrChannelStatusUnsupported):
			return siteQueryOutcome("被动监控未开启。", "unavailable", "monitor_unsupported")
		default:
			return siteQueryOutcome("渠道状态查询失败，请稍后重试。", "failed", "provider_failed")
		}
	}
	return siteQueryPageResult(formatChannelStatus(report), q.Page, "渠道状态")
}
func siteQueryPageResult(blocks []string, page int, command string) SiteQueryResult {
	status, code := "succeeded", ""
	if len(blocks) == 0 {
		status, code = "not_found", "no_data"
	} else if page < 0 || page > (len(blocks)+4)/5 {
		status, code = "not_found", "page_out_of_range"
	}
	return siteQueryOutcome(siteQueryPage(blocks, page, command), status, code)
}

// Keep complete provider blocks and reuse the command's five-block page size.
// Large results remain explicitly accessible instead of truncating price tiers.
func siteQueryPage(blocks []string, page int, command string) string {
	if len(blocks) == 0 {
		return "暂无内容。"
	}
	if page == 0 {
		page = 1
	}
	pages := (len(blocks) + 4) / 5
	if page < 1 || page > pages {
		return fmt.Sprintf("查询结果共 %d 页，请指定有效页码。", pages)
	}
	body := strings.Join(blocks[(page-1)*5:min(page*5, len(blocks))], "\n\n")
	if utf8.RuneCountInString(body) > 5000 {
		if command == "" {
			return "查询结果较长，请缩小范围到具体活动后再查询。"
		}
		if page > 1 {
			command += fmt.Sprintf(" %d", page)
		}
		return "查询结果较长，请通过 " + command + " 查看完整内容。"
	}
	if pages > 1 {
		body += fmt.Sprintf("\n\n第 %d/%d 页", page, pages)
		if page < pages {
			body += fmt.Sprintf("\n可继续查询第 %d 页", page+1)
			if command != "" {
				body += fmt.Sprintf("；指令：%s %d", command, page+1)
			}
		}
	}
	return body
}

func (s *Service) querySiteActivityRules(ctx context.Context, c Config, j Job, q siteQuery) SiteQueryResult {
	if s.db == nil {
		return siteQueryOutcome("活动规则查询暂时不可用。", "unavailable", "storage_unavailable")
	}
	// Read only configuration, with no user progress or settlement helpers.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return siteQueryOutcome("活动规则查询失败，请稍后重试。", "failed", "config_read_failed")
	}
	defer func() { _ = tx.Rollback() }()
	current, err := s.loadConfig(ctx, tx)
	if err != nil {
		return siteQueryOutcome("活动规则查询失败，请稍后重试。", "failed", "config_read_failed")
	}
	if current.AppID != c.AppID || !current.Enabled || !current.allows(j.GroupID) {
		return siteQueryOutcome("当前群未启用机器人，活动规则暂时不可用。", "unavailable", "group_disabled")
	}
	if current.groupPolicy(j.GroupID).DisableActivities {
		return siteQueryOutcome("当前群未开启活动。", "unavailable", "activities_disabled")
	}
	activity := q.Activity
	if activity == "" {
		activity = "all"
	}
	var sections []string
	if activity == "all" || activity == "checkin" || activity == "growth" {
		checkin, e := loadCheckinConfig(ctx, tx, current.CheckinReward)
		if e != nil {
			return siteQueryOutcome("活动规则查询失败，请稍后重试。", "failed", "config_read_failed")
		}
		if activity == "all" || activity == "checkin" {
			sections = append(sections, siteCheckinRules(checkin))
		}
		if activity == "all" || activity == "growth" {
			sections = append(sections, siteGrowthRules(checkin.Growth))
		}
	}

	if activity == "all" || activity == "lottery" {
		lottery, e := loadLotteryConfig(ctx, tx)
		if e != nil {
			return siteQueryOutcome("活动规则查询失败，请稍后重试。", "failed", "config_read_failed")
		}
		sections = append(sections, siteLotteryRules(lottery))
	}
	if err = tx.Commit(); err != nil {
		return siteQueryOutcome("活动规则查询失败，请稍后重试。", "failed", "config_read_failed")
	}
	body := strings.Join(sections, "\n\n") + "\n\n以上仅为当前活动规则；未查询个人资格或进度，未执行签到、抽奖或发奖。"
	return siteQueryPageResult(paginateCommand(body), q.Page, "")
}

func siteRuleMoney(amount float64) string {
	return "USD " + decimal.NewFromFloat(amount).String()
}

func siteCheckinRules(c CheckinConfig) string {
	if !c.Enabled {
		return "📅 **签到规则**\n签到活动未开启。"
	}
	amount := siteRuleMoney(c.MinAmount)
	if c.MinAmount != c.MaxAmount {
		amount += "～" + siteRuleMoney(c.MaxAmount)
	}
	text := "📅 **签到规则**\n每日签到一次（北京时间）\n奖励：" + amount + "\n参与条件：" + c.describe() + "\n" + c.countingDescription() + "\n参与：签到"
	if reward := c.streakReward(); reward.enabled() {
		text += fmt.Sprintf("\n连续签到每 %d 天奖励：%s", c.streakDays(), reward.description())
		text += siteRuleClaimInstructions(reward)
	}
	return text
}

func siteLotteryRules(c LotteryConfig) string {
	if !c.Enabled {
		return "🎉 **抽奖规则**\n抽奖活动未开启。"
	}
	text := fmt.Sprintf("🎉 **%s**\n统计起点：%s\n起点后累计实付充值本金每满人民币 %.2f 元送 %d 次（不含手续费）\n每次抽奖消耗 1 次；可发送 抽奖 1～10 连抽\n需绑定网站账号。\n\n**普通奖池**", replyPlainLabel(c.Title), lotteryPeriodStartLabel, c.RechargeStep, c.ChancesPerStep)
	for _, p := range c.Prizes {
		text += fmt.Sprintf("\n\n%s\n%s", replyPlainLabel(p.Name), siteRuleMoney(p.Amount))
	}
	if len(c.TokenTiers) > 0 {
		text += "\n\n按北京时间今日 Token 用量取最高档，每个普通奖项分别获得加成；超出100%按完整奖池折算，耗尽份额不分给剩余奖项。"
	}
	if c.GuaranteeEnabled {
		text += fmt.Sprintf("\n\n**保底奖池**\n连续未中奖时最晚第 %d 抽触发；任何正额度中奖后重新计数。", c.GuaranteeEvery)
		for _, p := range c.GuaranteePrizes {
			text += fmt.Sprintf("\n\n%s\n%s", replyPlainLabel(p.Name), siteRuleMoney(p.Amount))
		}
	}
	return text
}

func siteGrowthRules(c GrowthConfig) string {
	text := "🌱 **成长任务规则**"
	count := 0
	for _, set := range []struct {
		tasks    []GrowthTask
		periodic bool
	}{{c.tasks(), false}, {c.PeriodicTasks, true}} {
		for _, task := range set.tasks {
			if !task.Enabled || !task.reward().enabled() {
				continue
			}
			count++
			kind := "一次性"
			if set.periodic {
				kind = "周期任务，每累计达标可再获奖励"
			}
			text += fmt.Sprintf("\n\n**%s**\n类型：%s\n目标：%s\n奖励：%s", replyPlainLabel(task.Name), kind, siteGrowthTarget(task), task.reward().description())
			text += siteRuleClaimInstructions(task.reward())
		}
	}
	if count == 0 {
		return text + "\n暂无已开启的成长任务。"
	}
	return text + "\n\n需绑定网站账号；达标自动发放，实物及自定义奖品由管理员交付。\n个人进度：成长任务"
}

func siteGrowthTarget(t GrowthTask) string {
	switch t.Kind {
	case "binding":
		return "完成账号绑定"
	case "usage_count":
		return fmt.Sprintf("成功 API 调用累计 %.0f 次", t.Target)
	case "checkin_total":
		return fmt.Sprintf("累计签到 %.0f 天", t.Target)
	case "checkin_streak":
		return fmt.Sprintf("连续签到 %.0f 天", t.Target)
	case "usage_tokens":
		return fmt.Sprintf("累计消耗 %.0f Token", t.Target)
	case "usage_amount":
		return "累计消费 " + siteRuleMoney(t.Target)
	case "recharge_total":
		return "累计有效充值 " + siteRuleMoney(t.Target)
	default:
		return "任务类型暂不支持展示，请查看网站规则。"
	}
}

func siteRuleClaimInstructions(r GrowthReward) string {
	if r.Type != "physical" && r.Type != "other" {
		return ""
	}
	if strings.TrimSpace(r.ClaimInstructions) == "" {
		return "\n领取：联系管理员。"
	}
	return "\n领取：" + replyPlainLabel(r.ClaimInstructions)
}
