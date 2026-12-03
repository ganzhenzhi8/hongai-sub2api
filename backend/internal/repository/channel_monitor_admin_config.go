package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"time"
)

const adminMonitorConfigKey = "hongai_admin_traffic_monitor_v2_config"

// This record is independent of the public singleton. No schema change or
// business-table migration is required; version checks prevent lost updates.
func (r *channelMonitorV2Repository) getAdminConfig(ctx context.Context) (*service.ChannelMonitorV2Config, error) {
	var raw string
	err := r.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=$1`, adminMonitorConfigKey).Scan(&raw)
	if err == sql.ErrNoRows {
		cfg := &service.ChannelMonitorV2Config{Version: 1, Enabled: true, RefreshIntervalSeconds: 60, GroupIDs: []int64{}, IgnoredErrorCategories: append([]string{}, service.DefaultChannelMonitorV2IgnoredErrorCategories...), HealthThresholds: service.DefaultChannelMonitorV2HealthThresholds()}
		for _, platform := range []string{"openai", "anthropic", "gemini", "grok", "kiro", "antigravity"} {
			cfg.Platforms = append(cfg.Platforms, service.ChannelMonitorV2PlatformConfig{Platform: platform, Enabled: true, Models: []string{}})
		}
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg service.ChannelMonitorV2Config
	if err = json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("decode admin monitor config: %w", err)
	}
	cfg.HealthThresholds = service.NormalizeChannelMonitorV2HealthThresholds(cfg.HealthThresholds)
	return &cfg, nil
}
func useAdminMonitorConfig(ctx context.Context) bool {
	return service.IsAdminMonitorScope(ctx)
}
func (r *channelMonitorV2Repository) updateAdminConfig(ctx context.Context, cfg service.ChannelMonitorV2Config, version int) (*service.ChannelMonitorV2Config, error) {
	cfg.Version = version + 1
	cfg.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	result, err := r.db.ExecContext(ctx, `INSERT INTO settings(key,value,updated_at)
 SELECT $1::varchar,$2::text,NOW() WHERE $3::integer=1 AND NOT EXISTS(SELECT 1 FROM settings WHERE key=$1::varchar)
 ON CONFLICT(key) DO NOTHING`, adminMonitorConfigKey, string(raw), version)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		result, err = r.db.ExecContext(ctx, `UPDATE settings SET value=$2,updated_at=NOW() WHERE key=$1 AND (value::jsonb->>'version')::int=$3`, adminMonitorConfigKey, string(raw), version)
		if err != nil {
			return nil, err
		}
		n, err = result.RowsAffected()
		if err != nil {
			return nil, err
		}
	}
	if n != 1 {
		return nil, service.ErrChannelMonitorV2ConfigConflict
	}
	return &cfg, nil
}
