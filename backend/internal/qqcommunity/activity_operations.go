// 适配 DeanZFC/sub2api-custom 15bde9a07。保留本站奖池、限量库存、活动群和历史任务标识。
package qqcommunity

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type ActivityOverview struct {
	Version string   `json:"version"`
	Budget  *float64 `json:"budget"`
	Groups  []string `json:"groups"`
	Checkin bool     `json:"checkin"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Lottery bool     `json:"lottery"`
	Ranking bool     `json:"ranking"`
}

type ActivityTemplateRequest struct {
	Version   string  `json:"version" binding:"required"`
	Template  string  `json:"template" binding:"oneof=light active"`
	Budget    float64 `json:"budget" binding:"gt=0,lte=1000000"`
	Confirmed bool    `json:"confirmed" binding:"required"`
}

type activityBundle struct {
	Checkin CheckinConfig
	Lottery LotteryConfig
	Ranking RankingConfig
}

func loadActivityBundle(ctx context.Context, tx *transaction, c Config) (activityBundle, error) {
	var b activityBundle
	var err error
	b.Checkin, err = loadCheckinConfig(ctx, tx, c.CheckinReward)
	if err != nil {
		return b, err
	}
	b.Lottery, err = loadLotteryConfig(ctx, tx)
	if err != nil {
		return b, err
	}
	b.Ranking, err = loadRankingConfig(ctx, tx)
	return b, err
}

func (b activityBundle) overview(c Config) ActivityOverview {
	version := ConfigVersion([]interface{}{c.AppID, c.RewardBudgetDaily, b})
	out := ActivityOverview{Version: version, Budget: c.RewardBudgetDaily, Groups: []string{}, Checkin: b.Checkin.Enabled, Min: b.Checkin.MinAmount, Max: b.Checkin.MaxAmount, Lottery: b.Lottery.Enabled, Ranking: b.Ranking.SettlementStart != "" && b.Ranking.RewardsEnabled}
	for _, g := range c.AllowedGroups {
		if !c.groupPolicy(g).DisableNotifications {
			out.Groups = append(out.Groups, g)
		}
	}
	return out
}

func (s *Service) ActivityOverview(ctx context.Context) (ActivityOverview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return ActivityOverview{}, err
	}
	defer tx.Rollback()
	c, err := s.loadConfig(ctx, tx)
	if err != nil {
		return ActivityOverview{}, err
	}
	b, err := loadActivityBundle(ctx, tx, c)
	if err != nil {
		return ActivityOverview{}, err
	}
	return b.overview(c), tx.Commit()
}

func (b *activityBundle) apply(active bool, at time.Time) {
	b.Checkin.Enabled = true
	b.Checkin.MinAmount, b.Checkin.MaxAmount = .01, .05
	b.Lottery.Enabled = active
	b.Ranking.Enabled = active
	b.Ranking.RewardsEnabled = active
	b.Ranking.EffectiveDay = beijingDayStart(at).AddDate(0, 0, 1).Format(time.DateOnly)
	if !active {
		return
	}
	if b.Ranking.SettlementStart == "" {
		b.Ranking.SettlementStart = b.Ranking.EffectiveDay
	}
	b.Ranking.AmountRewards = []RankingPrize{}
	b.Ranking.TokenRewards = []RankingPrize{}
	for i, v := range []float64{.1, .05, .02} {
		b.Ranking.TokenRewards = append(b.Ranking.TokenRewards, RankingPrize{Rank: i + 1, Reward: GrowthReward{Type: "balance", Amount: v}})
	}
}

func (s *Service) ApplyActivityTemplate(ctx context.Context, req ActivityTemplateRequest) error {
	_, err := s.saveConfigTransaction(ctx, func(c Config) (Config, error) {
		c.RewardBudgetDaily = &req.Budget
		return c, nil
	}, "limits", func(tx *transaction, old Config) error {
		for _, lock := range []int64{checkinConfigLock, lotteryConfigLock, rankingConfigLock} {
			if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lock); err != nil {
				return err
			}
		}
		b, err := loadActivityBundle(ctx, tx, old)
		if err != nil {
			return err
		}
		if b.overview(old).Version != req.Version {
			return ErrConfigConflict
		}
		b.apply(req.Template == "active", time.Now())
		if err = validateCheckin(b.Checkin); err != nil {
			return err
		}
		if err = validateLottery(b.Lottery); err != nil {
			return err
		}
		if err = validateRankingConfig(b.Ranking); err != nil {
			return err
		}
		for key, value := range map[string]interface{}{checkinConfigKey: b.Checkin, lotteryConfigKey: b.Lottery} {
			raw, e := json.Marshal(value)
			if e != nil {
				return e
			}
			if _, e = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, key, string(raw)); e != nil {
				return e
			}
		}
		return saveRankingRules(ctx, tx, b.Ranking)
	})
	return err
}

type RewardReportRow struct {
	Source   string `json:"source"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Users    int64  `json:"users"`
	Records  int64  `json:"records"`
	Amount   string `json:"amount"`
	Quantity int64  `json:"quantity"`
}

