package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestEffectiveTagRatesPreservePersonalOverrides(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	r := &userGroupRateRepository{sql: db}
	columns := []string{"group_id", "rate_multiplier"}
	mock.ExpectQuery("FROM user_group_rate_multipliers .*rate_multiplier IS NOT NULL").WithArgs(7).WillReturnRows(sqlmock.NewRows(columns).AddRow(1, 1.1))
	mock.ExpectQuery("MIN.*FROM user_tag_members .*GROUP BY gr.group_id").WithArgs(7).WillReturnRows(sqlmock.NewRows(columns).AddRow(1, 0.8).AddRow(2, 0.6))
	rates, err := r.EffectiveRates(context.Background(), 7)
	require.NoError(t, err)
	require.Equal(t, map[int64]float64{1: 1.1, 2: 0.6}, rates)
	mock.ExpectQuery("SELECT COALESCE.*user_group_rate_multipliers.*SELECT MIN.*user_tag_members").WithArgs(7, 3, 7, 3).WillReturnRows(sqlmock.NewRows([]string{"rate"}).AddRow(nil))
	rate, err := r.GetByUserAndGroup(context.Background(), 7, 3)
	require.NoError(t, err)
	require.Nil(t, rate)
	mock.ExpectQuery("SELECT g.id, COALESCE.*personal.rate_multiplier.*MIN.*user_tag_members.*g.rate_multiplier").WithArgs(7, 7, 1, 2).WillReturnRows(sqlmock.NewRows(columns).AddRow(1, 1.1).AddRow(2, 0.6))
	frozen, err := r.RequestRates(context.Background(), 7, []int64{1, 2})
	require.NoError(t, err)
	require.Equal(t, rates, frozen)
	require.NoError(t, mock.ExpectationsWereMet())
}
