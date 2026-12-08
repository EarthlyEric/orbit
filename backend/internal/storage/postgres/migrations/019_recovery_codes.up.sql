-- ADR 0030 §2 (ACCOUNT-02): self-service recovery codes. Only SHA-256 digests
-- of the normalized 80-bit codes are stored; the plaintext is returned once.
CREATE TABLE account_recovery_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    batch_id uuid NOT NULL,
    code_hash bytea NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    created_at timestamptz NOT NULL,
    used_at timestamptz,
    CHECK (used_at IS NULL OR used_at >= created_at)
);

CREATE INDEX account_recovery_codes_unused_idx
    ON account_recovery_codes (user_id) WHERE used_at IS NULL;

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_action_check;
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_action_check CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred',
        'admin.user.suspended',
        'admin.user.reactivated',
        'admin.user.invitation_permission_changed',
        'admin.registration_policy.changed',
        'auth.recovery_codes.regenerated',
        'auth.password_recovered'
    ));
