package repository

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestChannelMonitorV2AdminConfigIsolationAndCAS(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	r := &channelMonitorV2Repository{db: db}
	ctx := service.WithAdminMonitorScope(context.Background())
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(adminMonitorConfigKey).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"version":5,"enabled":true,"group_ids":[24],"ignored_error_categories":[]}`))
	cfg, err := r.GetConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, 5, cfg.Version)
	require.Equal(t, []int64{24}, cfg.GroupIDs)
	mock.ExpectExec("INSERT INTO settings").WithArgs(adminMonitorConfigKey, sqlmock.AnyArg(), 5).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE settings").WithArgs(adminMonitorConfigKey, sqlmock.AnyArg(), 5).WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := r.UpdateConfig(ctx, *cfg, 5)
	require.NoError(t, err)
	require.Equal(t, 6, updated.Version)
	mock.ExpectExec("INSERT INTO settings").WithArgs(adminMonitorConfigKey, sqlmock.AnyArg(), 5).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE settings").WithArgs(adminMonitorConfigKey, sqlmock.AnyArg(), 5).WillReturnResult(sqlmock.NewResult(0, 0))
	_, err = r.UpdateConfig(ctx, *cfg, 5)
	require.ErrorIs(t, err, service.ErrChannelMonitorV2ConfigConflict)
	require.NoError(t, mock.ExpectationsWereMet())
}
