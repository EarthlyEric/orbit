-- ADR 0030 §1 (ACCOUNT-01): username replaces email as the account identifier.
-- Orbit never verified email, so it stops collecting it. Existing accounts get
-- a username derived from the email local part and confirm it once after login.
ALTER TABLE users
    ADD COLUMN username citext,
    ADD COLUMN username_confirmed boolean NOT NULL DEFAULT false,
    ADD COLUMN username_changed_at timestamptz;

DO $$
DECLARE
    account record;
    base text;
    candidate text;
    suffix integer;
    reserved text[] := ARRAY[
        'admin', 'administrator', 'owner', 'root', 'system', 'orbit', 'support',
        'help', 'security', 'api', 'console', 'server', 'null', 'undefined',
        'me', 'self', 'everyone', 'anonymous'
    ];
BEGIN
    FOR account IN SELECT id, email::text AS email FROM users ORDER BY created_at, id LOOP
        base := lower(split_part(account.email, '@', 1));
        base := regexp_replace(base, '[^a-z0-9._-]', '-', 'g');
        base := regexp_replace(base, '[._-]{2,}', '-', 'g');
        base := regexp_replace(base, '^[._-]+|[._-]+$', '', 'g');
        base := regexp_replace(left(base, 26), '[._-]+$', '', 'g');
        IF length(base) < 3 THEN
            base := 'user' || base;
        END IF;
        candidate := base;
        suffix := 1;
        WHILE candidate = ANY (reserved)
              OR EXISTS (SELECT 1 FROM users WHERE username = candidate) LOOP
            suffix := suffix + 1;
            candidate := base || '-' || suffix::text;
        END LOOP;
        UPDATE users SET username = candidate WHERE id = account.id;
    END LOOP;
END
$$;

-- Fire the deferred Owner constraint triggers (migration 003) queued by the
-- backfill UPDATEs; ALTER TABLE refuses to run with pending trigger events.
SET CONSTRAINTS ALL IMMEDIATE;

ALTER TABLE users
    ALTER COLUMN username SET NOT NULL,
    ADD CONSTRAINT users_username_key UNIQUE (username),
    ADD CONSTRAINT users_username_format_check CHECK (
        username::text ~ '^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$'
        AND username::text !~ '[._-]{2}'
    ),
    ALTER COLUMN email DROP NOT NULL;

-- A username is never released: names left behind by a rename stay reserved
-- for the account that used them (ADR 0030 §1). Deleted accounts keep their
-- users row, so their names stay blocked by users_username_key.
CREATE TABLE retired_usernames (
    username citext PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    retired_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX retired_usernames_user_id_idx ON retired_usernames (user_id);
