-- Existing account and user limits are changed via the admin API so that
-- scheduler snapshots and API key authentication caches are refreshed.
ALTER TABLE accounts ALTER COLUMN concurrency SET DEFAULT 10000;
ALTER TABLE users ALTER COLUMN concurrency SET DEFAULT 10000;

-- Keep site overrides and the provider inheritance behavior from migration 153.
UPDATE settings SET value = '10000', updated_at = NOW()
WHERE value = '100' AND key IN (
    'default_concurrency',
    'auth_source_default_email_concurrency',
    'auth_source_default_linuxdo_concurrency',
    'auth_source_default_oidc_concurrency',
    'auth_source_default_wechat_concurrency',
    'auth_source_default_github_concurrency',
    'auth_source_default_google_concurrency'
);
