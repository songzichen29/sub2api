package qqcommunity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"strconv"
)

var (
	ErrLotteryClosed    = errors.New("抽奖活动暂未开放")
	ErrLotteryNoChances = errors.New("抽奖次数不足")
	ErrLotteryAccount   = errors.New("账户不可用")
	ErrLotteryRequest   = errors.New("抽奖请求标识不正确")
	lotteryRequestID    = regexp.MustCompile(`^[a-zA-Z0-9-]{16,64}$`)
)

// Prizes and PrizeIndex describe the actual pool at settlement, even if an
// administrator changes it while the wheel is open. Never select prizes in JS.
type SiteLotteryDraw struct {
	Name         string `json:"name"`
	IsGuaranteed bool   `json:"is_guaranteed"`
	PrizeIndex   int    `json:"prize_index"`
}
type UserLotterySpin struct {
	Draws        []SiteLotteryDraw  `json:"draws,omitempty"`
	RequestID    string             `json:"request_id"`
	Prize        LotteryPrize       `json:"prize"`
	PrizeIndex   int                `json:"prize_index"`
	Prizes       []LotteryPrize     `json:"prizes"`
	IsGuaranteed bool               `json:"is_guaranteed"`
	Remaining    int64              `json:"remaining"`
	TokenBonus   *LotteryTokenBonus `json:"token_bonus,omitempty"`
}

func (s *Service) UserLotterySpin(ctx context.Context, uid int64, requestID string) (UserLotterySpin, error) {
	return s.SpinActivityLottery(ctx, uid, requestID, 1)
}
func (s *Service) SpinActivityLottery(ctx context.Context, uid int64, requestID string, count int) (UserLotterySpin, error) {
	var out UserLotterySpin
	if count < 1 || count > lotteryMaxDrawCount || uid <= 0 || !lotteryRequestID.MatchString(requestID) {
		return out, ErrLotteryRequest
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	// The same order and user lock as QQ draws prevents spending one chance
	// twice across tabs, requests, or the two entry points (also on MySQL).
	bot, err := s.lockConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,272))`, bot.AppID); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lotteryConfigLock); err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,274))`, strconv.FormatInt(uid, 10)); err != nil {
		return out, err
	}
	var activeID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE`, uid).Scan(&activeID)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrLotteryAccount
	}
	if err != nil {
		return out, err
	}
	requestKey := "web:lottery:" + strconv.FormatInt(uid, 10) + ":" + requestID
	var saved string
	err = tx.QueryRowContext(ctx, `SELECT result_text FROM qqc_lottery_draws WHERE request_key=$1 AND user_id=$2`, requestKey, uid).Scan(&saved)
	if err == nil {
		if err = json.Unmarshal([]byte(saved), &out); err != nil {
			return out, err
		}
		if len(out.Draws) == 0 {
			out.Draws = []SiteLotteryDraw{{out.Prize.Name, out.IsGuaranteed, out.PrizeIndex}}
		}
		if len(out.Draws) != count {
			return out, ErrLotteryRequest
		}
		if err = tx.Commit(); err != nil {
			return out, err
		}
		s.invalidate(ctx, uid)
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	cfg, err := loadLotteryConfig(ctx, tx)
	if err != nil {
		return out, err
	}
	if !cfg.Enabled {
		return out, ErrLotteryClosed
	}
	if err = validateLottery(cfg); err != nil {
		return out, err
	}
	state, err := lotteryState(ctx, tx, cfg, uid, true)
	if err != nil {
		return out, err
	}
	if state.Remaining < int64(count) {
		return out, ErrLotteryNoChances
	}
	if err = loadLotteryStock(ctx, tx, cfg.Prizes); err != nil {
		return out, err
	}
	var tokens int64
	if state.DrawsUntilGuarantee != 1 || (count > 1 && cfg.GuaranteeEvery > 1) {
		tokens, err = lotteryUsageTokens(ctx, tx, cfg, uid)
		if err != nil {
			return out, err
		}
	}
	misses := state.ConsecutiveMisses
	draws := make([]lotteryOutcome, count)
	out.RequestID = requestID
	out.Remaining = state.Remaining - int64(count)
	for i := range draws {
		guaranteed := cfg.drawsUntilGuarantee(misses) == 1
		pool := cfg.GuaranteePrizes
		var bonus *LotteryTokenBonus
		if !guaranteed {
			pool, bonus = lotteryPoolForTokens(cfg, tokens)
		}
		n, err := rand.Int(rand.Reader, big.NewInt(10000))
		if err != nil {
			return out, err
		}
		index, threshold := 0, int64(0)
		for k, prize := range pool {
			threshold += int64(prize.ProbabilityBPS)
			if n.Int64() < threshold {
				index = k
				break
			}
		}
		prize := pool[index]
		if i == 0 {
			out.Prize = prize
			out.PrizeIndex = index
			out.Prizes = pool
			out.IsGuaranteed = guaranteed
			out.TokenBonus = bonus
		}
		out.Draws = append(out.Draws, SiteLotteryDraw{prize.Name, guaranteed, index})
		draws[i] = lotteryOutcome{prize: prize, guaranteed: guaranteed, tokenBonus: bonus}
		misses = lotteryMissesAfter(misses, prize)
		if !guaranteed {
			cfg.reservePrize(prize)
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	// A distinct app namespace records the website origin without inventing QQ
	// identities or sending group messages. Entitlement is always user-scoped.
	err = settleLotteryDrawsWithBudget(ctx, tx, bot, "website", Job{}, uid, cfg, state, draws, requestKey, string(raw))
	if err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	s.invalidate(ctx, uid)
	return out, nil
}
