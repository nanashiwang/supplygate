//go:build unit

package repository

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountShouldClearProxy(t *testing.T) {
	require.True(t, accountShouldClearProxy(service.StatusDisabled, service.AccountApprovalStatusApproved))
	require.True(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusReturned))
	require.True(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusRejected))

	// Active, error, pending, or approved accounts keep their proxy binding.
	require.False(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusApproved))
	require.False(t, accountShouldClearProxy(service.StatusError, service.AccountApprovalStatusApproved))
	require.False(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusPending))
}

func TestRecordProxyBindingUsage(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectExec("UPDATE proxies p SET used_account_count = GREATEST\\(used_account_count \\+ \\$2").
		WithArgs(int64(7), int64(2)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, recordProxyBindingUsage(context.Background(), db, 7, 2))
	require.NoError(t, mock.ExpectationsWereMet())

	// Non-positive ID or delta is a no-op.
	require.NoError(t, recordProxyBindingUsage(context.Background(), db, 0, 1))
	require.NoError(t, recordProxyBindingUsage(context.Background(), db, 7, 0))
}

func TestRetireExhaustedSystemProxyIfIdle(t *testing.T) {
	ctx := context.Background()

	t.Run("disables active system proxy once lifetime uses reach 3 and no active bindings remain", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		mock.ExpectQuery("SELECT name, status, used_account_count FROM proxies").
			WithArgs(int64(10)).
			WillReturnRows(sqlmock.NewRows([]string{"name", "status", "used_account_count"}).
				AddRow("us-node-1", service.StatusActive, int64(3)))

		mock.ExpectExec("UPDATE proxies p\\s+SET status = \\$2").
			WithArgs(
				int64(10),
				service.StatusDisabled,
				service.StatusActive,
				service.MaxSystemProxyLifetimeUses,
				service.AccountApprovalStatusReturned,
				service.AccountApprovalStatusRejected,
			).
			WillReturnResult(sqlmock.NewResult(0, 1))

		require.NoError(t, retireExhaustedSystemProxyIfIdle(ctx, db, 10))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("skips system proxy below 3 lifetime uses", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		mock.ExpectQuery("SELECT name, status, used_account_count FROM proxies").
			WithArgs(int64(11)).
			WillReturnRows(sqlmock.NewRows([]string{"name", "status", "used_account_count"}).
				AddRow("us-node-2", service.StatusActive, int64(2)))

		require.NoError(t, retireExhaustedSystemProxyIfIdle(ctx, db, 11))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("never auto-disables supplier-scoped private proxies", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		mock.ExpectQuery("SELECT name, status, used_account_count FROM proxies").
			WithArgs(int64(12)).
			WillReturnRows(sqlmock.NewRows([]string{"name", "status", "used_account_count"}).
				AddRow("供号#42 · socks5://1.2.3.4:1080", service.StatusActive, int64(5)))

		require.NoError(t, retireExhaustedSystemProxyIfIdle(ctx, db, 12))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("skips already disabled proxies", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })

		mock.ExpectQuery("SELECT name, status, used_account_count FROM proxies").
			WithArgs(int64(13)).
			WillReturnRows(sqlmock.NewRows([]string{"name", "status", "used_account_count"}).
				AddRow("us-node-3", service.StatusDisabled, int64(3)))

		require.NoError(t, retireExhaustedSystemProxyIfIdle(ctx, db, 13))
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestQueryAccountProxyID(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	mock.ExpectQuery("SELECT proxy_id FROM accounts").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"proxy_id"}).AddRow(int64(9)))

	got, err := queryAccountProxyID(ctx, db, 5)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, int64(9), *got)

	mock.ExpectQuery("SELECT proxy_id FROM accounts").
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"proxy_id"}).AddRow(sql.NullInt64{}))

	gotNil, err := queryAccountProxyID(ctx, db, 6)
	require.NoError(t, err)
	require.Nil(t, gotNil)
	require.NoError(t, mock.ExpectationsWereMet())
}
