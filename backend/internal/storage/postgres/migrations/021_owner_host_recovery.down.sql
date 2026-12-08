DELETE FROM admin_audit_events WHERE action = 'auth.mfa_reset';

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
