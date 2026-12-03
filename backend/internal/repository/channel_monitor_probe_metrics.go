package repository

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Only measured admin probes use the additive JSON column; legacy writes stay on ent.
func (r *channelMonitorRepository) insertMeasuredProbeHistory(ctx context.Context, rows []*service.ChannelMonitorHistoryRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, row := range rows {
		var metrics, quota any
		if row.ProbeMetrics != nil {
			raw, e := json.Marshal(row.ProbeMetrics)
			if e != nil {
				return e
			}
			metrics = string(raw)
		}
		if row.Quota != nil {
			raw, e := json.Marshal(row.Quota)
			if e != nil {
				return e
			}
			quota = string(raw)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO channel_monitor_histories (monitor_id,model,status,latency_ms,ping_latency_ms,message,checked_at,quota,probe_metrics) VALUES($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb)`, row.MonitorID, row.Model, row.Status, row.LatencyMs, row.PingLatencyMs, row.Message, row.CheckedAt, quota, metrics)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
