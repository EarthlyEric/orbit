CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email citext NOT NULL UNIQUE,
    password_hash text NOT NULL CHECK (length(password_hash) > 0),
    display_name text NOT NULL CHECK (length(btrim(display_name)) BETWEEN 1 AND 80),
    role text NOT NULL DEFAULT 'user' CHECK (role IN ('owner', 'admin', 'user')),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    auth_revision bigint NOT NULL DEFAULT 0 CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE devices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    platform text NOT NULL CHECK (platform = 'android'),
    app_version text,
    is_primary boolean NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    last_seen_at timestamptz,
    battery_pct smallint CHECK (battery_pct BETWEEN 0 AND 100),
    battery_shared boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, user_id)
);

CREATE UNIQUE INDEX devices_one_active_primary_per_user
    ON devices (user_id)
    WHERE is_primary AND status = 'active';
CREATE INDEX devices_user_id_idx ON devices (user_id);

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    device_id uuid,
    access_hash text UNIQUE NOT NULL,
    refresh_hash text UNIQUE NOT NULL,
    access_expires_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    last_used_at timestamptz NOT NULL,
    auth_revision bigint NOT NULL CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (access_expires_at <= expires_at),
    FOREIGN KEY (device_id, user_id) REFERENCES devices (id, user_id) ON DELETE RESTRICT
);

CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_device_id_idx ON sessions (device_id) WHERE device_id IS NOT NULL;
CREATE INDEX sessions_expiry_idx ON sessions (expires_at);

CREATE TABLE session_refresh_history (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    refresh_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    used_at timestamptz NOT NULL,
    reuse_detected_at timestamptz,
    UNIQUE (session_id, refresh_hash)
);

CREATE INDEX session_refresh_history_expiry_idx ON session_refresh_history (expires_at);

CREATE TABLE auth_security_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    event_type text NOT NULL CHECK (event_type = 'refresh_token_reuse'),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (session_id, event_type)
);

CREATE INDEX auth_security_events_user_time_idx
    ON auth_security_events (user_id, occurred_at DESC);
