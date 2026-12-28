-- Only future inserts inherit these limits. Existing account and user quotas
-- are managed through the admin API so their caches are invalidated.
ALTER TABLE accounts ALTER COLUMN concurrency SET DEFAULT 100;
ALTER TABLE users ALTER COLUMN concurrency SET DEFAULT 100;

-- The old provider default (seeded by migration 110) means "inherit the site
-- limit". Keep that behavior with the new default and retain custom limits.
UPDATE settings SET value = '100', updated_at = NOW()
WHERE value = '5' AND key IN (
    'auth_source_default_email_concurrency',
    'auth_source_default_linuxdo_concurrency',
    'auth_source_default_oidc_concurrency',
    'auth_source_default_wechat_concurrency',
    'auth_source_default_github_concurrency',
    'auth_source_default_google_concurrency'
);
