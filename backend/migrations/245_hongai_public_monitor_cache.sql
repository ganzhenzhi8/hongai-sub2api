-- Nullable, additive statistics fields. Old applications can keep reading and
-- writing these tables throughout a rolling deployment; business logs stay intact.
ALTER TABLE channel_monitor_v2_metrics_1m
    ADD COLUMN IF NOT EXISTS public_cache_read_tokens BIGINT,
    ADD COLUMN IF NOT EXISTS public_cache_input_tokens BIGINT;
ALTER TABLE channel_monitor_v2_metrics_rollup
    ADD COLUMN IF NOT EXISTS public_cache_read_tokens BIGINT,
    ADD COLUMN IF NOT EXISTS public_cache_input_tokens BIGINT;
ALTER TABLE channel_monitor_v2_user_metrics_1m
    ADD COLUMN IF NOT EXISTS public_cache_read_tokens BIGINT,
    ADD COLUMN IF NOT EXISTS public_cache_input_tokens BIGINT;
ALTER TABLE channel_monitor_v2_user_metrics_rollup
    ADD COLUMN IF NOT EXISTS public_cache_read_tokens BIGINT,
    ADD COLUMN IF NOT EXISTS public_cache_input_tokens BIGINT;
