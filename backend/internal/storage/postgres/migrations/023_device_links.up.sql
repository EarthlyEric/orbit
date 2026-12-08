-- ADR 0030 §6 (ACCOUNT-06): QR device link. A new device opens a short-lived
-- request and shows its pairing code as a QR; a signed-in device of the same
-- account approves it; the new device claims its own session with a separate
-- claim secret that never leaves it. Only SHA-256 digests are stored.
CREATE TABLE device_link_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code_hash bytea NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    claim_hash bytea NOT NULL UNIQUE CHECK (octet_length(claim_hash) = 32),
    device_name text CHECK (device_name IS NULL OR char_length(device_name) BETWEEN 1 AND 80),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    approved_by uuid REFERENCES users(id) ON DELETE CASCADE,
    approver_session_id uuid REFERENCES sessions(id) ON DELETE CASCADE,
    approved_auth_revision bigint CHECK (approved_auth_revision IS NULL OR approved_auth_revision >= 0),
    approved_at timestamptz,
    claimed_at timestamptz,
    session_id uuid REFERENCES sessions(id) ON DELETE SET NULL,
    CHECK (expires_at > created_at),
    CHECK (code_hash <> claim_hash),
    CHECK ((approved_by IS NULL) = (approved_at IS NULL)
           AND (approved_by IS NULL) = (approver_session_id IS NULL)
           AND (approved_by IS NULL) = (approved_auth_revision IS NULL)),
    CHECK (approved_at IS NULL OR approved_at >= created_at),
    CHECK (claimed_at IS NULL OR (approved_at IS NOT NULL AND claimed_at >= approved_at)),
    CHECK (session_id IS NULL OR claimed_at IS NOT NULL)
);

CREATE INDEX device_link_requests_expires_idx ON device_link_requests (expires_at);
CREATE INDEX device_link_requests_approved_by_idx
    ON device_link_requests (approved_by) WHERE approved_by IS NOT NULL;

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
        'auth.password_recovered',
        'admin.user.password_reset_issued',
        'admin.user.password_reset_revoked',
        'auth.mfa_reset',
        'auth.device_link.approved'
    ));
