package qqcommunity

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

const webRequestID = "12345678-1234-1234-1234-123456789012"

type lotterySourceSnapshot string

func (want lotterySourceSnapshot) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var snapshot struct {
		Source   string `json:"chance_source"`
		Currency string `json:"recharge_currency"`
	}
	return json.Unmarshal([]byte(raw), &snapshot) == nil && snapshot.Source == string(want) && snapshot.Currency == "CNY"
}

func expectWebStart(m sqlmock.Sqlmock, mysql bool) {
	m.ExpectBegin()
	if mysql {
		m.ExpectQuery("SELECT id FROM qqc_transaction_lock").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
		m.ExpectExec("DO 0").WillReturnResult(sqlmock.NewResult(0, 1))
		expectCheckinConfig(m, configKey, Config{AppID: "qq"})
		for i := 0; i < 3; i++ {
			m.ExpectExec("DO 0").WillReturnResult(sqlmock.NewResult(0, 1))
		}
	} else {
		m.ExpectExec(`SELECT pg_advisory_xact_lock_shared\(71427101\)`).WillReturnResult(sqlmock.NewResult(0, 1))
		expectCheckinConfig(m, configKey, Config{AppID: "qq"})
		m.ExpectExec(`SELECT pg_advisory_xact_lock\(hashtextextended`).WithArgs("qq").WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`SELECT pg_advisory_xact_lock\(`).WithArgs(lotteryConfigLock).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec(`SELECT pg_advisory_xact_lock\(hashtextextended`).WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
	}
	m.ExpectQuery("SELECT id FROM users").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
}

func expectLotteryStreaks(m sqlmock.Sqlmock, mysql bool, uid, misses int64) {
	query := m.ExpectQuery("SELECT d.user_id,COUNT")
	if mysql {
		query.WithArgs(lotteryPeriodStart, uid, uid, lotteryPeriodStart, uid, uid)
	}
	if !mysql {
		query.WithArgs(lotteryPeriodStart, uid)
	}
	query.WillReturnRows(sqlmock.NewRows([]string{"user_id", "misses"}).AddRow(uid, misses))
}

