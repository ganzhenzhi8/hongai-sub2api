-- Additive only: no account/usage table rewrite and no history deletion.
CREATE TABLE IF NOT EXISTS hongai_local_monitor_probe_leases (
 account_id BIGINT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 model TEXT NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL,
 PRIMARY KEY(account_id,model)
);
