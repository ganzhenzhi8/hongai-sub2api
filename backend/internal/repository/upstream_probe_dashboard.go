package repository

import (
	"context"
	"database/sql"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const upstreamProbeSummarySQL = `SELECT m.id,m.name,m.provider,models.model,m.enabled,
 date_bin($3::interval,h.checked_at,TIMESTAMPTZ '1970-01-01 00:00:00+00') AS bucket,
 COUNT(h.id),COUNT(h.id) FILTER(WHERE h.status IN ('operational','degraded')),
 COUNT(h.id) FILTER(WHERE h.status='degraded'),
 COUNT(h.latency_ms) FILTER(WHERE h.status IN ('operational','degraded')),
 percentile_cont(0.5) WITHIN GROUP(ORDER BY h.latency_ms) FILTER(WHERE h.status IN ('operational','degraded')),
 percentile_cont(0.9) WITHIN GROUP(ORDER BY h.latency_ms) FILTER(WHERE h.status IN ('operational','degraded')),
 AVG(h.latency_ms) FILTER(WHERE h.status IN ('operational','degraded')),
 AVG((h.probe_metrics->>'first_token_ms')::float8) FILTER(WHERE h.status IN ('operational','degraded')),
 percentile_cont(0.5) WITHIN GROUP(ORDER BY (h.probe_metrics->>'first_token_ms')::float8) FILTER(WHERE h.status IN ('operational','degraded')),
 percentile_cont(0.9) WITHIN GROUP(ORDER BY (h.probe_metrics->>'first_token_ms')::float8) FILTER(WHERE h.status IN ('operational','degraded')),
 SUM((h.probe_metrics->>'output_tokens')::float8) FILTER(WHERE h.status IN ('operational','degraded') AND (h.probe_metrics->>'tokens_per_second')::float8>0) /
 NULLIF(SUM((h.probe_metrics->>'output_tokens')::float8 / NULLIF((h.probe_metrics->>'tokens_per_second')::float8,0)) FILTER(WHERE h.status IN ('operational','degraded') AND (h.probe_metrics->>'tokens_per_second')::float8>0),0),
 SUM((h.probe_metrics->>'cached_tokens')::float8) FILTER(WHERE h.status IN ('operational','degraded') AND h.probe_metrics ? 'input_tokens') /
 NULLIF(SUM((h.probe_metrics->>'input_tokens')::float8) FILTER(WHERE h.status IN ('operational','degraded') AND h.probe_metrics ? 'cached_tokens'),0)
 FROM channel_monitors m CROSS JOIN LATERAL (SELECT m.primary_model AS model UNION SELECT jsonb_array_elements_text(m.extra_models)) models
 LEFT JOIN channel_monitor_histories h
 ON h.monitor_id=m.id AND h.model=models.model AND h.checked_at >= $1 AND h.checked_at < $2
 AND (m.extra_headers->>'sub2api:local_account' IS DISTINCT FROM 'true' OR h.checked_at>=(m.extra_headers->>'sub2api:bound_at')::timestamptz)
 WHERE m.extra_headers->>'sub2api:admin_only'='true' AND m.check_mode IN ('probe','quota_probe')
 GROUP BY GROUPING SETS ((m.id,m.name,m.provider,models.model,m.enabled,bucket),(m.id,m.name,m.provider,models.model,m.enabled))
 ORDER BY m.id,bucket NULLS FIRST`
const upstreamProbeErrorsSQL = `SELECT h.monitor_id,h.model,h.status,LEFT(h.message,500),COUNT(*),date_bin($3::interval,h.checked_at,TIMESTAMPTZ '1970-01-01 00:00:00+00')
 FROM channel_monitor_histories h JOIN channel_monitors m ON m.id=h.monitor_id
 WHERE h.checked_at >= $1 AND h.checked_at < $2 AND h.status IN ('failed','error') AND m.extra_headers->>'sub2api:admin_only'='true' AND m.check_mode IN ('probe','quota_probe')
 AND (h.model=m.primary_model OR m.extra_models ? h.model)
 AND (m.extra_headers->>'sub2api:local_account' IS DISTINCT FROM 'true' OR h.checked_at>=(m.extra_headers->>'sub2api:bound_at')::timestamptz)
 GROUP BY 1,2,3,4,6 ORDER BY COUNT(*) DESC LIMIT 1001`

var probeSecretPattern = regexp.MustCompile(`(?i)(bearer\s+[^\s,\"']+|sk-[a-z0-9_-]+)`)

func sanitizeProbeMessage(message string) string {
	message = probeSecretPattern.ReplaceAllString(strings.Join(strings.Fields(message), " "), "[redacted]")
	runes := []rune(message)
	if len(runes) > 240 {
		return string(runes[:240]) + "..."
	}
	return message
}
func (r *channelMonitorV2Repository) GetUpstreamProbeDashboard(ctx context.Context, start, end time.Time, seconds int) (*service.UpstreamProbeDashboard, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result := &service.UpstreamProbeDashboard{Start: start, End: end, BucketSeconds: seconds, Items: []service.UpstreamProbeRow{}, Errors: []service.UpstreamProbeError{}}
	rows, err := tx.QueryContext(ctx, upstreamProbeSummarySQL, start, end, strconv.Itoa(seconds)+" seconds")
	if err != nil {
		return nil, err
	}
	positions := map[string]int{}
	for rows.Next() {
		var item service.UpstreamProbeRow
		var bucket sql.NullTime
		var p50, p90, avg, first, first50, first90, speed, cache sql.NullFloat64
		metric := &item.Metric
		if err = rows.Scan(&item.ID, &item.Name, &item.Provider, &item.Model, &item.Enabled, &bucket, &metric.Total, &metric.Success, &metric.Slow, &metric.LatencySamples, &p50, &p90, &avg, &first, &first50, &first90, &speed, &cache); err != nil {
			rows.Close()
			return nil, err
		}
		if p50.Valid {
			metric.P50 = &p50.Float64
		}
		if p90.Valid {
			metric.P90 = &p90.Float64
		}
		if avg.Valid {
			metric.Average = &avg.Float64
		}
		if first.Valid {
			metric.FirstTokenAverage = &first.Float64
		}
		if first50.Valid {
			metric.FirstTokenP50 = &first50.Float64
		}
		if first90.Valid {
			metric.FirstTokenP90 = &first90.Float64
		}
		if speed.Valid {
			metric.TokensPerSecond = &speed.Float64
		}
		if cache.Valid {
			metric.CacheRate = &cache.Float64
		}
		item.DataSource = "probe"
		key := strconv.FormatInt(item.ID, 10) + ":" + item.Model
		index, ok := positions[key]
		if !ok {
			index = len(result.Items)
			positions[key] = index
			item.Buckets = []service.UpstreamProbeBucket{}
			result.Items = append(result.Items, item)
		}
		if bucket.Valid {
			result.Items[index].Buckets = append(result.Items[index].Buckets, service.UpstreamProbeBucket{Start: bucket.Time, UpstreamProbeMetric: *metric})
		} else {
			result.Items[index].Metric = *metric
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, upstreamProbeErrorsSQL, start, end, strconv.Itoa(seconds)+" seconds")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item service.UpstreamProbeError
		if err = rows.Scan(&item.MonitorID, &item.Model, &item.Status, &item.Message, &item.Count, &item.BucketStart); err != nil {
			rows.Close()
			return nil, err
		}
		if len(result.Errors) == 1000 {
			result.ErrorsTruncated = true
			break
		}
		item.Message = sanitizeProbeMessage(item.Message)
		result.Errors = append(result.Errors, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	localStart := start
	if end.Sub(localStart) > 24*time.Hour {
		localStart = end.Add(-24 * time.Hour)
	}
	result.LocalStart = localStart
	if err = loadUpstreamLocalDashboard(ctx, tx, result, localStart, end, seconds); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
