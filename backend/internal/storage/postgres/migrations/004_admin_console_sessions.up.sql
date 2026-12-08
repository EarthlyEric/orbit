CREATE TABLE admin_mfa_challenges (
    challenge_hash text PRIMARY KEY CHECK (length(challenge_hash) = 64),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    auth_revision bigint NOT NULL CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    failed_attempts smallint NOT NULL DEFAULT 0 CHECK (failed_attempts BETWEEN 0 AND 5),
    consumed_at timestamptz,
    CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX admin_mfa_challenges_one_pending_per_user
    ON admin_mfa_challenges (user_id)
    WHERE consumed_at IS NULL;
CREATE INDEX admin_mfa_challenges_expiry_idx
    ON admin_mfa_challenges (expires_at);

CREATE TABLE admin_sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    session_hash text NOT NULL UNIQUE CHECK (length(session_hash) = 64),
    csrf_hash text NOT NULL CHECK (length(csrf_hash) = 64),
    auth_revision bigint NOT NULL CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL,
    last_used_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (expires_at > created_at)
);

CREATE INDEX admin_sessions_user_id_idx ON admin_sessions (user_id);
CREATE INDEX admin_sessions_expiry_idx ON admin_sessions (expires_at);
