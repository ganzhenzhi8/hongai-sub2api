package repository

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// The fixture is populated with a verified archive and the current rollup
// triggers. This test records the impact of an unguarded retention delete.
func TestUsageRetentionRehearsal(t *testing.T) {
	dsn := os.Getenv("USAGE_RETENTION_REHEARSAL_DSN")
	if dsn == "" {
		t.Skip("no disposable retention fixture")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var dbName string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_database()").Scan(&dbName))
	require.Equal(t, "hongai_retention_rehearsal", dbName)
	require.NoError(t, timezone.Init("Asia/Shanghai"))

	var userID, keyID int64
	var first time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT user_id, api_key_id, created_at
FROM usage_logs WHERE actual_cost > 0 AND group_id IS NOT NULL ORDER BY created_at LIMIT 1`).Scan(&userID, &keyID, &first))
	start := first.Add(-time.Second)
	end := first.Add(32*time.Minute + time.Second)
	repo := newUsageLogRepositoryWithSQL(nil, db)
	legacy := newUsageLogRepositoryWithSQL(nil, db)
	legacy.db = nil

	wantKey, err := legacy.GetAPIKeyDashboardStats(ctx, keyID)
	require.NoError(t, err)
	wantPartial, err := legacy.GetModelStatsWithFilters(ctx, start, end, 0, keyID, 0, 0, nil, nil, nil)
	require.NoError(t, err)
	require.NotEmpty(t, wantPartial)
	wantBatch, err := repo.GetBatchAPIKeyUsageStats(ctx, []int64{keyID}, start, end)
	require.NoError(t, err)
	require.Positive(t, wantBatch[keyID].TotalActualCost)
	filter := UsageLogFilters{UserID: userID, APIKeyID: keyID, StartTime: &start, EndTime: &end, Model: wantPartial[0].Model, ModelFilterSource: usagestats.ModelSourceRequested}
	wantFiltered, err := legacy.GetStatsWithFilters(ctx, filter)
	require.NoError(t, err)
	require.Positive(t, wantFiltered.TotalRequests)
	fastKey, ok := repo.getCustomerUsageDashboard(ctx, userID, keyID)
	require.True(t, ok)
	require.Equal(t, wantKey, fastKey)
	fastPartial, ok := repo.getCustomerUsageModels(ctx, keyID, start, end)
	require.True(t, ok)
	require.ElementsMatch(t, wantPartial, fastPartial)

	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `CREATE TEMP TABLE verified_usage_archive ON COMMIT DROP AS TABLE public.usage_logs;
ALTER TABLE verified_usage_archive ADD PRIMARY KEY (id)`)
	require.NoError(t, err)
	var partitionSQL string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT format(
'CREATE TABLE usage_analytics_archive_sample PARTITION OF usage_analytics_archive FOR VALUES FROM (%L) TO (%L)',
$1::timestamptz, $2::timestamptz)`, start, end).Scan(&partitionSQL))
	_, err = tx.ExecContext(ctx, partitionSQL)
	require.NoError(t, err)
	withArchive := newUsageLogRepositoryWithSQL(nil, tx)
	withArchive.archiveAnalytics = true
	beforeDelete, err := withArchive.GetBatchAPIKeyUsageStats(ctx, []int64{keyID}, start, end)
	require.NoError(t, err)
	require.Equal(t, wantBatch, beforeDelete)
	// A recent-only query should prune the archived partition during planning.
	var recentPlan string
	require.NoError(t, tx.QueryRowContext(ctx, `EXPLAIN (FORMAT JSON) SELECT count(*)
FROM public.usage_analytics_history WHERE created_at >= $1 AND created_at < $2`,
		end, end.Add(time.Hour)).Scan(&recentPlan))
	require.NotContains(t, recentPlan, `"Relation Name": "usage_analytics_archive_sample"`)
	var oldPlan string
	require.NoError(t, tx.QueryRowContext(ctx, `EXPLAIN (FORMAT JSON) SELECT count(*)
FROM public.usage_analytics_history WHERE created_at >= $1 AND created_at < $2`,
		start, end).Scan(&oldPlan))
	require.Contains(t, oldPlan, `"Relation Name": "usage_analytics_archive_sample"`)
	var closedBefore time.Time
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT closed_before FROM usage_group_rollup_state WHERE id=1").Scan(&closedBefore))
	const moveSQL = `SELECT moved, last_id FROM public.rehearse_usage_archive_batch($1, $2, $3, $4, 200)`
	cutoff := time.Now().Add(-169 * time.Hour)
	var rowsMoved int
	var cursor int64
	var firstID int64
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT min(id) FROM usage_logs WHERE created_at >= $1 AND created_at < $2`, start, end).Scan(&firstID))
	for _, blocked := range []struct{ setup, message string }{
		{`INSERT INTO billing_usage_entries VALUES ($1)`, "a billing row references this batch"},
		{`UPDATE verified_usage_archive SET actual_cost = actual_cost + 1 WHERE id = $1`, "current rows differ from the restored snapshot"},
	} {
		_, err = tx.ExecContext(ctx, "SAVEPOINT blocked_move")
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, blocked.setup, firstID)
		require.NoError(t, err)
		err = tx.QueryRowContext(ctx, moveSQL, start, end, cutoff, cursor).Scan(&rowsMoved, &cursor)
		require.ErrorContains(t, err, blocked.message)
		_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT blocked_move; RELEASE SAVEPOINT blocked_move")
		require.NoError(t, err)
	}
	_, err = tx.ExecContext(ctx, "SAVEPOINT ordinary_delete")
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, "DELETE FROM usage_logs WHERE created_at >= $1 AND created_at < $2", start, end)
	require.NoError(t, err)
	var invalidated bool
	var newClose time.Time
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT invalidated FROM customer_usage_rollup_control WHERE id").Scan(&invalidated))
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT closed_before FROM usage_group_rollup_state WHERE id=1").Scan(&newClose))
	require.True(t, invalidated, "ordinary deletes must invalidate customer rollups")
	require.True(t, newClose.Before(closedBefore), "ordinary deletes must rewind the group rollup")
	_, err = tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT ordinary_delete; RELEASE SAVEPOINT ordinary_delete")
	require.NoError(t, err)

	require.NoError(t, tx.QueryRowContext(ctx, moveSQL, start, end, cutoff, cursor).Scan(&rowsMoved, &cursor))
	require.Positive(t, rowsMoved)
	for rowsMoved > 0 {
		require.NoError(t, tx.QueryRowContext(ctx, moveSQL, start, end, cutoff, cursor).Scan(&rowsMoved, &cursor))
	}
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT invalidated FROM customer_usage_rollup_control WHERE id").Scan(&invalidated))
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT closed_before FROM usage_group_rollup_state WHERE id=1").Scan(&newClose))
	require.False(t, invalidated, "verified archive moves must preserve customer rollups")
	require.Equal(t, closedBefore, newClose, "verified archive moves must preserve group rollups")
	var boundary time.Time
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT archived_before FROM usage_history_state WHERE id=1").Scan(&boundary))
	require.True(t, boundary.After(start) && !boundary.After(end))
	var archivedRequest service.UsageLog
	var archiveID int64
	var archivedAt time.Time
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT k.request_id,k.api_key_id,k.id,k.created_at,h.user_id,h.account_id,h.model
FROM public.usage_archive_request_keys k JOIN public.usage_analytics_history h USING (id,created_at)
WHERE h.actual_cost > 0 LIMIT 1`).Scan(&archivedRequest.RequestID, &archivedRequest.APIKeyID,
		&archiveID, &archivedAt, &archivedRequest.UserID, &archivedRequest.AccountID, &archivedRequest.Model))
	// The archive fixture preserves explicit row IDs and has no production sequence.
	_, err = tx.ExecContext(ctx, `ALTER TABLE public.usage_logs ALTER COLUMN id SET DEFAULT 1000000001`)
	require.NoError(t, err)
	inserted, err := withArchive.createSingle(ctx, tx, &archivedRequest)
	require.NoError(t, err)
	require.False(t, inserted)
	require.Equal(t, archiveID, archivedRequest.ID)
	require.True(t, archivedAt.Equal(archivedRequest.CreatedAt))
	inside := newUsageLogRepositoryWithSQL(nil, tx)
	gotKey, err := inside.GetAPIKeyDashboardStats(ctx, keyID)
	require.NoError(t, err)
	require.Less(t, gotKey.TotalRequests, wantKey.TotalRequests)
	gotPartial, err := inside.GetModelStatsWithFilters(ctx, start, end, 0, keyID, 0, 0, nil, nil, nil)
	require.NoError(t, err)
	require.Empty(t, gotPartial)
	gotBatch, err := inside.GetBatchAPIKeyUsageStats(ctx, []int64{keyID}, start, end)
	require.NoError(t, err)
	require.Zero(t, gotBatch[keyID].TotalActualCost)
	archivedKey, err := withArchive.GetAPIKeyDashboardStats(ctx, keyID)
	require.NoError(t, err)
	require.Equal(t, wantKey, archivedKey)
	archivedPartial, err := withArchive.GetModelStatsWithFilters(ctx, start, end, 0, keyID, 0, 0, nil, nil, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, wantPartial, archivedPartial)
	archivedBatch, err := withArchive.GetBatchAPIKeyUsageStats(ctx, []int64{keyID}, start, end)
	require.NoError(t, err)
	require.Equal(t, wantBatch, archivedBatch)
	archivedFiltered, err := withArchive.GetStatsWithFilters(ctx, filter)
	require.NoError(t, err)
	require.Equal(t, wantFiltered, archivedFiltered)
	trendQuery := `WITH u AS (` + withArchive.customerUsageSource("api_key_id", true, false) + `)
SELECT COALESCE(SUM(requests),0), COALESCE(SUM(actual_cost),0) FROM u`
	firstHour, lastHour := customerUsageBounds(start, end)
	var requests int64
	var cost float64
	require.NoError(t, tx.QueryRowContext(ctx, trendQuery, keyID, start, end, firstHour, lastHour).Scan(&requests, &cost))
	var wantRequests int64
	for _, m := range wantPartial {
		wantRequests += m.Requests
	}
	require.Equal(t, wantRequests, requests)
	require.InDelta(t, wantBatch[keyID].TotalActualCost, cost, 0.0000000001)
	require.NoError(t, tx.Rollback())
	keyAfterRollback, err := repo.GetAPIKeyDashboardStats(ctx, keyID)
	require.NoError(t, err)
	require.Equal(t, wantKey, keyAfterRollback)
}

