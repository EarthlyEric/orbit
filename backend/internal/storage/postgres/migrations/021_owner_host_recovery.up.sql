-- ADR 0030 §4 (ACCOUNT-04): `orbitctl owner mfa reset` re-enrolls the Owner's
-- TOTP from the host and audits it as auth.mfa_reset. `orbitctl owner
-- reset-password` reuses auth.password_recovered with the host_cli reason.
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
        'auth.mfa_reset'
    ));
