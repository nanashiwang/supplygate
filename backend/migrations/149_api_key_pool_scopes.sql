-- Bind gateway API keys directly to account pool scopes (platform + supply mode)
-- instead of legacy billing groups. NULL or empty array means all active pools.
ALTER TABLE api_keys
    ADD COLUMN IF NOT EXISTS pool_scopes JSONB;
