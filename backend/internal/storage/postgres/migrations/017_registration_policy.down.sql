DELETE FROM admin_audit_events
WHERE action = 'admin.registration_policy.changed'
   OR target_type = 'server_settings';

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_target_type_check;
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_target_type_check CHECK (target_type = 'user');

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

ALTER TABLE server_settings
    DROP COLUMN invitation_creators;
