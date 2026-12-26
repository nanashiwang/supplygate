-- Track cumulative valid account/key bindings per proxy so a system proxy stops
-- accepting new automatic assignments once used by 3 valid accounts/keys and
-- auto-disables once all active bound accounts are released.
ALTER TABLE proxies
    ADD COLUMN IF NOT EXISTS used_account_count BIGINT NOT NULL DEFAULT 0;

UPDATE proxies p
SET used_account_count = GREATEST(
    p.used_account_count,
    COALESCE((
        SELECT COUNT(*)
        FROM accounts a
        WHERE a.proxy_id = p.id
          AND a.deleted_at IS NULL
          AND a.status <> 'disabled'
          AND a.approval_status NOT IN ('returned', 'rejected')
    ), 0)
);
