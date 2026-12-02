package repository

import (
	"context"
	"fmt"
	"regexp"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestAccountUpstreamErrorCounts_SQLDialects(t *testing.T) {
	for _, databaseDialect := range []string{dialect.MySQL, dialect.Postgres} {
		t.Run(databaseDialect, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(databaseDialect, db)))
			t.Cleanup(func() { _ = client.Close() })
			repo := newUsageLogRepositoryWithSQL(client, db)
			start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			end := start.Add(24 * time.Hour)

			batchWhere := "account_id IN ($1,$2) AND created_at >= $3"
			dailyWhere := "account_id = $1 AND created_at >= $2 AND created_at < $3"
			dateExpr := "TO_CHAR(created_at, 'YYYY-MM-DD')"
			if databaseDialect == dialect.MySQL {
				batchWhere = "account_id IN (?,?) AND created_at >= ?"
				dailyWhere = "account_id = ? AND created_at >= ? AND created_at < ?"
				dateExpr = "DATE_FORMAT(created_at, '%Y-%m-%d')"
			}
			mock.ExpectQuery(regexp.QuoteMeta(fmt.Sprintf(`
				SELECT account_id, COUNT(*) FROM ops_error_logs
				WHERE %s AND error_owner = 'provider' AND NOT is_business_limited
				GROUP BY account_id`, batchWhere))).
				WithArgs(int64(7), int64(8), start).
				WillReturnRows(sqlmock.NewRows([]string{"account_id", "count"}).AddRow(7, 3))

			counts, err := repo.GetAccountUpstreamErrorCountsBatch(context.Background(), []int64{7, 8}, start)
			require.NoError(t, err)
			require.Equal(t, map[int64]int64{7: 3, 8: 0}, counts)

			mock.ExpectQuery(regexp.QuoteMeta(fmt.Sprintf(`
				SELECT %s as date, COUNT(*) FROM ops_error_logs
				WHERE %s AND error_owner = 'provider' AND NOT is_business_limited
				GROUP BY date`, dateExpr, dailyWhere))).
				WithArgs(int64(7), start, end).
				WillReturnRows(sqlmock.NewRows([]string{"date", "count"}).AddRow("2026-12-01", 3))

			daily, err := repo.GetAccountDailyUpstreamErrorCounts(context.Background(), 7, start, end)
			require.NoError(t, err)
			require.Equal(t, map[string]int64{"2026-12-01": 3}, daily)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