func TestUsageHistoryBoundaryPreventsOldBucketRebuild(t *testing.T) {
	dsn := os.Getenv("USAGE_RETENTION_REHEARSAL_DSN")
	if dsn == "" {
		t.Skip("no disposable retention fixture")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var dbName string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_database()").Scan(&dbName))
	require.Equal(t, "hongai_retention_rehearsal", dbName)
	require.NoError(t, timezone.Init("Asia/Shanghai"))
	_, err = db.ExecContext(ctx, `UPDATE public.usage_history_state SET archived_before = now() - interval '8 days' WHERE id = 1`)
	require.NoError(t, err)
	t.Cleanup(func() {
		// The short-lived fixture is discarded by the rehearsal runner.
		_, _ = db.ExecContext(context.Background(), `UPDATE public.usage_history_state SET archived_before = NULL WHERE id = 1`)
	})

	start := time.Now().Add(-8*24*time.Hour + time.Minute)
	end := start.Add(5 * time.Minute)
	stats := newDashboardAggregationRepositoryWithSQL(db)
	stats.archiveAnalytics = true
	require.ErrorContains(t, stats.AggregateRange(ctx, start, end), "before the archived boundary")
	require.ErrorContains(t, stats.RecomputeRange(ctx, start, end), "before the archived boundary")
	monitor := &channelMonitorV2Repository{db: db, archiveAnalytics: true}
	require.ErrorContains(t, monitor.RecomputeRange(ctx, start, end), "before the archived boundary")
	var pausedUntil time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT closed_before FROM usage_group_rollup_state WHERE id=1`).Scan(&pausedUntil))
	require.Equal(t, time.Now().In(timezone.Location()).Format(time.DateOnly), pausedUntil.Format(time.DateOnly))
}
