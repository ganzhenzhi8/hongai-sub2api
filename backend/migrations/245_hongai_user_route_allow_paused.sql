-- Dedicated rules opt in independently; existing rules retain ordinary gates.
ALTER TABLE hongai_user_upstream_routes
    ADD COLUMN IF NOT EXISTS allow_paused_accounts BOOLEAN NOT NULL DEFAULT FALSE;
