package qqcommunity

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type SiteActivities struct {
	Date            string        `json:"date"`
	Bound           bool          `json:"bound"`
	RankingsEnabled bool          `json:"rankings_enabled"`
	Tasks           []PreviewTask `json:"tasks"`
	Checkin         struct {
		Enabled          bool                    `json:"enabled"`
		Done             bool                    `json:"done"`
		Eligible         bool                    `json:"eligible"`
		Rule             string                  `json:"rule"`
		Reason           string                  `json:"reason"`
		CountingEligible bool                    `json:"counting_eligible"`
		CountingReason   string                  `json:"counting_reason"`
		Total            int                     `json:"total"`
		Streak           int                     `json:"streak"`
		StreakDays       int                     `json:"streak_days"`
		StreakReward     string                  `json:"streak_reward"`
		Min              float64                 `json:"min_amount"`
		Max              float64                 `json:"max_amount"`
		DefaultMin       float64                 `json:"default_min_amount"`
		DefaultMax       float64                 `json:"default_max_amount"`
		CouponQuantity   int                     `json:"coupon_quantity"`
		RewardTiers      []siteCheckinRewardTier `json:"reward_tiers"`
		Participation    siteConditions          `json:"participation"`
		Counting         siteConditions          `json:"counting"`
		Milestones       []PreviewTask           `json:"milestones"`
		History          []siteCheckinDay        `json:"history"`
	} `json:"checkin"`
	Lottery struct {
		Enabled    bool                `json:"enabled"`
		Title      string              `json:"title"`
		Remaining  int64               `json:"remaining"`
		Used       int64               `json:"used"`
		Until      int64               `json:"draws_until_guarantee"`
		Every      int64               `json:"guarantee_every"`
		Prizes     []siteActivityPrize `json:"prizes"`
		Guaranteed []siteActivityPrize `json:"guarantee_prizes"`
	} `json:"lottery"`
	Invite struct {
		Enabled    bool   `json:"enabled"`
		Eligible   bool   `json:"eligible"`
		Rule       string `json:"rule"`
		DailyLimit int    `json:"daily_limit"`
		Today      int    `json:"today"`
		Rewarded   int    `json:"rewarded"`
		Joining    int    `json:"pending_join"`
		Binding    int    `json:"pending_binding"`
	} `json:"invite"`
	Rewards struct {
		Total           float64            `json:"total"`
		CouponTotal     int                `json:"coupon_total"`
		CouponAvailable int                `json:"coupon_available"`
		Sources         []siteRewardSource `json:"sources"`
		Recent          []siteReward       `json:"recent"`
	} `json:"rewards"`
}

// 面向用户的奖池不包含后台库存、分配计数和奖项 ID。
type siteActivityPrize struct {
	Name           string  `json:"name"`
	Amount         float64 `json:"amount"`
	ProbabilityBPS int     `json:"probability_bps"`
}

func sitePrizePool(prizes []LotteryPrize) []siteActivityPrize {
	out := make([]siteActivityPrize, 0, len(prizes))
	for _, p := range prizes {
		out = append(out, siteActivityPrize{p.Name, p.Amount, p.ProbabilityBPS})
	}
	return out
}

type siteRewardSource struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
}