func expectWebState(m sqlmock.Sqlmock, cfg LotteryConfig, used, misses int64, recharge string, mysql bool) {
	raw, _ := json.Marshal(cfg)
	m.ExpectQuery("SELECT value FROM settings").WithArgs(lotteryConfigKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
	expectLotteryRecharge(m, 42, recharge)
	m.ExpectQuery(`SELECT COUNT\(\*\) FROM qqc_lottery_draws`).WithArgs(int64(42), lotteryPeriodStart).WillReturnRows(sqlmock.NewRows([]string{"used"}).AddRow(used))
	m.ExpectQuery(`SELECT COALESCE\(SUM\(chances\)`).WithArgs(int64(42), lotteryPeriodStart).WillReturnRows(sqlmock.NewRows([]string{"bonus"}).AddRow(0))
	if used > 0 {
		rows := lotteryUsageRows()
		for i := int64(0); i < used; i++ {
			rows.AddRow(42, -1, `{"chance_source":"recharge"}`, false)
		}
		query := m.ExpectQuery("SELECT user_id,chance_delta,config_snapshot,legacy_credit_only FROM")
		if mysql {
			query.WithArgs(lotteryPeriodStart, int64(42), int64(42), lotteryPeriodStart, lotteryPeriodStart, int64(42), int64(42))
		} else {
			query.WithArgs(lotteryPeriodStart, int64(42))
		}
		query.WillReturnRows(rows)
	}
	if cfg.GuaranteeEnabled && used > 0 {
		expectLotteryStreaks(m, mysql, 42, misses)
	}
}

func TestWebLotterySettlementBothDialects(t *testing.T) {
	for _, mysql := range []bool{false, true} {
		for _, guaranteed := range []bool{false, true} {
			name := map[bool]string{false: "postgres", true: "mysql"}[mysql] + map[bool]string{false: "/zero", true: "/guaranteed"}[guaranteed]
			t.Run(name, func(t *testing.T) {
				db, m, err := sqlmock.New()
				require.NoError(t, err)
				defer db.Close()
				s := New(db, nil, false, nil)
				s.db.mysql = mysql
				cfg := defaultLotteryConfig()
				cfg.Enabled = true
				cfg.Prizes = []LotteryPrize{{Name: "Thanks", Amount: 0, ProbabilityBPS: 10000}}
				cfg.GuaranteeEnabled = guaranteed
				cfg.GuaranteeEvery = 2
				used := int64(0)
				if guaranteed {
					used = 1
				}
				expectWebStart(m, mysql)
				m.ExpectQuery("SELECT result_text FROM qqc_lottery_draws").WithArgs("web:lottery:42:"+webRequestID, int64(42)).WillReturnError(sql.ErrNoRows)
				expectWebState(m, cfg, used, used, "30", mysql)
				if mysql {
					m.ExpectExec("INSERT INTO qqc_lottery_draws").WithArgs(sqlmock.AnyArg(), "website", "", "", int64(42), sqlmock.AnyArg(), sqlmock.AnyArg(), lotterySourceSnapshot("recharge"), float64(30), int64(3), int64(2)-used, sqlmock.AnyArg(), "").WillReturnResult(sqlmock.NewResult(7, 1))
				} else {
					m.ExpectQuery("INSERT INTO qqc_lottery_draws").WithArgs(sqlmock.AnyArg(), "website", "", "", int64(42), sqlmock.AnyArg(), sqlmock.AnyArg(), lotterySourceSnapshot("recharge"), float64(30), int64(3), int64(2)-used, sqlmock.AnyArg(), "").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
				}
				amount := float64(0)
				if guaranteed {
					amount = 1
				}
				m.ExpectExec("INSERT INTO qqc_rewards").WithArgs("lottery:7", "website", "", "", int64(42), amount, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(8, 1))
				if mysql {
					expectLotteryCouponRule(m)
				}
				if guaranteed {
					m.ExpectExec("UPDATE users SET balance").WithArgs(amount, int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
					m.ExpectExec("INSERT INTO redeem_codes").WillReturnResult(sqlmock.NewResult(9, 1))
				}
				m.ExpectCommit()
				out, err := s.UserLotterySpin(context.Background(), 42, webRequestID)
				require.NoError(t, err)
				require.Equal(t, guaranteed, out.IsGuaranteed)
				require.Equal(t, amount, out.Prize.Amount)
				require.EqualValues(t, 2-used, out.Remaining)
				require.Equal(t, out.Prizes[out.PrizeIndex], out.Prize)
				require.NoError(t, m.ExpectationsWereMet())
			})
		}
	}
}

func TestWebLotteryUsesConsecutiveMissesInsteadOfTotalDraws(t *testing.T) {
	for _, mysql := range []bool{false, true} {
		db, m, err := sqlmock.New()
		require.NoError(t, err)
		s := New(db, nil, false, nil)
		s.db.mysql = mysql
		cfg := defaultLotteryConfig()
		cfg.Enabled, cfg.GuaranteeEnabled, cfg.GuaranteeEvery = true, true, 10
		cfg.Prizes = []LotteryPrize{{Name: "普通奖励", Amount: 2, ProbabilityBPS: 10000}}
		expectWebStart(m, mysql)
		m.ExpectQuery("SELECT result_text").WillReturnError(sql.ErrNoRows)
		// 已抽9次，但上一抽刚中奖。下一抽仍走普通奖池。
		expectWebState(m, cfg, 9, 0, "100", mysql)
		args := []driver.Value{sqlmock.AnyArg(), "website", "", "", int64(42), "普通奖励", float64(2), lotterySourceSnapshot("recharge"), float64(100), int64(10), int64(0), sqlmock.AnyArg(), ""}
		if mysql {
			m.ExpectExec("INSERT INTO qqc_lottery_draws").WithArgs(args...).WillReturnResult(sqlmock.NewResult(20, 1))
		}
		if !mysql {
			m.ExpectQuery("INSERT INTO qqc_lottery_draws").WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(20))
		}
		m.ExpectExec("INSERT INTO qqc_rewards").WillReturnResult(sqlmock.NewResult(21, 1))
		if mysql {
			expectLotteryCouponRule(m)
		}
		m.ExpectExec("UPDATE users SET balance").WithArgs(float64(2), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectExec("INSERT INTO redeem_codes").WillReturnResult(sqlmock.NewResult(22, 1))
		m.ExpectCommit()
		out, err := s.UserLotterySpin(context.Background(), 42, webRequestID)
		require.NoError(t, err)
		require.False(t, out.IsGuaranteed)
		require.Equal(t, float64(2), out.Prize.Amount)
		require.NoError(t, m.ExpectationsWereMet())
		_ = db.Close()
	}
}

func TestLotteryBatchPersistsActivityThenRechargeSources(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	m.ExpectBegin()
	raw, err := db.Begin()
	require.NoError(t, err)
	tx := &transaction{raw: raw}
	defer tx.Rollback()
	for i, source := range []string{"activity", "activity", "recharge"} {
		m.ExpectQuery("INSERT INTO qqc_lottery_draws").WithArgs(sqlmock.AnyArg(), "qq", "member", "group", int64(42), "Thanks", float64(0), lotterySourceSnapshot(source), float64(10), int64(3), int64(2-i), "result", "").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(i + 1))
		m.ExpectExec("INSERT INTO qqc_rewards").WillReturnResult(sqlmock.NewResult(int64(i+1), 1))
	}
	draw := lotteryOutcome{prize: LotteryPrize{Name: "Thanks"}}
	state := LotteryState{RechargeTotal: 10, Earned: 3, Remaining: 3, BonusRemaining: 2, RechargeRemaining: 1}
	require.NoError(t, settleLotteryDraws(context.Background(), tx, Config{AppID: "qq"}, Job{MemberID: "member", GroupID: "group"}, 42, defaultLotteryConfig(), state, []lotteryOutcome{draw, draw, draw}, "request", "result"))
	m.ExpectCommit()
	require.NoError(t, tx.Commit())
	require.NoError(t, m.ExpectationsWereMet())
}

func TestWebLotteryRetryReplaysWithoutNewDebit(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s := New(db, nil, false, nil)
	expectWebStart(m, false)
	saved := UserLotterySpin{RequestID: webRequestID, Prize: LotteryPrize{Name: "Saved", Amount: 1}, Remaining: 0, TokenBonus: &LotteryTokenBonus{UsageTokens: 1000000, BonusBPS: 500}}
	raw, _ := json.Marshal(saved)
	m.ExpectQuery("SELECT result_text FROM qqc_lottery_draws").WithArgs("web:lottery:42:"+webRequestID, int64(42)).WillReturnRows(sqlmock.NewRows([]string{"result_text"}).AddRow(string(raw)))
	m.ExpectCommit()
	out, err := s.UserLotterySpin(context.Background(), 42, webRequestID)
	require.NoError(t, err)
	saved.Draws = []SiteLotteryDraw{{Name: "Saved"}}
	require.Equal(t, saved, out)
	require.NoError(t, m.ExpectationsWereMet())
}

func TestWebLotteryLastStockAndExhaustedSliceBothDialects(t *testing.T) {
	for _, mysql := range []bool{false, true} {
		for _, allocated := range []int64{0, 1} {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			s := New(db, nil, false, nil)
			s.db.mysql = mysql
			limit := int64(1)
			cfg := defaultLotteryConfig()
			cfg.Enabled = true
			cfg.Prizes = []LotteryPrize{{ID: "limited", Name: "Last", Amount: 2, ProbabilityBPS: 10000, StockLimit: &limit}}
			expectWebStart(mock, mysql)
			mock.ExpectQuery("SELECT result_text").WillReturnError(sql.ErrNoRows)
			expectWebState(mock, cfg, 0, 0, "30", mysql)
			mock.ExpectQuery("SELECT COUNT").WithArgs("limited").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(allocated))
			amount, name, prizeID := float64(2), "Last", "limited"
			if allocated == 1 {
				amount, name, prizeID = 0, "谢谢参与", ""
			}
			args := []driver.Value{sqlmock.AnyArg(), "website", "", "", int64(42), name, amount, sqlmock.AnyArg(), float64(30), int64(3), int64(2), sqlmock.AnyArg(), prizeID}
			if mysql {
				mock.ExpectExec("INSERT INTO qqc_lottery_draws").WithArgs(args...).WillReturnResult(sqlmock.NewResult(7, 1))
			} else {
				mock.ExpectQuery("INSERT INTO qqc_lottery_draws").WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
			}
			mock.ExpectExec("INSERT INTO qqc_rewards").WithArgs("lottery:7", "website", "", "", int64(42), amount, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(8, 1))
			if mysql {
				expectLotteryCouponRule(mock)
			}
			if amount > 0 {
				mock.ExpectExec("UPDATE users").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO redeem_codes").WillReturnResult(sqlmock.NewResult(9, 1))
			}
			mock.ExpectCommit()
			out, err := s.UserLotterySpin(context.Background(), 42, webRequestID)
			require.NoError(t, err)
			require.Equal(t, name, out.Prize.Name)
			require.Equal(t, amount, out.Prize.Amount)
			require.Equal(t, out.Prize, out.Prizes[out.PrizeIndex])
			require.EqualValues(t, 2, out.Remaining)
			require.NoError(t, mock.ExpectationsWereMet())
			_ = db.Close()
		}
	}
}

