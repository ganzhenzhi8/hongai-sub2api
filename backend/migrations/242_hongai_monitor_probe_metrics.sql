ALTER TABLE channel_monitor_histories
    ADD COLUMN IF NOT EXISTS probe_metrics JSONB;
