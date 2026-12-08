-- v0.4 M1 RBAC-04: short-lived Android admin elevation.
-- Bound to the existing user session and device; never reuses the normal access token.
CREATE TABLE admin_elevations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    session_id uuid NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    device_id uuid,
    instance_id uuid NOT NULL REFERENCES server_instance(instance_id) ON DELETE RESTRICT,
    token_hash text NOT NULL UNIQUE CHECK (length(token_hash) = 64),
    auth_revision bigint NOT NULL CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL,
    last_used_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at > created_at),
    CHECK (expires_at <= created_at + interval '5 minutes')
);

CREATE INDEX admin_elevations_user_idx ON admin_elevations (user_id);
CREATE INDEX admin_elevations_session_idx ON admin_elevations (session_id);
CREATE INDEX admin_elevations_expiry_idx ON admin_elevations (expires_at);