func TestWebLotteryRejectsWithoutSpending(t *testing.T) {
	for _, closed := range []bool{true, false} {
		db, m, err := sqlmock.New()
		require.NoError(t, err)
		s := New(db, nil, false, nil)
		expectWebStart(m, false)
		m.ExpectQuery("SELECT result_text FROM qqc_lottery_draws").WillReturnError(sql.ErrNoRows)
		cfg := defaultLotteryConfig()
		cfg.Enabled = !closed
		if closed {
			raw, _ := json.Marshal(cfg)
			m.ExpectQuery("SELECT value FROM settings").WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(string(raw)))
		} else {
			expectWebState(m, cfg, 1, 0, "10", false)
		}
		m.ExpectRollback()
		_, err = s.UserLotterySpin(context.Background(), 42, webRequestID)
		if closed {
			require.ErrorIs(t, err, ErrLotteryClosed)
		} else {
			require.ErrorIs(t, err, ErrLotteryNoChances)
		}
		require.NoError(t, m.ExpectationsWereMet())
		db.Close()
	}
}

func TestWebLotteryRollsBackWhenRewardWriteFails(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s := New(db, nil, false, nil)
	expectWebStart(m, false)
	m.ExpectQuery("SELECT result_text FROM qqc_lottery_draws").WillReturnError(sql.ErrNoRows)
	cfg := defaultLotteryConfig()
	cfg.Enabled = true
	expectWebState(m, cfg, 0, 0, "10", false)
	m.ExpectQuery("INSERT INTO qqc_lottery_draws").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	m.ExpectExec("INSERT INTO qqc_rewards").WillReturnError(errors.New("write failed"))
	m.ExpectRollback()
	_, err = s.UserLotterySpin(context.Background(), 42, webRequestID)
	require.ErrorContains(t, err, "write failed")
	require.NoError(t, m.ExpectationsWereMet())
}

