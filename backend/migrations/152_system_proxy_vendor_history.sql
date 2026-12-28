-- The address owns the usage record. Changing ports, credentials or proxy rows
-- must not create new vendor slots. Do not link its lifetime to proxies.id.
CREATE TABLE IF NOT EXISTS system_proxy_ip_usage (
    ip_key TEXT PRIMARY KEY,
    used_vendors TEXT[] NOT NULL,
    used_count BIGINT NOT NULL,
    history_incomplete BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE OR REPLACE FUNCTION system_proxy_ip_key(raw_host TEXT)
RETURNS TEXT LANGUAGE plpgsql IMMUTABLE STRICT AS $$
DECLARE
    addr TEXT := lower(rtrim(btrim(raw_host, ' []'), '.'));
BEGIN
    IF addr LIKE '%:%' OR addr ~ '^[0-9]+(\.[0-9]+){3}$' THEN
        addr := host(addr::inet);
        IF addr LIKE '::ffff:%.%' THEN
            addr := substr(addr, 8);
        END IF;
    END IF;
    RETURN addr;
EXCEPTION WHEN invalid_text_representation THEN
    RETURN addr;
END;
$$;

-- Legacy counters can include released accounts whose vendor was never
-- recorded. Preserve those counts and avoid guessing which slots are free.
WITH per_proxy AS (
    SELECT p.id, system_proxy_ip_key(p.host) AS ip_key,
           greatest(p.used_account_count, count(a.id)) AS uses,
           p.used_account_count > count(a.id) AS incomplete
    FROM proxies p
    LEFT JOIN accounts a ON a.proxy_id = p.id
    WHERE p.name !~ '^供号#[0-9]+ · '
    GROUP BY p.id
), totals AS (
    SELECT ip_key, sum(uses) AS uses, bool_or(incomplete) AS incomplete
    FROM per_proxy GROUP BY ip_key HAVING sum(uses) > 0
), vendors AS (
    SELECT p.ip_key, array_agg(DISTINCT CASE lower(trim(a.platform))
        WHEN 'antigravity' THEN 'gemini'
        WHEN 'google' THEN 'gemini'
        WHEN 'gpt' THEN 'openai'
        WHEN 'claude' THEN 'anthropic'
        ELSE lower(trim(a.platform)) END) AS names
    FROM per_proxy p JOIN accounts a ON a.proxy_id = p.id
    GROUP BY p.ip_key
)
INSERT INTO system_proxy_ip_usage (ip_key, used_vendors, used_count, history_incomplete)
SELECT t.ip_key, coalesce(v.names, '{}'::text[]), t.uses, t.incomplete
FROM totals t LEFT JOIN vendors v ON v.ip_key = t.ip_key
ON CONFLICT (ip_key) DO NOTHING;