type siteReward struct {
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Reward    string    `json:"reward"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type siteCheckinDay struct {
	Date    string  `json:"date"`
	Done    bool    `json:"done"`
	Counted bool    `json:"counted"`
	Amount  float64 `json:"amount"`
}

func (s *Service) SiteActivities(ctx context.Context, uid int64) (SiteActivities, error) {
	var out SiteActivities
	preview, err := s.activityPreview(ctx, uid, &out)
	out.Tasks = preview.Tasks
	return out, err
}

func (out *SiteActivities) load(ctx context.Context, tx *transaction, c Config, cfg CheckinConfig, l LotteryConfig, p ActivityPreview, at time.Time, total, streak int) error {
	uid := p.UserID
	out.Date, out.Bound = day(at), p.Bound
	ranking, err := loadRankingConfig(ctx, tx)
	if err != nil {
		return err
	}
	out.RankingsEnabled = ranking.Enabled
	ch := &out.Checkin
	ch.Participation.Groups = []siteConditionGroup{}
	ch.Counting.Groups = []siteConditionGroup{}
	ch.Milestones = []PreviewTask{}
	ch.RewardTiers = []siteCheckinRewardTier{}
	ch.Enabled, ch.Done, ch.Eligible, ch.Rule = cfg.Enabled, p.CheckinDone, p.CheckinEligible, p.CheckinRule
	ch.Total, ch.Streak, ch.StreakDays = total, streak, cfg.streakDays()
	if reward := cfg.streakReward(); reward.enabled() {
		ch.StreakReward = reward.description()
	}
	ch.DefaultMin, ch.DefaultMax = cfg.MinAmount, cfg.MaxAmount
	tier, err := cfg.matchRewardTier(ctx, tx, uid, at, false, &ch.RewardTiers)
	if err != nil {
		return err
	}
	selected := cfg.rewardForTier(tier)
	ch.Min, ch.Max = selected.MinAmount, selected.MaxAmount
	ch.CountingEligible = true
	if !ch.Eligible {
		ch.Reason = ch.Rule
	}
	for _, rules := range []*CheckinEligibilityRules{cfg.Eligibility, cfg.CountingEligibility} {
		if rules == nil || len(rules.Groups) == 0 {
			continue
		}
		progress, err := loadCheckinEligibilityProgress(ctx, tx, uid, at, false, rules.Groups)
		if err != nil {
			return err
		}
		view := siteRuleProgress(*rules, progress)
		if rules == cfg.Eligibility {
			ch.Participation = view
			continue
		}
		ch.Counting = view
		ch.CountingEligible, _ = rules.evaluate(progress)
		if !ch.CountingEligible {
			ch.CountingReason = cfg.countingDescription()
		}
	}
	start := beijingDayStart(at)
	first := start.AddDate(0, 0, -6)
	for i := 0; i < 7; i++ {
		ch.History = append(ch.History, siteCheckinDay{Date: day(first.AddDate(0, 0, i))})
	}
	rows, err := tx.QueryContext(ctx, `SELECT created_at,amount,counts_for_streak FROM qqc_rewards WHERE user_id=$1 AND kind='checkin' AND created_at >= $2 AND created_at < $3`, uid, first, start.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var created time.Time
		var entry siteCheckinDay
		if err = rows.Scan(&created, &entry.Amount, &entry.Counted); err != nil {
			return err
		}
		entry.Date, entry.Done = day(created), true
		for i := range ch.History {
			if entry.Date == ch.History[i].Date {
				ch.History[i] = entry
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	today := ch.History[len(ch.History)-1]
	if today.Done {
		ch.CountingEligible = today.Counted
	}
	lottery := &out.Lottery
	lottery.Enabled, lottery.Title, lottery.Prizes = l.Enabled, l.Title, sitePrizePool(l.Prizes)
	lottery.Remaining, lottery.Used = p.Lottery.Remaining, p.Lottery.Used
	lottery.Until, lottery.Every = p.Lottery.DrawsUntilGuarantee, p.Lottery.GuaranteeEvery
	lottery.Guaranteed = []siteActivityPrize{}
	if l.GuaranteeEnabled {
		lottery.Guaranteed = sitePrizePool(l.GuaranteePrizes)
	}
	invite := &out.Invite
	invite.Enabled = c.Enabled && c.InviteReward > 0 && c.InviteDailyLimit > 0
	invite.Eligible, invite.Rule, invite.DailyLimit = p.InviteEligible, p.InviteRule, c.InviteDailyLimit
	if invite.Enabled && p.Bound {
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN created_at >= $3 AND created_at < $4 THEN 1 END) FROM qqc_rewards WHERE user_id=$1 AND app_id=$2 AND kind='invite'`, uid, c.AppID, start, start.AddDate(0, 0, 1)).Scan(&invite.Rewarded, &invite.Today)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN m.joined_at IS NULL THEN 1 END), COUNT(CASE WHEN m.joined_at IS NOT NULL AND b.user_id IS NULL THEN 1 END)
 FROM qqc_members m JOIN qqc_bindings owner ON owner.app_id=m.app_id AND owner.member_id=m.inviter_id
 LEFT JOIN qqc_bindings b ON b.app_id=m.app_id AND b.member_id=m.member_id
 WHERE owner.user_id=$1 AND m.app_id=$2 AND m.left_at IS NULL AND m.invited_at IS NOT NULL
 AND ((m.joined_at IS NULL AND m.invited_at>$3) OR (m.joined_at IS NOT NULL AND m.invited_at<=m.joined_at AND m.invited_at>m.joined_at-INTERVAL '7 days'))`, uid, c.AppID, at.AddDate(0, 0, -7)).Scan(&invite.Joining, &invite.Binding)
		if err != nil {
			return err
		}
	}
	return out.loadRewards(ctx, tx, uid, at)
}

func (out *SiteActivities) loadRewards(ctx context.Context, tx *transaction, uid int64, at time.Time) error {
	r := &out.Rewards
	r.Sources = []siteRewardSource{}
	r.Recent = []siteReward{}
	labels := map[string]string{"checkin": "每日签到", "invite": "邀请奖励", "growth": "成长任务", "streak": "连续签到", "lottery": "幸运抽奖", "ranking": "排行奖励", "redemption": "兑换奖励"}
	rows, err := tx.QueryContext(ctx, `SELECT kind,SUM(amount) FROM qqc_rewards WHERE user_id=$1 GROUP BY kind ORDER BY SUM(amount) DESC`, uid)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item siteRewardSource
		if err = rows.Scan(&item.Label, &item.Amount); err != nil {
			return err
		}
		if label, ok := labels[item.Label]; ok {
			item.Label = label
		}
		r.Total += item.Amount
		r.Sources = append(r.Sources, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	// 以发放快照还原非余额奖励与待发状态；余额流水和奖项只显示一次。
	recent, err := tx.QueryContext(ctx, `WITH recent AS (
 (SELECT id,source_kind AS kind,batch_name AS name,reward_type,amount,quantity,prize_name,claim_instructions,status,redeemed_at AS awarded_at
 FROM qqc_reward_codes WHERE user_id=$1 AND status IN ('fulfilled','pending') ORDER BY redeemed_at DESC,id DESC LIMIT 20)
 UNION ALL
 (SELECT id,kind,'','balance',amount,0,'','','fulfilled',created_at FROM qqc_rewards r
 WHERE user_id=$1 AND amount>0 AND kind NOT IN ('lottery','redemption')
 AND NOT EXISTS(SELECT 1 FROM qqc_reward_codes c WHERE c.source_key=r.reward_key AND c.user_id=$1)
 ORDER BY created_at DESC,id DESC LIMIT 20)
 UNION ALL
 (SELECT id,'lottery',prize_name,'balance',amount,0,'','','fulfilled',created_at
 FROM qqc_lottery_draws WHERE user_id=$1 ORDER BY created_at DESC,id DESC LIMIT 20)
 ) SELECT kind,name,reward_type,amount,quantity,prize_name,claim_instructions,status,awarded_at FROM recent
 ORDER BY awarded_at DESC,id DESC LIMIT 20`, uid)
	if err != nil {
		return err
	}
	defer recent.Close()
	for recent.Next() {
		var item siteReward
		var reward GrowthReward
		if err = recent.Scan(&item.Kind, &item.Name, &reward.Type, &reward.Amount, &reward.Quantity, &reward.PrizeName, &reward.ClaimInstructions, &item.Status, &item.CreatedAt); err != nil {
			return err
		}
		if item.Name == "" {
			item.Name = labels[item.Kind]
		}
		if item.Kind == "lottery" {
			item.Name = "抽奖 · " + item.Name
		}
		item.Reward = reward.description()
		if item.Status == "pending" {
			item.Reward += " · " + reward.deliveryNote()
		}
		r.Recent = append(r.Recent, item)
	}
	if err = recent.Err(); err != nil {
		return err
	}
	if tx.mysql {
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN c.status='active' AND c.starts_at<=$2 AND c.expires_at>$2 AND c.used_count=0 THEN 1 END) FROM coupon_wallet w JOIN coupons c ON c.id=w.coupon_id WHERE w.user_id=$1`, uid, at).Scan(&r.CouponTotal, &r.CouponAvailable)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM qq_coupon_rules WHERE scene='checkin'`).Scan(&out.Checkin.CouponQuantity)
	}
	return err
}

type siteRankingEntry struct {
	Rank  int    `json:"rank"`
	Email string `json:"email"`
}

type SiteRankings struct {
	Date   string             `json:"date"`
	Tokens []siteRankingEntry `json:"tokens"`
	Amount []siteRankingEntry `json:"amount"`
}

var ErrSiteRankingsClosed = errors.New("排行榜未开启")

func (s *Service) SiteRankings(ctx context.Context) (SiteRankings, error) {
	at := beijingDayStart(time.Now())
	out := SiteRankings{day(at), []siteRankingEntry{}, []siteRankingEntry{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	cfg, err := loadRankingConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	if !cfg.Enabled {
		return out, ErrSiteRankingsClosed
	}
	entries, err := dailyRankingEntries(ctx, tx, at, at.AddDate(0, 0, 1))
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		row := siteRankingEntry{entry.Rank, maskRankingEmail(entry.Email)}
		if entry.Kind == "tokens" {
			out.Tokens = append(out.Tokens, row)
			continue
		}
		out.Amount = append(out.Amount, row)
	}
	return out, tx.Commit()
}

// 与网页签到使用同一套任务资格、用户锁、周期键和预算检查。
func (s *Service) ClaimSiteRewards(ctx context.Context, uid int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c, err := s.lockConfig(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, c.AppID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, checkinConfigLock); err != nil {
		return err
	}
	var active int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE`, uid).Scan(&active); err != nil {
		return err
	}
	cfg, err := loadCheckinConfig(ctx, tx, c.CheckinReward)
	if err != nil {
		return err
	}
	var j Job
	err = tx.QueryRowContext(ctx, `SELECT member_id,group_id FROM qqc_bindings WHERE app_id=$1 AND user_id=$2`, c.AppID, uid).Scan(&j.MemberID, &j.GroupID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if j.MemberID == "" {
		cfg = withoutBindingTask(cfg)
	}
	if _, _, _, err = settleGrowthForUser(ctx, tx, c, j, uid, cfg, time.Now()); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.invalidate(ctx, uid)
	if !c.Enabled || c.InviteReward <= 0 || c.InviteDailyLimit <= 0 || j.MemberID == "" {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.member_id,m.group_id FROM qqc_members m
 JOIN qqc_bindings b ON b.app_id=m.app_id AND b.member_id=m.member_id
 WHERE m.app_id=$1 AND m.inviter_id=$2 AND m.joined_at IS NOT NULL AND m.left_at IS NULL AND m.invited_at<=m.joined_at AND m.invited_at>m.joined_at-INTERVAL '7 days'
 AND NOT EXISTS(SELECT 1 FROM qqc_rewards r WHERE r.app_id=m.app_id AND r.kind='invite' AND r.source_member_id=m.member_id) ORDER BY m.joined_at`, c.AppID, j.MemberID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var jobs []Job
	for rows.Next() {
		var candidate Job
		if err = rows.Scan(&candidate.MemberID, &candidate.GroupID); err != nil {
			return err
		}
		jobs = append(jobs, candidate)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, candidate := range jobs {
		if _, err = s.rewardForRecipient(ctx, c, candidate, "invite", uid); err != nil {
			return err
		}
	}
	return nil
}