func TestWebLotteryRejectsInvalidIdentityAndRequest(t *testing.T) {
	s := New(nil, nil, false, nil)
	for _, id := range []string{"", "../x", "123", "1234567890123456:other"} {
		_, err := s.UserLotterySpin(context.Background(), 42, id)
		require.ErrorIs(t, err, ErrLotteryRequest)
	}
	_, err := s.UserLotterySpin(context.Background(), 0, webRequestID)
	require.ErrorIs(t, err, ErrLotteryRequest)
}

func expectLotteryCouponRule(m sqlmock.Sqlmock) {
	m.ExpectQuery("SELECT template_id,valid_days FROM qq_coupon_rules").WithArgs("lottery").WillReturnError(sql.ErrNoRows)
}

func TestWebLotteryBatchGuaranteeAndReplay(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s := New(db, nil, false, nil)
	s.db.mysql = true
	cfg := defaultLotteryConfig()
	cfg.Enabled, cfg.GuaranteeEnabled, cfg.GuaranteeEvery = true, true, 2
	cfg.Prizes = []LotteryPrize{{Name: "未中奖", ProbabilityBPS: 10000}}
	expectWebStart(m, true)
	m.ExpectQuery("SELECT result_text").WillReturnError(sql.ErrNoRows)
	expectWebState(m, cfg, 0, 0, "30", true)
	for i := range 3 {
		m.ExpectExec("INSERT INTO qqc_lottery_draws").WillReturnResult(sqlmock.NewResult(int64(i+1), 1))
		m.ExpectExec("INSERT INTO qqc_rewards").WillReturnResult(sqlmock.NewResult(int64(i+1), 1))
		expectLotteryCouponRule(m)
		if i == 1 {
			m.ExpectExec("UPDATE users SET balance").WithArgs(float64(1), int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("INSERT INTO redeem_codes").WillReturnResult(sqlmock.NewResult(1, 1))
		}
	}
	m.ExpectCommit()
	out, err := s.SpinActivityLottery(context.Background(), 42, webRequestID, 3)
	require.NoError(t, err)
	require.Zero(t, out.Remaining)
	require.Equal(t, []SiteLotteryDraw{{Name: "未中奖"}, {Name: "保底奖励", IsGuaranteed: true}, {Name: "未中奖"}}, out.Draws)
	saved, err := json.Marshal(out)
	require.NoError(t, err)
	for _, count := range []int{3, 1} {
		expectWebStart(m, true)
		m.ExpectQuery("SELECT result_text").WithArgs("web:lottery:42:"+webRequestID, int64(42)).WillReturnRows(sqlmock.NewRows([]string{"result_text"}).AddRow(string(saved)))
		if count == 3 {
			m.ExpectCommit()
		}
		if count == 1 {
			m.ExpectRollback()
		}
		replay, err := s.SpinActivityLottery(context.Background(), 42, webRequestID, count)
		if count == 3 {
			require.NoError(t, err)
			require.Equal(t, out, replay)
			continue
		}
		require.ErrorIs(t, err, ErrLotteryRequest)
	}
	require.NoError(t, m.ExpectationsWereMet())
}
