-- ADR 0030 §3 (ACCOUNT-03): administrator-issued one-time password reset codes.
-- Only the SHA-256 digest of the normalized 80-bit code is stored; the
-- plaintext is returned once to the issuing Owner/Admin.
CREATE TABLE password_reset_codes (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    issued_by uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash bytea NOT NULL UNIQUE CHECK (octet_length(code_hash) = 32),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    revoked_at timestamptz,
    CHECK (expires_at > created_at),
    CHECK (user_id <> issued_by),
    CHECK (used_at IS NULL OR revoked_at IS NULL),
    CHECK (used_at IS NULL OR used_at >= created_at),
    CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

-- At most one outstanding code per account; issuing a new one revokes the old.
CREATE UNIQUE INDEX password_reset_codes_outstanding_idx
    ON password_reset_codes (user_id) WHERE used_at IS NULL AND revoked_at IS NULL;
CREATE INDEX password_reset_codes_expires_idx ON password_reset_codes (expires_at);

-- ADR 0030 §5, moved forward from ACCOUNT-05: an administrator-assisted reset
-- pauses every grant in which the account is the viewer. A paused grant is not
-- 'active', so every location/history/Place/WebSocket query keeps denying it.
ALTER TABLE sharing_grants DROP CONSTRAINT sharing_grants_status_check;
ALTER TABLE sharing_grants
    ADD CONSTRAINT sharing_grants_status_check
    CHECK (status IN ('active', 'paused', 'revoked'));
ALTER TABLE sharing_grants ADD COLUMN pause_reason text;
ALTER TABLE sharing_grants
    ADD CONSTRAINT sharing_grants_pause_reason_check
    CHECK ((status = 'paused') = (pause_reason IS NOT NULL)
           AND (pause_reason IS NULL OR pause_reason IN ('viewer_recovered_by_admin')));

ALTER TABLE sharing_grant_events DROP CONSTRAINT sharing_grant_events_action_check;
ALTER TABLE sharing_grant_events
    ADD CONSTRAINT sharing_grant_events_action_check
    CHECK (action IN ('granted', 'updated', 'revoked', 'friendship_removed', 'paused'));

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
        'admin.user.password_reset_revoked'
    ));
