package qqcommunity

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestRewardBudgetTransactionAndBoundary(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM qqc_transaction_lock").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	ctx := context.Background()
	tx, err := (&database{raw: db, mysql: true}).BeginTx(ctx, nil)
	require.NoError(t, err)
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	c := Config{AppID: "123"}
	require.NoError(t, checkRewardBudget(ctx, tx, c, 1, now))
	cap := 0.30
	c.RewardBudgetDaily = &cap
	require.NoError(t, checkRewardBudget(ctx, tx, c, 0, now))
	start := now.In(checkinZone)
	for _, test := range []struct {
		amount float64
		want   error
	}{{0.10, nil}, {0.10000001, ErrRewardBudget}} {
		mock.ExpectExec("DO 0").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT COALESCE").WithArgs(c.AppID, start, start.Add(24*time.Hour)).WillReturnRows(sqlmock.NewRows([]string{"spent"}).AddRow("0.20000000"))
		require.ErrorIs(t, checkRewardBudget(ctx, tx, c, test.amount, now), test.want)
	}
	mock.ExpectRollback()
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRewardBudgetLimitsSectionAllowsExplicitZeroAndClearing(t *testing.T) {
	zero := 0.0
	draft := Config{RewardBudgetDaily: &zero}
	paused, err := mergeConfigSection(Config{}, draft, "limits")
	require.NoError(t, err)
	require.NotNil(t, paused.RewardBudgetDaily)
	require.Zero(t, *paused.RewardBudgetDaily)
	var oldClient Config
	require.NoError(t, json.Unmarshal([]byte(`{"daily_chat_limit":10}`), &oldClient))
	retained, err := mergeConfigSection(paused, oldClient, "limits")
	require.NoError(t, err)
	require.NotNil(t, retained.RewardBudgetDaily)
	require.Zero(t, *retained.RewardBudgetDaily)
	var unlimited Config
	require.NoError(t, json.Unmarshal([]byte(`{"reward_budget_daily":null}`), &unlimited))
	cleared, err := mergeConfigSection(retained, unlimited, "limits")
	require.NoError(t, err)
	require.Nil(t, cleared.RewardBudgetDaily)
}
