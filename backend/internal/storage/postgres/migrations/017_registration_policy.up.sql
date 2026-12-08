-- ADR 0024: Console-managed registration policy. invitation_creators only
-- matters in invite_only mode; Owner/Admin may always create invitations.
ALTER TABLE server_settings
    ADD COLUMN invitation_creators text NOT NULL DEFAULT 'allowlist'
        CHECK (invitation_creators IN ('allowlist', 'all_users'));

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_action_check;
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_action_check CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred',
        'admin.user.suspended',
        'admin.user.reactivated',
        'admin.user.invitation_permission_changed',
        'admin.registration_policy.changed'
    ));

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_target_type_check;
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_target_type_check
        CHECK (target_type IN ('user', 'server_settings'));
