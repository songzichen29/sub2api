package qqcommunity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
)

const (
	checkinConfigKey  = "qqc_checkin_config"
	lotteryConfigKey  = "qqc_lottery_config"
	checkinConfigLock = 71427301
	lotteryConfigLock = 71427302
)

type CheckinConfig struct {
	RewardTiers         []CheckinRewardTier      `json:"reward_tiers,omitempty"`
	Eligibility         *CheckinEligibilityRules `json:"eligibility,omitempty"`
	CountingEligibility *CheckinEligibilityRules `json:"counting_eligibility,omitempty"`
	StreakReward        *GrowthReward            `json:"streak_reward,omitempty"`
	StreakDays          int                      `json:"streak_days"`
	StreakChances       int                      `json:"streak_chances"`
	Growth              GrowthConfig             `json:"growth"`
	Enabled             bool                     `json:"enabled"`
	MinAmount           float64                  `json:"min_amount"`
	MaxAmount           float64                  `json:"max_amount"`
	RechargeRequirement
}
type InviteConfig struct {
	InviteReward     float64 `json:"invite_reward"`
	InviteDailyLimit int     `json:"invite_daily_limit"`
	RechargeRequirement
}
type LotteryPrize struct {
	ID             string  `json:"id,omitempty"`
	StockLimit     *int64  `json:"stock_limit,omitempty"`
	Allocated      int64   `json:"allocated,omitempty"`
	Name           string  `json:"name"`
	Amount         float64 `json:"amount"`
	ProbabilityBPS int     `json:"probability_bps"`
}
type LotteryConfig struct {
	PublicGroups     []LotteryPublicGroup `json:"public_groups,omitempty"`
	TokenTiers       []CampaignTokenTier  `json:"token_tiers,omitempty"`
	Enabled          bool                 `json:"enabled"`
	Title            string               `json:"title"`
	RechargeStep     float64              `json:"recharge_step"`
	ChancesPerStep   int64                `json:"chances_per_step"`
	Prizes           []LotteryPrize       `json:"prizes"`
	GuaranteeEnabled bool                 `json:"guarantee_enabled"`
	GuaranteeEvery   int64                `json:"guarantee_every"`
	GuaranteePrizes  []LotteryPrize       `json:"guarantee_prizes"`
}

