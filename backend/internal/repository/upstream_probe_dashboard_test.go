package repository

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"regexp"
	"testing"
	"time"
)

func TestUpstreamProbeDashboardPrivateMetadataScope(t *testing.T) {
	for _, query := range []string{upstreamProbeSummarySQL, upstreamProbeErrorsSQL} {
		require.Contains(t, query, "m.extra_headers->>'"+service.ChannelMonitorAdminOnlyMetadataKey+"'='true'")
		require.NotContains(t, query, "m.admin_only")
	}
}

func TestUpstreamProbeDashboardLocalScanHasConstantTimeBounds(t *testing.T) {
	// Keep a constant lower bound in addition to the per-monitor bound_at join.
	// PostgreSQL cannot infer it through GREATEST for a materialized CTE, which
	// otherwise can scan the entire high-volume history before joining monitors.
	require.Contains(t, upstreamLocalSamplesCTE, "ul.created_at >= $1")
	require.Contains(t, upstreamLocalSamplesCTE, "e.created_at >= $1")
	require.Contains(t, upstreamLocalSamplesCTE, "ul.created_at<$2")
	require.Contains(t, upstreamLocalSamplesCTE, "e.created_at<$2")
}
func TestUpstreamProbeDashboardReadOnlySummary(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	r := &channelMonitorV2Repository{db: db}
	end := time.Now()
	start := end.Add(-time.Hour)
	mock.ExpectBegin()
	columns := []string{"id", "name", "provider", "model", "enabled", "bucket", "total", "success", "slow", "samples", "p50", "p90", "avg", "first", "first50", "first90", "speed", "cache"}
	mock.ExpectQuery(regexp.QuoteMeta(upstreamProbeSummarySQL)).WithArgs(start, end, "180 seconds").WillReturnRows(sqlmock.NewRows(columns).AddRow(1, "one", "openai", "m", true, nil, 3, 2, 1, 2, 1000, 2000, 1500, 200, 180, 220, 30, 0.5).AddRow(1, "one", "openai", "m", true, start, 3, 2, 1, 2, 1000, 2000, 1500, nil, nil, nil, nil, nil))
	mock.ExpectQuery(regexp.QuoteMeta(upstreamProbeErrorsSQL)).WithArgs(start, end, "180 seconds").WillReturnRows(sqlmock.NewRows([]string{"id", "model", "status", "message", "count", "bucket_start"}).AddRow(1, "m", "error", "invalid sk-secret-key", 1, start))
	mock.ExpectQuery(regexp.QuoteMeta(upstreamLocalSummarySQL)).WithArgs(start, end, "180 seconds").WillReturnRows(sqlmock.NewRows([]string{"id", "account_id", "name", "provider", "model", "enabled", "bucket", "total", "success", "samples", "p50", "p90", "avg", "first", "first50", "first90", "speed", "cache"}).AddRow(1, 77, "local", "openai", "m", true, nil, 100, 90, 90, 1000, 2000, 1500, 100, 90, 110, 50, 0.8))
	mock.ExpectQuery(regexp.QuoteMeta(upstreamLocalErrorsSQL)).WithArgs(start, end, "180 seconds").WillReturnRows(sqlmock.NewRows([]string{"id", "model", "message", "count", "bucket_start"}).AddRow(1, "m", "upstream failed", 10, start))
	mock.ExpectCommit()
	result, err := r.GetUpstreamProbeDashboard(context.Background(), start, end, 180)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.EqualValues(t, 3, result.Items[0].Metric.Total)
	require.Len(t, result.Items[0].Buckets, 1)
	require.Equal(t, 30.0, *result.Items[0].Metric.TokensPerSecond)
	require.Nil(t, result.Items[0].Buckets[0].FirstTokenAverage)
	require.NotContains(t, result.Errors[0].Message, "sk-secret")
	require.Len(t, result.LocalItems, 1)
	require.EqualValues(t, 100, result.LocalItems[0].Metric.Total)
	require.Equal(t, "real_usage", result.LocalItems[0].DataSource)
	require.EqualValues(t, 77, *result.LocalItems[0].AccountID)
	require.NoError(t, mock.ExpectationsWereMet())
}
