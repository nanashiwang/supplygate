-- A local account is independent of the editable profile name and any bound email.
ALTER TABLE users ADD COLUMN IF NOT EXISTS login_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_signup_source_check;
ALTER TABLE users ADD CONSTRAINT users_signup_source_check
    CHECK (signup_source IN ('account', 'email', 'linuxdo', 'wechat', 'oidc', 'github', 'google'));

-- An empty address never identifies a user. Keep the previous constraint for real addresses.
DROP INDEX IF EXISTS users_email_unique_active;
CREATE UNIQUE INDEX users_email_unique_active ON users (email)
    WHERE deleted_at IS NULL AND email <> '';

CREATE UNIQUE INDEX IF NOT EXISTS users_login_name_unique_active ON users (LOWER(login_name))
    WHERE deleted_at IS NULL AND login_name <> '';

-- Preserve existing names first. Never let a fallback name take another user's name.
-- Resolve duplicates deterministically, preferring administrators and then older IDs.
WITH candidates AS (
    SELECT id, BTRIM(username) AS name,
           ROW_NUMBER() OVER (PARTITION BY LOWER(BTRIM(username)) ORDER BY (role = 'admin') DESC, id) AS pos
    FROM users
    WHERE deleted_at IS NULL AND login_name = ''
      AND BTRIM(username) COLLATE "C" ~ '^[A-Za-z0-9一-鿿][A-Za-z0-9一-鿿_.-]{0,99}$'
)
UPDATE users AS u SET login_name = c.name
FROM candidates AS c
WHERE u.id = c.id AND c.pos = 1
  AND NOT EXISTS (SELECT 1 FROM users WHERE deleted_at IS NULL AND login_name <> ''
                  AND LOWER(login_name) = LOWER(c.name));

-- For missing or conflicting names, keep a familiar email prefix when possible.
-- Never merge records or change the password, nickname or linked identity.
DO $$
DECLARE
    item RECORD;
    candidate TEXT;
    suffix INTEGER;
BEGIN
    FOR item IN
        SELECT id, SPLIT_PART(BTRIM(email), '@', 1) AS prefix
        FROM users WHERE deleted_at IS NULL AND login_name = ''
        ORDER BY (role = 'admin') DESC, id
    LOOP
        candidate := item.prefix;
        IF candidate COLLATE "C" !~ '^[A-Za-z0-9一-鿿][A-Za-z0-9一-鿿_.-]{0,99}$' THEN
            candidate := 'user-' || item.id;
        END IF;
        suffix := 0;
        WHILE EXISTS (SELECT 1 FROM users WHERE deleted_at IS NULL AND login_name <> ''
                      AND LOWER(login_name) = LOWER(candidate)) LOOP
            candidate := 'user-' || item.id || CASE WHEN suffix = 0 THEN '' ELSE '-' || suffix END;
            suffix := suffix + 1;
        END LOOP;
        UPDATE users SET login_name = candidate WHERE id = item.id;
    END LOOP;
END $$;
