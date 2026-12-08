ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_action_check;

ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_action_check
    CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred',
        'admin.user.suspended',
        'admin.user.reactivated'
    ));
