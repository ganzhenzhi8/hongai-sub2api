package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

const customerUsageEnabled = `
SELECT 1 FROM customer_usage_rollup_control
WHERE id AND history_cursor = history_max AND NOT invalidated
  AND (read_all OR ($2::bigint = 0 AND $1::bigint = ANY(read_users)) OR ($2::bigint > 0 AND $2::bigint = ANY(read_keys)))
  AND NOT EXISTS (SELECT 1 FROM customer_usage_rollup_pending p WHERE p.queued_at < statement_timestamp() - interval '30 seconds')`

// Keep readiness and the rollup/detail boundary in the same repeatable-read
// snapshot. Rows still queued for aggregation are visible from usage_logs.
func (r *usageLogRepository) customerUsageSnapshot(ctx context.Context, userID, keyID int64) (context.Context, *sql.Tx, func(), bool) {
	if r.db == nil || (userID <= 0 && keyID <= 0) {
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 850*time.Millisecond)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		cancel()
		return nil, nil, nil, false
	}
	closeSnapshot := func() { _ = tx.Rollback(); cancel() }
	var on int
	if err := tx.QueryRowContext(ctx, customerUsageEnabled, userID, keyID).Scan(&on); err != nil {
		closeSnapshot()
		return nil, nil, nil, false
	}
	return ctx, tx, closeSnapshot, true
}

// The dimensions are internal SQL constants. An exclusive range uses whole
// buckets and reads raw rows for partial hours and for queued writes.
func (r *usageLogRepository) customerUsageSource(dimension string, rangeLimited, requireOwner bool) string {
	rangeRollup, rangeRaw, pendingRange := "", "", ""
	if rangeLimited {
		rangeRollup = " AND bucket >= $4 AND bucket < $5"
		rangeRaw = " AND created_at >= $2 AND created_at < $3"
		pendingRange = " AND created_at >= $4 AND created_at < $5"
	}
	owners := ""
	if requireOwner {
		owners = " AND u.user_id = $6"
		rangeRollup += " AND h.user_id = $6"
	}
	summarized := `
SELECT h.bucket, h.account_id, h.group_id, h.model, h.requests, h.input_tokens, h.output_tokens,
       h.cache_creation_tokens, h.cache_read_tokens, h.total_cost, h.actual_cost, h.account_cost,
       h.duration_total, h.duration_count, h.paid_requests, h.paid_tokens, h.paid_cost
FROM customer_usage_rollup_hourly h WHERE h.` + dimension + ` = $1` + rangeRollup
	rawColumns := `
SELECT date_bin(interval '1 hour', u.created_at, timestamptz '2000-01-01 00:00:00+00'), u.account_id,
       COALESCE(u.group_id, 0), COALESCE(NULLIF(TRIM(u.requested_model), ''), u.model),
       1::bigint, u.input_tokens::bigint, u.output_tokens::bigint, u.cache_creation_tokens::bigint, u.cache_read_tokens::bigint,
       u.total_cost, u.actual_cost, COALESCE(u.account_stats_cost, u.total_cost) * COALESCE(u.account_rate_multiplier, 1),
       COALESCE(u.duration_ms, 0)::bigint, (u.duration_ms IS NOT NULL)::integer::bigint,
       (u.actual_cost > 0)::integer::bigint,
       CASE WHEN u.actual_cost > 0 THEN u.input_tokens::bigint + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens ELSE 0 END,
       CASE WHEN u.actual_cost > 0 THEN u.actual_cost ELSE 0 END `
	result := summarized + " UNION ALL " + rawColumns + `
FROM customer_usage_rollup_pending p
CROSS JOIN LATERAL (SELECT * FROM usage_logs WHERE id = p.id OFFSET 0) u
WHERE p.` + dimension + ` = $1` + pendingRange + owners
	if rangeLimited {
		for _, bounds := range []string{" AND u.created_at < $4", " AND u.created_at >= $5 AND u.created_at >= $4"} {
			result += " UNION ALL " + rawColumns + " FROM " + r.usageAnalyticsRelation() + " u WHERE u." + dimension + " = $1" + rangeRaw + bounds + owners
		}
	}
	return result
}

func customerUsageBounds(start, end time.Time) (time.Time, time.Time) {
	first := start.Truncate(time.Hour)
	if first.Before(start) {
		first = first.Add(time.Hour)
	}
	return first, end.Truncate(time.Hour)
}

func (r *usageLogRepository) getCustomerUsageDashboard(ctx context.Context, userID, keyID int64) (*UserDashboardStats, bool) {
	ctx, tx, closeSnapshot, ok := r.customerUsageSnapshot(ctx, userID, keyID)
	if !ok {
		return nil, false
	}
	defer closeSnapshot()
	id, dimension := keyID, "api_key_id"
	s := &UserDashboardStats{TotalAPIKeys: 1, ActiveAPIKeys: 1}
	if keyID == 0 {
		id, dimension = userID, "user_id"
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE status='active')
FROM api_keys WHERE user_id=$1 AND deleted_at IS NULL`, id).Scan(&s.TotalAPIKeys, &s.ActiveAPIKeys); err != nil {
			return nil, false
		}
	}
	today := timezone.Today()
	if !today.Equal(today.Truncate(time.Hour)) {
		return nil, false
	}
	query := `WITH u AS (` + r.customerUsageSource(dimension, false, false) + `)
SELECT COALESCE(SUM(requests),0), COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0),
       COALESCE(SUM(cache_creation_tokens),0), COALESCE(SUM(cache_read_tokens),0),
       COALESCE(SUM(total_cost),0), COALESCE(SUM(actual_cost),0),
       COALESCE(SUM(duration_total) / NULLIF(SUM(duration_count),0),0),
       COALESCE(SUM(requests) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(input_tokens) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(output_tokens) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(cache_creation_tokens) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(cache_read_tokens) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(total_cost) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(actual_cost) FILTER (WHERE bucket >= $2),0)
