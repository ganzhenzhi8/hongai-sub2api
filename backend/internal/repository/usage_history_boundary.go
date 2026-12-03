package repository

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"
)

func usageArchiveAnalyticsEnabled() bool {
	return os.Getenv("HONGAI_USAGE_ARCHIVE_ANALYTICS") == "1"
}

func analyticsUsageRelation(enabled bool) string {
	if enabled {
		return "public.usage_analytics_history"
	}
	return "usage_logs"
}

// Some aggregates contain history that predates even the restored archive.
// Freeze these buckets instead of rebuilding them from an incomplete source.
func readUsageArchiveBoundary(ctx context.Context, db sqlExecutor) (sql.NullTime, error) {
	var boundary sql.NullTime
	err := scanSingleRow(ctx, db, `SELECT archived_before FROM public.usage_history_state
WHERE id = 1 FOR SHARE`, nil, &boundary)
	return boundary, err
}

func requireLiveAggregationRange(start time.Time, boundary sql.NullTime) error {
	if boundary.Valid && start.Before(boundary.Time) {
		return fmt.Errorf("usage aggregation starts at %s, before the archived boundary %s", start.Format(time.RFC3339), boundary.Time.Format(time.RFC3339))
	}
	return nil
}
