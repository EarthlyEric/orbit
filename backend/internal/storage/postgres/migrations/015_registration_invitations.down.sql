DROP INDEX IF EXISTS registration_invitations_active_idx;
DROP INDEX IF EXISTS registration_invitations_creator_idx;
DROP TABLE registration_invitations;

ALTER TABLE admin_audit_events
    DROP CONSTRAINT admin_audit_events_action_check;
DELETE FROM admin_audit_events
WHERE action = 'admin.user.invitation_permission_changed';
ALTER TABLE admin_audit_events
    ADD CONSTRAINT admin_audit_events_action_check CHECK (action IN (
        'admin.user.role_changed',
        'admin.owner.transferred',
        'admin.user.suspended',
        'admin.user.reactivated'
    ));

ALTER TABLE users
    DROP COLUMN can_invite_users;
