-- Additive only. No existing groups, account memberships, keys or balances change.
CREATE TABLE IF NOT EXISTS hongai_user_upstream_routes (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account_ids JSONB NOT NULL CHECK (
        jsonb_typeof(account_ids) = 'array'
        AND jsonb_array_length(account_ids) BETWEEN 1 AND 20
    ),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    revision BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,
    UNIQUE (group_id, user_id)
);
