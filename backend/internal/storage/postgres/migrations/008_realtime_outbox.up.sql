ALTER TABLE sessions
    ADD CONSTRAINT sessions_id_user_id_key UNIQUE (id, user_id);

CREATE TABLE realtime_tickets (
    token_hash text PRIMARY KEY
        CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    session_id uuid NOT NULL,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    instance_id uuid NOT NULL REFERENCES server_instance(instance_id) ON DELETE RESTRICT,
    auth_revision bigint NOT NULL CHECK (auth_revision >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    FOREIGN KEY (session_id, user_id)
        REFERENCES sessions(id, user_id) ON DELETE CASCADE,
    CHECK (expires_at > created_at),
    CHECK (expires_at <= created_at + interval '30 seconds')
);

CREATE INDEX realtime_tickets_expiry_idx
    ON realtime_tickets (expires_at);
CREATE INDEX realtime_tickets_session_idx
    ON realtime_tickets (session_id, created_at DESC);

CREATE TABLE realtime_outbox (
    event_id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type text NOT NULL CHECK (
        event_type IN ('location.changed', 'sharing.revoked')
    ),
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    viewer_id uuid REFERENCES users(id) ON DELETE CASCADE,
    grant_revision bigint,
    created_at timestamptz NOT NULL DEFAULT now(),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    published_at timestamptz,
    CHECK (
        (event_type = 'location.changed'
            AND viewer_id IS NULL AND grant_revision IS NULL)
        OR
        (event_type = 'sharing.revoked'
            AND viewer_id IS NOT NULL AND grant_revision IS NOT NULL
            AND grant_revision >= 0)
    )
);

CREATE INDEX realtime_outbox_pending_idx
    ON realtime_outbox (available_at, created_at, event_id)
    WHERE published_at IS NULL;
CREATE INDEX realtime_outbox_published_idx
    ON realtime_outbox (published_at)
    WHERE published_at IS NOT NULL;