FROM u`
	if err := tx.QueryRowContext(ctx, query, id, today).Scan(
		&s.TotalRequests, &s.TotalInputTokens, &s.TotalOutputTokens, &s.TotalCacheCreationTokens,
		&s.TotalCacheReadTokens, &s.TotalCost, &s.TotalActualCost, &s.AverageDurationMs,
		&s.TodayRequests, &s.TodayInputTokens, &s.TodayOutputTokens, &s.TodayCacheCreationTokens,
		&s.TodayCacheReadTokens, &s.TodayCost, &s.TodayActualCost); err != nil {
		return nil, false
	}
	s.TotalTokens = s.TotalInputTokens + s.TotalOutputTokens + s.TotalCacheCreationTokens + s.TotalCacheReadTokens
	s.TodayTokens = s.TodayInputTokens + s.TodayOutputTokens + s.TodayCacheCreationTokens + s.TodayCacheReadTokens
	tokens := "input_tokens::bigint + output_tokens"
	if keyID > 0 {
		tokens += " + cache_creation_tokens + cache_read_tokens"
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(`+tokens+`),0)
FROM usage_logs WHERE `+dimension+`=$1 AND created_at >= $2`, id, time.Now().Add(-5*time.Minute)).Scan(&s.Rpm, &s.Tpm); err != nil {
		return nil, false
	}
	s.Rpm, s.Tpm = s.Rpm/5, s.Tpm/5
	if keyID > 0 {
		return s, true
	}
	rows, err := tx.QueryContext(ctx, `WITH u AS (`+r.customerUsageSource(dimension, false, false)+`), platform_usage AS (
    SELECT `+usageLogEffectivePlatformExpr+` AS platform, u.*
    FROM u LEFT JOIN groups g ON g.id=u.group_id LEFT JOIN accounts a ON a.id=u.account_id WHERE u.paid_requests > 0
)
SELECT platform, SUM(paid_requests), SUM(paid_tokens), SUM(paid_cost),
       COALESCE(SUM(paid_requests) FILTER (WHERE bucket >= $2),0),
       COALESCE(SUM(paid_tokens) FILTER (WHERE bucket >= $2),0), COALESCE(SUM(paid_cost) FILTER (WHERE bucket >= $2),0)
FROM platform_usage WHERE platform <> '' GROUP BY platform ORDER BY SUM(paid_cost) DESC`, id, today)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	for rows.Next() {
		var p PlatformDashboardStats
		if err := rows.Scan(&p.Platform, &p.TotalRequests, &p.TotalTokens, &p.TotalActualCost,
			&p.TodayRequests, &p.TodayTokens, &p.TodayActualCost); err != nil {
			return nil, false
		}
		s.ByPlatform = append(s.ByPlatform, p)
	}
	return s, rows.Err() == nil
}

func (r *usageLogRepository) getCustomerUsageDaily(ctx context.Context, userID, keyID int64, start, end time.Time) ([]TrendDataPoint, bool) {
	ctx, tx, closeSnapshot, ok := r.customerUsageSnapshot(ctx, userID, keyID)
	if !ok {
		return nil, false
	}
	defer closeSnapshot()
	// Existing TO_CHAR uses the database session zone. In a zone whose
	// midnight can split a UTC hour, retain the exact-row query.
	var zone string
	if err := tx.QueryRowContext(ctx, "SHOW TimeZone").Scan(&zone); err != nil || (zone != "Asia/Shanghai" && zone != "UTC") {
		return nil, false
	}
	first, last := customerUsageBounds(start, end)
	// The original method filters both user and key. Keep both predicates in
	// the aggregates, queued data and the partial hour reads.
	source := r.customerUsageSource("api_key_id", true, true)
	rows, err := tx.QueryContext(ctx, `WITH u AS (`+source+`)
SELECT TO_CHAR(bucket,'YYYY-MM-DD') AS day, SUM(requests), SUM(input_tokens), SUM(output_tokens),
       SUM(cache_creation_tokens), SUM(cache_read_tokens), SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens),
       SUM(total_cost), SUM(actual_cost)
FROM u GROUP BY day ORDER BY day ASC`, keyID, start, end, first, last, userID)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	result, err := scanTrendRows(rows)
	return result, err == nil
}

func (r *usageLogRepository) getCustomerUsageModels(ctx context.Context, keyID int64, start, end time.Time) ([]ModelStat, bool) {
	ctx, tx, closeSnapshot, ok := r.customerUsageSnapshot(ctx, 0, keyID)
	if !ok {
		return nil, false
	}
	defer closeSnapshot()
	first, last := customerUsageBounds(start, end)
	rows, err := tx.QueryContext(ctx, `WITH u AS (`+r.customerUsageSource("api_key_id", true, false)+`)
SELECT model, SUM(requests), SUM(input_tokens), SUM(output_tokens), SUM(cache_creation_tokens), SUM(cache_read_tokens),
       SUM(input_tokens + output_tokens + cache_creation_tokens + cache_read_tokens) AS total_tokens,
       SUM(total_cost), SUM(actual_cost), SUM(account_cost)
FROM u GROUP BY model ORDER BY total_tokens DESC`, keyID, start, end, first, last)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	result, err := scanModelStatsRows(rows)
	return result, err == nil
}
