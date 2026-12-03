package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const usageArchiveBatchSize = 1000

const usageArchiveColumns = `id,user_id,api_key_id,account_id,model,requested_model,
upstream_model,upstream_model_mismatch,group_id,input_tokens,output_tokens,
cache_creation_tokens,cache_read_tokens,total_cost,actual_cost,account_rate_multiplier,
billing_type,request_type,stream,openai_ws_mode,duration_ms,first_token_ms,image_count,
image_output_tokens,inbound_endpoint,upstream_endpoint,billing_mode,account_stats_cost,
native_compaction_v2,created_at`

func (r *dashboardAggregationRepository) cleanupArchivedUsageLogs(ctx context.Context, cutoff time.Time) (resultErr error) {
	db, ok := r.sql.(*sql.DB)
	if !ok {
		return errors.New("archive retention requires a database connection")
	}
	started := time.Now()
	cutoff = service.GroupUsageTodayStart(cutoff)
	var archived int64
	defer func() { recordUsageRetentionHeartbeat(db, started, cutoff, archived, resultErr) }()
	for batch := 0; batch < 100; batch++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Since(started) >= 20*time.Second {
			return service.ErrUsageRetentionPending
		}
		moved, err := r.archiveUsageRetentionBatch(ctx, db, cutoff)
		if err != nil {
			return err
		}
		archived += moved
		if moved < usageArchiveBatchSize {
			var pending bool
			if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM public.usage_logs WHERE created_at < $1)`, cutoff).Scan(&pending); err != nil {
				return err
			}
			if !pending {
				return nil
			}
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return service.ErrUsageRetentionPending
}

func (r *dashboardAggregationRepository) archiveUsageRetentionBatch(ctx context.Context, db *sql.DB, cutoff time.Time) (int64, error) {
	batchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tx, err := db.BeginTx(batchCtx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(batchCtx, `SET LOCAL lock_timeout='100ms'; SET LOCAL statement_timeout='2500ms'`); err != nil {
		return 0, err
	}
	var oldest time.Time
	err = tx.QueryRowContext(batchCtx, `SELECT created_at FROM public.usage_logs
WHERE created_at < $1 ORDER BY created_at,id LIMIT 1`, cutoff).Scan(&oldest)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	localOldest := oldest.In(timezone.Location())
	month := time.Date(localOldest.Year(), localOldest.Month(), 1, 0, 0, 0, 0, localOldest.Location())
	partition := "public.usage_analytics_archive_" + month.Format("200601")
	var exists bool
	if err := tx.QueryRowContext(batchCtx, `SELECT to_regclass($1) IS NOT NULL`, partition).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		statement := fmt.Sprintf(`CREATE TABLE %s PARTITION OF public.usage_analytics_archive
FOR VALUES FROM (%s) TO (%s)`, partition, pq.QuoteLiteral(month.Format(time.RFC3339)), pq.QuoteLiteral(month.AddDate(0, 1, 0).Format(time.RFC3339)))
		if _, err := tx.ExecContext(batchCtx, statement); err != nil {
			return 0, err
		}
	}
	var boundary time.Time
	if err := tx.QueryRowContext(batchCtx, `SELECT archived_before FROM public.usage_history_state WHERE id=1 FOR UPDATE NOWAIT`).Scan(&boundary); err != nil {
		return 0, err
	}
	var ready bool
	if err := tx.QueryRowContext(batchCtx, `SELECT history_cursor=history_max AND NOT invalidated
FROM public.customer_usage_rollup_control WHERE id FOR UPDATE NOWAIT`).Scan(&ready); err != nil {
		return 0, err
	}
	if !ready {
		return 0, errors.New("archive retention waits for customer usage reconciliation")
	}
	if err := tx.QueryRowContext(batchCtx, `SELECT closed_before >= $1::date AND building_until IS NULL
FROM public.usage_group_rollup_state WHERE id=1 AND timezone_name=$2 FOR SHARE NOWAIT`,
		service.GroupUsageDate(cutoff), service.GroupUsageTimezoneName()).Scan(&ready); err != nil {
		return 0, err
	}
	if !ready {
		return 0, errors.New("archive retention waits for group usage reconciliation")
	}
	rows, err := tx.QueryContext(batchCtx, `SELECT id,created_at FROM public.usage_logs
WHERE created_at < $1 AND created_at < $2 ORDER BY created_at,id LIMIT $3 FOR UPDATE NOWAIT`,
		cutoff, month.AddDate(0, 1, 0), usageArchiveBatchSize)
	if err != nil {
		return 0, err
	}
	var ids []int64
	var latestArchived time.Time
	for rows.Next() {
		var identifier int64
		var createdAt time.Time
		if err := rows.Scan(&identifier, &createdAt); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, identifier)
		latestArchived = createdAt
	}
	rowsErr := rows.Err()
	closeErr := rows.Close()
	if err := errors.Join(rowsErr, closeErr); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var blocked bool
	if err := tx.QueryRowContext(batchCtx, `SELECT
EXISTS(SELECT 1 FROM public.billing_usage_entries WHERE usage_log_id=ANY($1)) OR
EXISTS(SELECT 1 FROM public.customer_usage_rollup_pending WHERE id=ANY($1)) OR
EXISTS(SELECT 1 FROM public.usage_logs u WHERE u.id=ANY($1) AND u.actual_cost>0
 AND NOT EXISTS(SELECT 1 FROM public.usage_billing_dedup d WHERE d.request_id=u.request_id AND d.api_key_id=u.api_key_id)
 AND NOT EXISTS(SELECT 1 FROM public.usage_billing_dedup_archive d WHERE d.request_id=u.request_id AND d.api_key_id=u.api_key_id))`, pq.Array(ids)).Scan(&blocked); err != nil {
		return 0, err
	}
	if blocked {
		return 0, errors.New("archive retention batch has billing references, pending usage, or missing billing dedup")
	}
	statement := `INSERT INTO public.usage_analytics_archive (` + usageArchiveColumns + `)
SELECT ` + usageArchiveColumns + ` FROM public.usage_analytics_live WHERE id=ANY($1)`
	result, err := tx.ExecContext(batchCtx, statement, pq.Array(ids))
	if err != nil {
		return 0, err
	}
	copied, err := result.RowsAffected()
	if err != nil || copied != int64(len(ids)) {
		return 0, fmt.Errorf("archive retention copy count mismatch: copied=%d expected=%d: %w", copied, len(ids), err)
	}
	if _, err := tx.ExecContext(batchCtx, `INSERT INTO public.usage_archive_request_keys(request_id,api_key_id,id,created_at)
SELECT request_id,api_key_id,id,created_at FROM public.usage_logs WHERE id=ANY($1) AND request_id IS NOT NULL`, pq.Array(ids)); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(batchCtx, `SELECT set_config('hongai.usage_archive_move','1',true)`); err != nil {
		return 0, err
	}
	result, err = tx.ExecContext(batchCtx, `DELETE FROM public.usage_logs WHERE id=ANY($1)`, pq.Array(ids))
	if err != nil {
		return 0, err
	}
	deleted, err := result.RowsAffected()
	if err != nil || deleted != copied {
		return 0, fmt.Errorf("archive retention delete count mismatch: deleted=%d copied=%d: %w", deleted, copied, err)
	}
	if _, err := tx.ExecContext(batchCtx, `UPDATE public.usage_history_state
SET archived_before=GREATEST(archived_before,$1) WHERE id=1`, latestArchived.Add(time.Microsecond)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

func recordUsageRetentionHeartbeat(db *sql.DB, started, cutoff time.Time, archived int64, runErr error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var successAt, errorAt any
	message := ""
	pending := errors.Is(runErr, service.ErrUsageRetentionPending)
	if runErr == nil || pending {
		successAt = time.Now()
	} else {
		errorAt = time.Now()
		message = runErr.Error()
		if len(message) > 1500 {
			message = message[:1500]
		}
	}
	result := fmt.Sprintf("archived_rows=%d backlog_pending=%t cutoff=%s", archived, pending, cutoff.Format(time.RFC3339))
	_, _ = db.ExecContext(ctx, `INSERT INTO public.ops_job_heartbeats
(job_name,last_run_at,last_success_at,last_error_at,last_error,last_duration_ms,last_result,updated_at)
VALUES('usage_retention',$1,$2,$3,$4,$5,$6,now()) ON CONFLICT(job_name) DO UPDATE SET
last_run_at=excluded.last_run_at,last_success_at=COALESCE(excluded.last_success_at,ops_job_heartbeats.last_success_at),
last_error_at=excluded.last_error_at,last_error=excluded.last_error,last_duration_ms=excluded.last_duration_ms,
last_result=excluded.last_result,updated_at=now()`, started, successAt, errorAt, strings.TrimSpace(message), time.Since(started).Milliseconds(), result)
}
