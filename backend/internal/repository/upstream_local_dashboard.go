package repository

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Bounded by account and requested model before grouping. This is the stored
// request view, not the real-time attempt evidence used by dispatch rules.
const upstreamLocalSamplesCTE = `WITH monitors AS (
 SELECT m.id,m.account_id,a.name,m.provider,models.model,m.enabled,
 (m.extra_headers->>'sub2api:bound_at')::timestamptz AS bound_at
 FROM channel_monitors m JOIN accounts a ON a.id=m.account_id AND a.deleted_at IS NULL
 CROSS JOIN LATERAL (SELECT m.primary_model AS model UNION SELECT jsonb_array_elements_text(m.extra_models)) models
 WHERE m.extra_headers->>'sub2api:admin_only'='true' AND m.extra_headers->>'sub2api:local_account'='true'
), samples AS (
 SELECT m.id,m.account_id,m.name,m.provider,m.model,m.enabled,ul.created_at AS at,true AS success,
 ul.duration_ms::float8 AS latency,ul.first_token_ms::float8 AS first_token,
 ul.output_tokens::float8 AS output_tokens,(ul.input_tokens+ul.cache_creation_tokens+ul.cache_read_tokens)::float8 AS input_tokens,
 ul.cache_read_tokens::float8 AS cached_tokens,''::text AS message
 FROM monitors m JOIN usage_logs ul ON ul.account_id=m.account_id
 AND COALESCE(NULLIF(ul.requested_model,''),ul.model)=m.model
 AND ul.created_at >= $1 AND ul.created_at>=GREATEST($1,m.bound_at) AND ul.created_at<$2
 WHERE NOT EXISTS(SELECT 1 FROM ops_error_logs e WHERE e.request_id=ul.request_id AND NULLIF(ul.request_id,'') IS NOT NULL
 AND e.account_id=ul.account_id AND e.created_at>=GREATEST($1,m.bound_at) AND e.created_at<$2 AND COALESCE(e.status_code,0)>=400 AND NOT e.is_count_tokens)
 UNION ALL
 SELECT m.id,m.account_id,m.name,m.provider,m.model,m.enabled,e.created_at,false,NULL,NULL,NULL,NULL,NULL,
 LEFT(COALESCE(NULLIF(e.upstream_error_message,''),e.error_message,'未记录原因'),500)
 FROM monitors m JOIN ops_error_logs e ON e.account_id=m.account_id
 AND COALESCE(NULLIF(e.requested_model,''),e.model)=m.model
 AND e.created_at >= $1 AND e.created_at>=GREATEST($1,m.bound_at) AND e.created_at<$2
 WHERE NOT e.is_count_tokens AND (COALESCE(e.upstream_status_code,0)>=400 OR e.error_owner='provider')
 AND COALESCE(e.status_code,0)>=400
 AND NOT EXISTS(SELECT 1 FROM ops_error_logs newer WHERE NULLIF(e.request_id,'') IS NOT NULL AND newer.request_id=e.request_id
 AND newer.account_id=e.account_id AND (newer.created_at,newer.id)>(e.created_at,e.id) AND newer.created_at<$2 AND NOT newer.is_count_tokens)
) `
const upstreamLocalSummarySQL = upstreamLocalSamplesCTE + `SELECT m.id,m.account_id,m.name,m.provider,m.model,m.enabled,
 b.bucket,COALESCE(b.total,0),COALESCE(b.success,0),COALESCE(b.latency_samples,0),
 b.p50,b.p90,b.avg,b.first_avg,b.first_p50,b.first_p90,b.speed,b.cache
 FROM monitors m LEFT JOIN (SELECT id,model,
 date_bin($3::interval,at,TIMESTAMPTZ '1970-01-01 00:00:00+00') AS bucket,
 COUNT(*) AS total,COUNT(*) FILTER(WHERE success) AS success,COUNT(latency) FILTER(WHERE success) AS latency_samples,
 percentile_cont(0.5) WITHIN GROUP(ORDER BY latency) FILTER(WHERE success) AS p50,
 percentile_cont(0.9) WITHIN GROUP(ORDER BY latency) FILTER(WHERE success) AS p90,AVG(latency) FILTER(WHERE success) AS avg,
 AVG(first_token) FILTER(WHERE success) AS first_avg,percentile_cont(0.5) WITHIN GROUP(ORDER BY first_token) FILTER(WHERE success) AS first_p50,
 percentile_cont(0.9) WITHIN GROUP(ORDER BY first_token) FILTER(WHERE success) AS first_p90,
 SUM(output_tokens) FILTER(WHERE success AND latency>0)/NULLIF(SUM(latency) FILTER(WHERE success AND latency>0)/1000,0) AS speed,
 SUM(cached_tokens) FILTER(WHERE success)/NULLIF(SUM(input_tokens) FILTER(WHERE success),0) AS cache
 FROM samples GROUP BY GROUPING SETS((id,model,bucket),(id,model))) b ON b.id=m.id AND b.model=m.model
 ORDER BY m.id,m.model,b.bucket NULLS FIRST`