func defaultLotteryConfig() LotteryConfig {
	return LotteryConfig{
		Title: "幸运抽奖", RechargeStep: 10, ChancesPerStep: 1,
		GuaranteeEvery:  10,
		GuaranteePrizes: []LotteryPrize{{Name: "保底奖励", Amount: 1, ProbabilityBPS: 10000}},
		Prizes: []LotteryPrize{
			{Name: "额度奖励", Amount: 0.1, ProbabilityBPS: 1000},
			{Name: "谢谢参与", Amount: 0, ProbabilityBPS: 9000},
		},
	}
}
func readActivityConfig(ctx context.Context, db queryRower, key string, dst any) (bool, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), dst)
}
func loadCheckinConfig(ctx context.Context, db queryRower, legacy float64) (CheckinConfig, error) {
	c := CheckinConfig{Enabled: legacy > 0, MinAmount: legacy, MaxAmount: legacy,
		RechargeRequirement: RechargeRequirement{RechargeWindowDays: DefaultRechargeWindowDays}}
	_, err := readActivityConfig(ctx, db, checkinConfigKey, &c)
	c.RechargeWindowDays = c.windowDays()
	c.StreakDays = c.streakDays()
	c.Growth.Tasks = c.Growth.tasks()
	return c, err
}
func (s *Service) CheckinConfig(ctx context.Context) (CheckinConfig, error) {
	c, err := s.Config(ctx)
	if err != nil {
		return CheckinConfig{}, err
	}
	return loadCheckinConfig(ctx, s.db, c.CheckinReward)
}
func loadLotteryConfig(ctx context.Context, db queryRower) (LotteryConfig, error) {
	c := defaultLotteryConfig()
	_, err := readActivityConfig(ctx, db, lotteryConfigKey, &c)
	return c, err
}
func (s *Service) LotteryConfig(ctx context.Context) (LotteryConfig, error) {
	c, err := loadLotteryConfig(ctx, s.db)
	if err != nil {
		return c, err
	}
	return c, loadLotteryStock(ctx, s.db, c.Prizes)
}
func validRewardAmount(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n >= 0 && n <= 1000 && math.Abs(n*1e8-math.Round(n*1e8)) <= .001
}
func (s *Service) InviteConfig(ctx context.Context) (InviteConfig, error) {
	c, err := s.Config(ctx)
	requirement := c.inviteRechargeRequirement()
	requirement.RechargeWindowDays = requirement.windowDays()
	return InviteConfig{
		InviteReward: c.InviteReward, InviteDailyLimit: c.InviteDailyLimit,
		RechargeRequirement: requirement,
	}, err
}
func (s *Service) SaveInviteConfig(ctx context.Context, c InviteConfig) error {
	if !validRewardAmount(c.InviteReward) {
		return errors.New("邀请奖励需在 0 到 1000 USD 之间，最多 8 位小数；0 表示关闭")
	}
	if c.InviteDailyLimit < 0 || c.InviteDailyLimit > 100000 {
		return errors.New("每位邀请人每日奖励次数需在 0 到 100000 之间；0 表示禁止")
	}
	if err := validateRechargeRequirement(c.RechargeRequirement); err != nil {
		return err
	}
	_, err := s.saveConfigChecked(ctx, func(old Config) (Config, error) {
		if err := checkConfigVersion(ctx, inviteConfigOf(old)); err != nil {
			return old, err
		}
		old.InviteReward = c.InviteReward
		old.InviteDailyLimit = c.InviteDailyLimit
		old.InviteMinRechargeTotal = c.MinRechargeTotal
		old.InviteMinRecharge30d = c.MinRecharge30d
		old.InviteRechargeWindowDays = c.windowDays()
		return old, nil
	}, "")
	return err
}
func validateCheckin(c CheckinConfig) error {
	if err := validateCheckinEligibility(c.Eligibility); err != nil {
		return err
	}
	if err := validateCheckinEligibility(c.CountingEligibility); err != nil {
		return err
	}
	if err := validateGrowth(c); err != nil {
		return err
	}
	if err := validateCheckinRange(c.MinAmount, c.MaxAmount); err != nil {
		return err
	}
	if err := validateCheckinRewardTiers(c.RewardTiers); err != nil {
		return err
	}
	return validateRechargeRequirement(c.RechargeRequirement)
}
func validateLottery(c LotteryConfig) error {
	if err := validateLotteryPublicGroups(c.PublicGroups); err != nil {
		return err
	}
	if strings.TrimSpace(c.Title) == "" || len([]rune(c.Title)) > 60 {
		return errors.New("活动名称需为 1 到 60 个字符")
	}
	if math.IsNaN(c.RechargeStep) || math.IsInf(c.RechargeStep, 0) || c.RechargeStep < .01 || c.RechargeStep > 1e9 || math.Abs(c.RechargeStep*100-math.Round(c.RechargeStep*100)) > .001 {
		return errors.New("累计充值门槛需为 0.01 到 1000000000 USD，最多 2 位小数")
	}
	if c.ChancesPerStep < 1 || c.ChancesPerStep > 1000 {
		return errors.New("每档赠送次数需在 1 到 1000 之间")
	}
	if err := validateLotteryPrizes(c.Prizes); err != nil {
		return err
	}
	for _, p := range c.Prizes {
		if p.StockLimit != nil && (*p.StockLimit < 0 || *p.StockLimit > 1000000 || p.Amount <= 0) {
			return errors.New("仅额度奖项可限量，数量需在 0 到 1000000 之间；留空表示不限量")
		}
	}
	base := 0
	for _, p := range c.Prizes {
		if p.Amount > 0 {
			base += p.ProbabilityBPS
		}
	}
	if len(c.TokenTiers) > 0 && base == 0 {
		return errors.New("Token 加成需要至少一个普通额度奖项")
	}
	if err := validateTokenTiers(c.TokenTiers); err != nil {
		return err
	}
	for _, p := range c.GuaranteePrizes {
		if p.StockLimit != nil {
			return errors.New("保底奖池不限量，请移除保底奖项数量")
		}
	}
	if c.GuaranteeEvery < 0 || c.GuaranteeEvery > 1000000 || (c.GuaranteeEnabled && c.GuaranteeEvery == 0) {
		return errors.New("保底周期需为 1 到 1000000 次")
	}
	if c.GuaranteeEnabled {
		if err := validateLotteryPrizes(c.GuaranteePrizes); err != nil {
			return fmt.Errorf("保底奖池：%w", err)
		}
		for _, p := range c.GuaranteePrizes {
			if p.Amount <= 0 {
				return errors.New("保底奖项额度必须大于 0")
			}
		}
	}
	return nil
}
func validateLotteryPrizes(prizes []LotteryPrize) error {
	if len(prizes) < 1 || len(prizes) > 20 {
		return errors.New("请配置 1 到 20 个奖项")
	}
	sum := 0
	for _, p := range prizes {
		if strings.TrimSpace(p.Name) == "" || len([]rune(p.Name)) > 60 || !validRewardAmount(p.Amount) || p.ProbabilityBPS < 1 || p.ProbabilityBPS > 10000 {
			return errors.New("奖项名称、金额或概率不正确；概率最小 0.01%，金额最多 1000 USD")
		}
		sum += p.ProbabilityBPS
	}
	if sum != 10000 {
		return errors.New("所有奖项的中奖概率合计必须为 100%")
	}
	return nil
}
func (s *Service) saveActivityConfig(ctx context.Context, key string, lock int64, c any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lock); err != nil {
		return err
	}
	switch key {
	case checkinConfigKey:
		bot, e := s.loadConfig(ctx, tx)
		if e != nil {
			return e
		}
		current, e := loadCheckinConfig(ctx, tx, bot.CheckinReward)
		if e != nil {
			return e
		}
		section, _ := ctx.Value(checkinSectionContextKey{}).(string)
		if e = checkCheckinVersion(ctx, current, section); e != nil {
			return e
		}
		next, ok := c.(CheckinConfig)
		if !ok {
			return errors.New("invalid checkin configuration")
		}
		switch section {
		case "checkin":
			next.Growth = current.Growth
		case "tasks":
			current.Growth.Tasks = next.Growth.Tasks
			next = current
		case "periodic_tasks":
			current.Growth.PeriodicTasks = next.Growth.PeriodicTasks
			next = current
		case "":
		default:
			return errors.New("未知活动配置模块")
		}
		if e = validateCheckin(next); e != nil {
			return e
		}
		c = next
	case lotteryConfigKey:
		current, e := loadLotteryConfig(ctx, tx)
		if e != nil {
			return e
		}
		if e = checkConfigVersion(ctx, current); e != nil {
			return e
		}
		next, ok := c.(LotteryConfig)
		if !ok {
			return errors.New("invalid lottery configuration")
		}
		if e = prepareLotteryStock(ctx, tx, current, &next); e != nil {
			return e
		}
		c = next
		if len(next.PublicGroups) > 0 {
			bot, e := s.loadConfig(ctx, tx)
			if e != nil {
				return e
			}
			for _, group := range next.PublicGroups {
				if !lotteryGroupAllowed(bot, group.GroupID) {
					return errors.New("公开活动群必须是已开放活动的群")
				}
			}
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, key, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Service) SaveCheckinConfig(ctx context.Context, c CheckinConfig) error {
	if err := validateCheckin(c); err != nil {
		return err
	}
	c.RechargeWindowDays = c.windowDays()
	c.StreakDays = c.streakDays()
	c.Growth.Tasks = c.Growth.tasks()
	return s.saveActivityConfig(ctx, checkinConfigKey, checkinConfigLock, c)
}
func (s *Service) SaveLotteryConfig(ctx context.Context, c LotteryConfig) error {
	if err := validateLottery(c); err != nil {
		return err
	}
	return s.saveActivityConfig(ctx, lotteryConfigKey, lotteryConfigLock, c)
}

// Integer sampling preserves 8-decimal monetary precision and includes both endpoints.
func randomCheckinAmount(c CheckinConfig) (float64, error) {
	if err := validateCheckin(c); err != nil {
		return 0, err
	}
	lo, hi := int64(math.Round(c.MinAmount*1e8)), int64(math.Round(c.MaxAmount*1e8))
	n, err := rand.Int(rand.Reader, big.NewInt(hi-lo+1))
	if err != nil {
		return 0, err
	}
	return float64(lo+n.Int64()) / 1e8, nil
}
func lotteryPrizeAt(prizes []LotteryPrize, roll int64) LotteryPrize {
	for _, p := range prizes {
		roll -= int64(p.ProbabilityBPS)
		if roll < 0 {
			return p
		}
	}
	panic("lottery roll outside validated distribution")
}

// 连续未中奖达到周期的前一抽后，下一抽保底；普通中奖和保底中奖均重新计数。
func (c LotteryConfig) drawsUntilGuarantee(misses int64) int64 {
	if !c.GuaranteeEnabled || c.GuaranteeEvery <= 0 {
		return 0
	}
	return max(1, c.GuaranteeEvery-misses)
}

// TransferConfig holds the transfer feature's operator-configurable parameters.
type TransferConfig struct {
	TransferEnabled    bool    `json:"transfer_enabled"`
	TransferFeePercent float64 `json:"transfer_fee_percent"`
	TransferMinAmount  float64 `json:"transfer_min_amount"`
	TransferMaxAmount  float64 `json:"transfer_max_amount"`
}

func (s *Service) TransferConfig(ctx context.Context) (TransferConfig, error) {
	c, err := s.Config(ctx)
	if err != nil {
		return TransferConfig{}, err
	}
	return TransferConfig{
		TransferEnabled:    c.TransferEnabled,
		TransferFeePercent: c.TransferFeePercent,
		TransferMinAmount:  c.TransferMinAmount,
		TransferMaxAmount:  c.TransferMaxAmount,
	}, nil
}

func (s *Service) SaveTransferConfig(ctx context.Context, cfg TransferConfig) error {
	_, err := s.saveConfigChecked(ctx, func(old Config) (Config, error) {
		if err := checkConfigVersion(ctx, transferConfigOf(old)); err != nil {
			return old, err
		}
		old.TransferEnabled = cfg.TransferEnabled
		old.TransferFeePercent = cfg.TransferFeePercent
		old.TransferMinAmount = cfg.TransferMinAmount
		old.TransferMaxAmount = cfg.TransferMaxAmount
		return old, nil
	}, "")
	return err
}
