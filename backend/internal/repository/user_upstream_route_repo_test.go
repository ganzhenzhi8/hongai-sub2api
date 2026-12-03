package repository

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestUserUpstreamRouteRepositoryList(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectQuery(`SELECT .*`).WithArgs(int64(24)).WillReturnRows(sqlmock.NewRows([]string{"id", "group_id", "user_id", "account_ids", "enabled", "revision", "updated_at", "email", "allow_paused_accounts"}).AddRow(4, 24, 7, `[9,10]`, true, 2, time.Now(), "user@example.invalid", true))
	rows, err := NewUserUpstreamRouteRepository(db).ListByGroup(context.Background(), 24)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, []int64{9, 10}, rows[0].AccountIDs)
	require.Equal(t, int64(2), rows[0].Revision)
	require.True(t, rows[0].AllowPausedAccounts)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUserUpstreamRouteRepositoryPersistsPausedOptIn(t *testing.T) {
	for _, allow := range []bool{false, true} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		now := time.Now()
		mock.ExpectQuery(`INSERT INTO hongai_user_upstream_routes`).WithArgs(int64(24), int64(7), `[9]`, true, allow).WillReturnRows(sqlmock.NewRows([]string{"id", "group_id", "user_id", "account_ids", "enabled", "revision", "updated_at", "allow_paused_accounts"}).AddRow(4, 24, 7, `[9]`, true, 1, now, allow))
		r, err := NewUserUpstreamRouteRepository(db).Put(context.Background(), &service.UserUpstreamRoute{GroupID: 24, UserID: 7, AccountIDs: []int64{9}, Enabled: true, AllowPausedAccounts: allow}, 0)
		require.NoError(t, err)
		require.Equal(t, allow, r.AllowPausedAccounts)
		mock.ExpectQuery(`UPDATE hongai_user_upstream_routes SET account_ids=`).WithArgs(int64(24), int64(7), `[9]`, true, int64(1), !allow).WillReturnRows(sqlmock.NewRows([]string{"id", "group_id", "user_id", "account_ids", "enabled", "revision", "updated_at", "allow_paused_accounts"}).AddRow(4, 24, 7, `[9]`, true, 2, now, !allow))
		r.AllowPausedAccounts = !allow
		updated, err := NewUserUpstreamRouteRepository(db).Put(context.Background(), r, 1)
		require.NoError(t, err)
		require.Equal(t, !allow, updated.AllowPausedAccounts)
		require.NoError(t, mock.ExpectationsWereMet())
		db.Close()
	}
}

func TestUserUpstreamRouteRepositoryCAS(t *testing.T) {
	for _, revision := range []int64{0, 3} {
		t.Run(map[int64]string{0: "create_conflict", 3: "stale_update"}[revision], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			pattern := `INSERT INTO hongai_user_upstream_routes`
			if revision > 0 {
				pattern = `UPDATE hongai_user_upstream_routes SET account_ids=`
			}
			mock.ExpectQuery(pattern).WillReturnRows(sqlmock.NewRows([]string{"id", "group_id", "user_id", "account_ids", "enabled", "revision", "updated_at", "allow_paused_accounts"}))
			_, err = NewUserUpstreamRouteRepository(db).Put(context.Background(), &service.UserUpstreamRoute{GroupID: 24, UserID: 7, AccountIDs: []int64{9}, Enabled: true}, revision)
			require.ErrorIs(t, err, service.ErrUserUpstreamRouteConflict)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestUserUpstreamRouteRepositoryDeleteCAS(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	mock.ExpectExec(`UPDATE hongai_user_upstream_routes SET deleted_at=NOW\(\),enabled=FALSE,revision=revision\+1`).WithArgs(int64(24), int64(7), int64(3)).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, NewUserUpstreamRouteRepository(db).Delete(context.Background(), 24, 7, 3))
	mock.ExpectExec(`UPDATE hongai_user_upstream_routes`).WithArgs(int64(24), int64(7), int64(3)).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, NewUserUpstreamRouteRepository(db).Delete(context.Background(), 24, 7, 3), service.ErrUserUpstreamRouteConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}
