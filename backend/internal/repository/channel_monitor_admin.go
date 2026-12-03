package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const monitorDisplayOrderKey = "hongai_admin_monitor_display_order"

func (r *channelMonitorV2Repository) GetMonitorDisplayOrder(ctx context.Context) (*service.MonitorDisplayOrder, error) {
	value := &service.MonitorDisplayOrder{GroupIDs: []int64{}, MonitorIDs: []int64{}}
	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=$1", monitorDisplayOrderKey).Scan(&raw)
	if err == sql.ErrNoRows {
		return value, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(raw), value); err != nil {
		return nil, err
	}
	return value, nil
}
func (r *channelMonitorV2Repository) SaveMonitorDisplayOrder(ctx context.Context, value service.MonitorDisplayOrder) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at) VALUES($1,$2,NOW()) ON CONFLICT(key) DO UPDATE SET value=EXCLUDED.value,updated_at=NOW()`, monitorDisplayOrderKey, string(raw))
	return err
}
func (r *channelMonitorV2Repository) GetMonitorErrorEvents(ctx context.Context, start, end time.Time, groups []int64) (*service.MonitorErrorEvents, error) {
	scope := ""
	args := []any{start, end}
	if len(groups) > 0 {
		scope = " AND COALESCE(e.group_id,0)=ANY($3)"
		args = append(args, pq.Array(groups))
	}
	// Same final-request deduplication as V2 taxonomy; recovered retry attempts are not counted here.
	query := `SELECT COALESCE(e.group_id,0),COALESCE(g.name,''),COALESCE(e.account_id,0),COALESCE(a.name,''),
 COALESCE(NULLIF(e.requested_model,''),e.model,''),COALESCE(e.error_type,''),COALESCE(e.error_owner,''),COALESCE(e.error_source,''),
 COALESCE(e.status_code,0),COALESCE(e.upstream_status_code,0),
 LEFT(COALESCE(NULLIF(e.upstream_error_message,''),NULLIF(e.error_message,''),NULLIF(e.upstream_error_detail,''),e.error_type,''),600),COUNT(*)
 FROM ops_error_logs e LEFT JOIN groups g ON g.id=e.group_id LEFT JOIN accounts a ON a.id=e.account_id
 WHERE e.created_at >= $1 AND e.created_at < $2 AND NOT e.is_count_tokens
 AND (COALESCE(e.status_code,0)>=400 OR e.error_type='cyber_policy')` + scope + `
 AND (NULLIF(e.request_id,'') IS NULL OR NOT EXISTS(SELECT 1 FROM ops_error_logs n WHERE n.request_id=e.request_id
 AND NOT n.is_count_tokens AND (COALESCE(n.status_code,0)>=400 OR n.error_type='cyber_policy') AND (n.created_at,n.id)>(e.created_at,e.id)))
 GROUP BY 1,2,3,4,5,6,7,8,9,10,11 ORDER BY COUNT(*) DESC LIMIT 20001`
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("monitor error events: %w", err)
	}
	defer rows.Close()
	result := &service.MonitorErrorEvents{Items: []service.MonitorErrorEvent{}, Start: start, End: end}
	for rows.Next() {
		var value service.MonitorErrorEvent
		var input service.ChannelMonitorV2ErrorInput
		if err = rows.Scan(&value.GroupID, &value.GroupName, &value.AccountID, &value.AccountName, &value.Model, &input.ErrorType, &input.ErrorOwner, &input.ErrorSource, &value.StatusCode, &value.UpstreamStatusCode, &value.Message, &value.Count); err != nil {
			return nil, err
		}
		if len(result.Items) == 20000 {
			result.Truncated = true
			break
		}
		input.StatusCode = value.StatusCode
		input.UpstreamStatusCode = value.UpstreamStatusCode
		input.Message = value.Message
		value.Category = service.ClassifyChannelMonitorV2Error(input)
		value.Message = sanitizeChannelMonitorV2ErrorDetail(value.Message)
		result.Items = append(result.Items, value)
	}
	return result, rows.Err()
}
