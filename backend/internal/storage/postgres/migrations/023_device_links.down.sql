DELETE FROM admin_audit_events WHERE action = 'auth.device_link.approved';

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

-- Sessions already claimed through a device link stay valid; only the
-- pairing requests (digests and timestamps) are dropped.
DROP TABLE device_link_requests;
