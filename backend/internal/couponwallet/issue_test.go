package couponwallet

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestIssueWalletDuplicateRollsBackCopy(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	now := time.Now()
	duplicate := errors.New("duplicate wallet event")
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO coupons.*w.coupon_id IS NULL").WithArgs(sqlmock.AnyArg(), now, now.AddDate(0, 0, 7), now, now, 11, 3, now, now).WillReturnResult(sqlmock.NewResult(41, 1))
	mock.ExpectExec("INSERT INTO coupon_wallet").WithArgs(41, 11, 3, "checkin", "grant", now).WillReturnError(duplicate)
	mock.ExpectRollback()
	tx, err := db.Begin()
	require.NoError(t, err)
	require.ErrorIs(t, Issue(context.Background(), tx, 11, 3, "checkin", "grant", 7, now), duplicate)
	require.NoError(t, tx.Rollback())
	require.NoError(t, mock.ExpectationsWereMet())
}
