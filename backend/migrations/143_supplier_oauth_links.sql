-- Personal OAuth connections never participate in the shared account scheduler.
CREATE TABLE IF NOT EXISTS supplier_oauth_links (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    platform VARCHAR(16) NOT NULL CHECK (platform IN ('openai', 'anthropic')),
    mode VARCHAR(16) NOT NULL CHECK (mode IN ('identity', 'plan', 'organization')),
    status VARCHAR(16) NOT NULL CHECK (status IN ('identity','pending','approved','rejected','disconnected')),
    binding CHAR(64) NOT NULL,
    sealed TEXT NOT NULL DEFAULT '',
    reviewer_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    disconnected_at TIMESTAMPTZ,
    lease_id TEXT,
    lease_until TIMESTAMPTZ,
    requests BIGINT NOT NULL DEFAULT 0,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    last_used_at TIMESTAMPTZ,
    CHECK (mode='identity' OR (platform='anthropic') = (mode='organization')),
    CHECK ((status IN ('pending','approved')) = (sealed <> '')),
    CHECK (status <> 'identity' OR mode='identity'),
    CHECK (mode <> 'identity' OR status IN ('identity','disconnected'))
);
CREATE UNIQUE INDEX IF NOT EXISTS supplier_oauth_owner_active
    ON supplier_oauth_links(user_id,platform) WHERE status IN ('pending','approved','identity');
CREATE UNIQUE INDEX IF NOT EXISTS supplier_oauth_binding_active
    ON supplier_oauth_links(platform,binding) WHERE status IN ('pending','approved','identity');
CREATE INDEX IF NOT EXISTS supplier_oauth_review_idx ON supplier_oauth_links(status,id DESC);
CREATE INDEX IF NOT EXISTS supplier_oauth_history_idx ON supplier_oauth_links(user_id,id DESC);

-- Keep the same Claude customer profile across disconnections and re-linking.
CREATE TABLE IF NOT EXISTS supplier_claude_customers (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    profile_id TEXT,
    PRIMARY KEY(user_id,client_id),
    UNIQUE(client_id,profile_id)
);
