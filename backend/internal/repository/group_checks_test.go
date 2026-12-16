package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestGroupProbeClaimsOnlyLowTraffic(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := NewGroupCheckRepository(db)
	now := time.Now()
	for _, count := range []int{5, 4} {
		mock.ExpectBegin()
		mock.ExpectQuery("FROM account_model_checks").WithArgs(now, now).WillReturnRows(sqlmock.NewRows([]string{"group_id"}))
		mock.ExpectQuery("FROM group_probes").WithArgs(now, now).WillReturnRows(sqlmock.NewRows([]string{"group_id", "revision", "round_until", "model", "idle_window_minutes", "min_requests", "duration_minutes", "interval_seconds", "next_run"}).AddRow(4, 10, nil, "gpt-5", 10, 5, 2, 60, now))
		mock.ExpectQuery("FROM usage_logs .*effective_requested_model").WithArgs(4, now.Add(-10*time.Minute), "gpt-5", 5).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
		if count == 5 {
			mock.ExpectExec("UPDATE group_probes SET next_run").WithArgs(now.Add(time.Minute), 4).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		if count < 5 {
			mock.ExpectExec("UPDATE group_probes SET round_until").WithArgs(now.Add(2*time.Minute), 11, now.Add(2*time.Minute), 4).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		mock.ExpectCommit()
		job, err := repo.Claim(context.Background(), now)
		require.NoError(t, err)
		require.NotNil(t, job)
		if count == 5 {
			require.Equal(t, "idle", job.Kind)
			continue
		}
		require.Equal(t, "probe", job.Kind)
		require.Equal(t, now.Add(time.Minute), job.Probe.NextRun)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestQualityBudgetAccountLimitRollsBackGlobalReservation(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	repo := NewGroupCheckRepository(db)
	mock.ExpectQuery("SELECT config FROM quality_budget_config").WillReturnRows(sqlmock.NewRows([]string{"config"}).AddRow(`{"budget_enabled":true,"daily_requests":50,"account_daily_requests":2}`))
	mock.ExpectBegin()
	for _, account := range []int64{0, 12} {
		mock.ExpectExec("INSERT INTO quality_budget_daily").WithArgs(sqlmock.AnyArg(), false, account).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("SELECT requests,tokens.*FOR UPDATE").WithArgs(sqlmock.AnyArg(), false, account).WillReturnRows(sqlmock.NewRows([]string{"requests", "tokens"}).AddRow(2, 5000))
		if account == 0 {
			mock.ExpectExec("UPDATE quality_budget_daily SET requests").WithArgs(32768, sqlmock.AnyArg(), false, 0).WillReturnResult(sqlmock.NewResult(0, 1))
		}
	}
	mock.ExpectRollback()
	_, err = repo.ReserveQuality(context.Background(), 12, false)
	require.ErrorIs(t, err, service.ErrQualityBudget)
	cost := 0.005
	res := service.QualityReservation{Day: "2026-12-15", AccountID: 12, Tokens: 32768, EstimatedUSD: &cost}
	mock.ExpectExec("UPDATE quality_budget_daily SET tokens=.*estimated_usd=.*unpriced_requests=").WithArgs(-31768, cost, false, res.Day, false, 12).WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, repo.SettleQuality(context.Background(), res, 1000))
	require.NoError(t, mock.ExpectationsWereMet())
}
