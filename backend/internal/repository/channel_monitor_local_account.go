package repository

import (
	"context"
	"database/sql"
	"time"
)

func (r *channelMonitorRepository) HasRecentMonitorUsage(ctx context.Context, id int64, model string, since time.Time) (bool, error) {
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM usage_logs
 WHERE account_id=$1 AND created_at >= $3 AND COALESCE(NULLIF(requested_model,''),model)=$2
 UNION ALL SELECT 1 FROM ops_error_logs
 WHERE account_id=$1 AND created_at >= $3 AND COALESCE(NULLIF(requested_model,''),model)=$2 AND NOT is_count_tokens)`, id, model, since).Scan(&found)
	return found, err
}
func (r *channelMonitorRepository) ClaimLocalMonitorProbe(ctx context.Context, id int64, model string) (bool, error) {
	var selected int64
	err := r.db.QueryRowContext(ctx, `INSERT INTO hongai_local_monitor_probe_leases(account_id,model,expires_at)
 VALUES($1,$2,NOW()+INTERVAL '60 seconds') ON CONFLICT(account_id,model) DO UPDATE SET expires_at=EXCLUDED.expires_at
 WHERE hongai_local_monitor_probe_leases.expires_at<=NOW() RETURNING account_id`, id, model).Scan(&selected)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}
