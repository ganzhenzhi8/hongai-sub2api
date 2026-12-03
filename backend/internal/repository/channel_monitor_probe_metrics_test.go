package repository

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestMonitorProbeMetricsHistoryAtomic(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	r := &channelMonitorRepository{db: db}
	now := time.Now()
	first := int64(100)
	row := &service.ChannelMonitorHistoryRow{MonitorID: 32, Model: "m", Status: "operational", CheckedAt: now, ProbeMetrics: &service.MonitorProbeMetrics{FirstTokenMS: &first}}
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO channel_monitor_histories").WithArgs(int64(32), "m", "operational", nil, nil, "", now, nil, `{"first_token_ms":100}`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	require.NoError(t, r.InsertHistoryBatch(context.Background(), []*service.ChannelMonitorHistoryRow{row}))
	require.NoError(t, mock.ExpectationsWereMet())
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO channel_monitor_histories").WillReturnError(errors.New("storage error"))
	mock.ExpectRollback()
	require.Error(t, r.InsertHistoryBatch(context.Background(), []*service.ChannelMonitorHistoryRow{row}))
	require.NoError(t, mock.ExpectationsWereMet())
}