func (s *Service) RewardReport(ctx context.Context, start, end time.Time) ([]RewardReportRow, error) {
	// 余额只从到账流水取，避免成长奖励的核销快照重复计入金额。
	rows, err := s.db.QueryContext(ctx, `SELECT source,reward_type,status,COUNT(DISTINCT user_id),COUNT(*),SUM(amount),SUM(quantity) FROM (
 SELECT kind AS source,'balance' AS reward_type,'fulfilled' AS status,user_id,amount,0 AS quantity FROM qqc_rewards WHERE created_at >= $1 AND created_at < $2
 UNION ALL SELECT source_kind,reward_type,status,user_id,0,quantity FROM qqc_reward_codes WHERE reward_type<>'balance' AND redeemed_at >= $1 AND redeemed_at < $2
 ) ledger GROUP BY source,reward_type,status ORDER BY source,reward_type,status`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RewardReportRow{}
	for rows.Next() {
		var item RewardReportRow
		if err = rows.Scan(&item.Source, &item.Type, &item.Status, &item.Users, &item.Records, &item.Amount, &item.Quantity); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Service) SendAnnouncement(ctx context.Context, group, body string) error {
	c, err := s.Config(ctx)
	if err != nil {
		return err
	}
	if !c.Enabled || !c.allows(group) || c.groupPolicy(group).DisableNotifications {
		return ErrDisabled
	}
	body = strings.TrimSpace(body)
	_, err = s.sendOneBot(ctx, c, Job{GroupID: group, SuppressMention: true}, body, nil)
	return err
}

type ActivityBudget struct {
	Version string   `json:"version" binding:"required"`
	Budget  *float64 `json:"reward_budget_daily"`
	Alert   float64  `json:"reward_alert_daily"`
}

type SiteActivityReport struct {
	ActivityBudget
	RewardSummary
}

func (s *Service) SiteActivityReport(ctx context.Context) (SiteActivityReport, error) {
	c, err := s.Config(ctx)
	if err != nil {
		return SiteActivityReport{}, err
	}
	now := time.Now()
	out := SiteActivityReport{
		ActivityBudget: ActivityBudget{Version: sectionVersion(c, "limits"), Budget: c.RewardBudgetDaily, Alert: c.RewardAlertDaily},
		RewardSummary:  RewardSummary{Day: day(now)},
	}
	err = s.loadRewardSummary(ctx, &out.RewardSummary, now, c.RewardAlertDaily)
	return out, err
}

func (s *Service) SaveActivityBudget(ctx context.Context, draft ActivityBudget) error {
	_, err := s.saveConfigChecked(ctx, func(old Config) (Config, error) {
		if sectionVersion(old, "limits") != draft.Version {
			return old, ErrConfigConflict
		}
		old.RewardBudgetDaily, old.RewardAlertDaily = draft.Budget, draft.Alert
		return old, nil
	}, "")
	return err
}
