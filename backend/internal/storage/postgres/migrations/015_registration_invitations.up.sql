ALTER TABLE users
    ADD COLUMN can_invite_users boolean NOT NULL DEFAULT false;

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_action_check;
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_action_check CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred',
        'admin.user.suspended',
        'admin.user.reactivated',
        'admin.user.invitation_permission_changed'
    ));

CREATE TABLE registration_invitations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    instance_id uuid NOT NULL REFERENCES server_instance(instance_id) ON DELETE RESTRICT,
    creator_user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    code_hash bytea NOT NULL CHECK (octet_length(code_hash) = 32),
    expires_at timestamptz NOT NULL,
    max_uses integer NOT NULL DEFAULT 1 CHECK (max_uses = 1),
    use_count integer NOT NULL DEFAULT 0 CHECK (use_count >= 0 AND use_count <= max_uses),
    revoked_at timestamptz,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (instance_id, code_hash)
);

CREATE INDEX registration_invitations_creator_idx
    ON registration_invitations (creator_user_id, created_at DESC, id DESC);
CREATE INDEX registration_invitations_active_idx
    ON registration_invitations (instance_id, expires_at)
    WHERE revoked_at IS NULL AND use_count < max_uses;
