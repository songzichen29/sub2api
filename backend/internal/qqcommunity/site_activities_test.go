package qqcommunity

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestSiteActivityRewardDeliverySnapshots(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	m.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	at := time.Now()
	m.ExpectQuery("SELECT kind,SUM").WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"kind", "amount"}).AddRow("lottery", 0.1))
	m.ExpectQuery("WITH recent AS").WithArgs(int64(42), int64(42), int64(42), int64(42)).WillReturnRows(sqlmock.NewRows([]string{"kind", "name", "reward_type", "amount", "quantity", "prize_name", "claim_instructions", "status", "awarded_at"}).
		AddRow("growth", "成长奖励", "physical", 0, 1, "书", "联系管理员", "pending", at).
		AddRow("lottery", "礼金", "balance", 0.1, 0, "", "", "fulfilled", at))
	m.ExpectQuery("FROM coupon_wallet").WithArgs(at, at, int64(42)).WillReturnRows(sqlmock.NewRows([]string{"total", "available"}).AddRow(2, 1))
	m.ExpectQuery("FROM qq_coupon_rules").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(1))
	var out SiteActivities
	require.NoError(t, out.loadRewards(context.Background(), &transaction{raw: tx, mysql: true}, 42, at))
	require.Len(t, out.Rewards.Recent, 2)
	require.Equal(t, "pending", out.Rewards.Recent[0].Status)
	require.Contains(t, out.Rewards.Recent[0].Reward, "联系管理员")
	require.Equal(t, "抽奖 · 礼金", out.Rewards.Recent[1].Name)
	require.Equal(t, 0.1, out.Rewards.Total)
	require.Equal(t, 1, out.Rewards.CouponAvailable)
	m.ExpectRollback()
	require.NoError(t, tx.Rollback())
	require.NoError(t, m.ExpectationsWereMet())
}

func TestSiteActivityReportOnlyLoadsBudgetAndRewards(t *testing.T) {
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	s := Service{db: &database{raw: db, mysql: true}}
	m.ExpectQuery("SELECT value FROM settings").WithArgs(configKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"reward_budget_daily":3,"reward_alert_daily":2}`))
	m.ExpectQuery("SELECT COALESCE.*FROM qqc_reward_codes WHERE status='pending'.*FROM qqc_rewards WHERE amount>0").WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"amount", "pending"}).AddRow(2, 4))
	report, err := s.SiteActivityReport(context.Background())
	require.NoError(t, err)
	require.Equal(t, 3.0, *report.Budget)
	require.True(t, report.RewardAlert)
	require.Equal(t, 4, report.PendingRewards)
	require.NotEmpty(t, report.Version)
	require.NoError(t, m.ExpectationsWereMet())
}
