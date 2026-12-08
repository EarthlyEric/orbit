CREATE TABLE admin_audit_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred'
    )),
    target_type text NOT NULL CHECK (target_type = 'user'),
    target_id uuid NOT NULL,
    result text NOT NULL CHECK (result IN ('success', 'denied', 'failed')),
    reason text NOT NULL CHECK (char_length(reason) BETWEEN 5 AND 250),
    request_id text NOT NULL CHECK (char_length(request_id) BETWEEN 1 AND 128),
    occurred_at timestamptz NOT NULL
);

CREATE INDEX admin_audit_events_occurred_idx
    ON admin_audit_events (occurred_at DESC, id DESC);
CREATE INDEX admin_audit_events_actor_idx
    ON admin_audit_events (actor_user_id, occurred_at DESC, id DESC);
