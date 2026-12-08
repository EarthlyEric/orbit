DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE email IS NULL) THEN
        RAISE EXCEPTION 'cannot roll back 018: accounts registered after ADR 0030 have no email';
    END IF;
END
$$;

DROP TABLE retired_usernames;

ALTER TABLE users
    ALTER COLUMN email SET NOT NULL,
    DROP CONSTRAINT users_username_format_check,
    DROP CONSTRAINT users_username_key,
    DROP COLUMN username_changed_at,
    DROP COLUMN username_confirmed,
    DROP COLUMN username;