const upstreamLocalErrorsSQL = upstreamLocalSamplesCTE + `SELECT id,model,message,COUNT(*),date_bin($3::interval,at,TIMESTAMPTZ '1970-01-01 00:00:00+00') FROM samples WHERE NOT success GROUP BY 1,2,3,5 ORDER BY COUNT(*) DESC LIMIT 1001`

func loadUpstreamLocalDashboard(ctx context.Context, tx *sql.Tx, result *service.UpstreamProbeDashboard, start, end time.Time, seconds int) error {
	result.LocalItems = []service.UpstreamProbeRow{}
	result.LocalErrors = []service.UpstreamProbeError{}
	rows, err := tx.QueryContext(ctx, upstreamLocalSummarySQL, start, end, strconv.Itoa(seconds)+" seconds")
	if err != nil {
		return err
	}
	positions := map[string]int{}
	for rows.Next() {
		var row service.UpstreamProbeRow
		var account int64
		var bucket sql.NullTime
		var p50, p90, avg, first, first50, first90, speed, cache sql.NullFloat64
		m := &row.Metric
		if err = rows.Scan(&row.ID, &account, &row.Name, &row.Provider, &row.Model, &row.Enabled, &bucket, &m.Total, &m.Success, &m.LatencySamples, &p50, &p90, &avg, &first, &first50, &first90, &speed, &cache); err != nil {
			rows.Close()
			return err
		}
		row.AccountID = &account
		row.DataSource = "real_usage"
		if p50.Valid {
			m.P50 = &p50.Float64
		}
		if p90.Valid {
			m.P90 = &p90.Float64
		}
		if avg.Valid {
			m.Average = &avg.Float64
		}
		if first.Valid {
			m.FirstTokenAverage = &first.Float64
		}
		if first50.Valid {
			m.FirstTokenP50 = &first50.Float64
		}
		if first90.Valid {
			m.FirstTokenP90 = &first90.Float64
		}
		if speed.Valid {
			m.TokensPerSecond = &speed.Float64
		}
		if cache.Valid {
			m.CacheRate = &cache.Float64
		}
		key := strconv.FormatInt(row.ID, 10) + ":" + row.Model
		index, ok := positions[key]
		if !ok {
			index = len(result.LocalItems)
			positions[key] = index
			row.Buckets = []service.UpstreamProbeBucket{}
			result.LocalItems = append(result.LocalItems, row)
		}
		if bucket.Valid {
			result.LocalItems[index].Buckets = append(result.LocalItems[index].Buckets, service.UpstreamProbeBucket{Start: bucket.Time, UpstreamProbeMetric: *m})
		} else {
			result.LocalItems[index].Metric = *m
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, upstreamLocalErrorsSQL, start, end, strconv.Itoa(seconds)+" seconds")
	if err != nil {
		return err
	}
	for rows.Next() {
		var row service.UpstreamProbeError
		if err = rows.Scan(&row.MonitorID, &row.Model, &row.Message, &row.Count, &row.BucketStart); err != nil {
			rows.Close()
			return err
		}
		if len(result.LocalErrors) == 1000 {
			result.ErrorsTruncated = true
			break
		}
		row.Status = "error"
		row.Message = sanitizeProbeMessage(row.Message)
		result.LocalErrors = append(result.LocalErrors, row)
	}
	err = rows.Err()
	rows.Close()
	return err
}
