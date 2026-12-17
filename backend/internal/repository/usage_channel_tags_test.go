package repository

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestUsageTagSnapshotsConfirmOnlyVisibleRows(t *testing.T) {
	for _, driver := range []string{dialect.MySQL, dialect.Postgres} {
		t.Run(driver, func(t *testing.T) {
			db, m, err := sqlmock.New()
			require.NoError(t, err)
			client := dbent.NewClient(dbent.Driver(entsql.OpenDB(driver, db)))
			defer client.Close()
			repo := newUsageLogRepositoryWithSQL(client, db)
			start := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
			b := service.UsageTagBackfill{ChannelTagID: 3, AccountIDs: []int64{7, 8}, Timezone: "UTC", Start: start, End: start.Add(24 * time.Hour)}
			expected := int64(2)
			for _, count := range []int64{3, 2} {
				m.ExpectBegin()
				m.ExpectQuery("SELECT id FROM account_channel_tags .* FOR SHARE").WithArgs(3).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(3))
				m.ExpectQuery("SELECT id FROM accounts .* ORDER BY id FOR UPDATE").WithArgs(7, 8).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7).AddRow(8))
				m.ExpectQuery("FROM usage_channel_tag_scopes").WithArgs(7, 8, b.End, b.Start).WillReturnRows(sqlmock.NewRows([]string{"overlap"}).AddRow(false))
				if driver == dialect.MySQL {
					m.ExpectExec("INSERT INTO usage_channel_tag_backfills").WithArgs(3, "[7,8]", b.Start, b.End, "UTC", 2, 42).WillReturnResult(sqlmock.NewResult(55, 1))
				}
				if driver == dialect.Postgres {
					m.ExpectQuery("INSERT INTO usage_channel_tag_backfills .* RETURNING id").WithArgs(3, "[7,8]", b.Start, b.End, "UTC", 2, 42).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(55))
				}
				m.ExpectExec("INSERT INTO usage_channel_tag_scopes").WithArgs(55, 7, 8).WillReturnResult(sqlmock.NewResult(0, 2))
				m.ExpectExec("INSERT INTO usage_channel_tag_members.*FROM usage_logs WHERE channel_tag_id IS NULL").WithArgs(55, b.Start, b.End, 7, 8).WillReturnResult(sqlmock.NewResult(0, count))
				m.ExpectQuery("FROM usage_logs JOIN usage_channel_tag_members").WithArgs(55).WillReturnRows(sqlmock.NewRows([]string{"requests", "actual", "account"}).AddRow(count, 0.2, 0.4))
				if count != expected {
					m.ExpectRollback()
				}
				if count == expected {
					m.ExpectCommit()
				}
				out, err := repo.BackfillUsageTags(context.Background(), b, 42, &expected)
				if count != expected {
					require.ErrorIs(t, err, service.ErrUsageTagPreviewChanged)
					require.Nil(t, out)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, service.UsageTagBackfillResult{ID: 55, Requests: 2, ActualCost: 0.2, AccountCost: 0.4}, *out)
			}
			require.NoError(t, m.ExpectationsWereMet())
		})
	}
}
