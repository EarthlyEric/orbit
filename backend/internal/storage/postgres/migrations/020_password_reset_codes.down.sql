DELETE FROM admin_audit_events
WHERE action IN ('admin.user.password_reset_issued', 'admin.user.password_reset_revoked');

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

ALTER TABLE sharing_grants DROP CONSTRAINT sharing_grants_pause_reason_check;

-- Rolling back must never re-open a paused grant: paused becomes revoked, the
-- strictest state the older schema can express. The sharer can share again.
UPDATE sharing_grants
SET status='revoked', revision=revision+1, revoked_at=COALESCE(revoked_at, now()), updated_at=now()
WHERE status='paused';

ALTER TABLE sharing_grant_events DROP CONSTRAINT sharing_grant_events_action_check;
UPDATE sharing_grant_events SET action='revoked' WHERE action='paused';
ALTER TABLE sharing_grant_events
    ADD CONSTRAINT sharing_grant_events_action_check
    CHECK (action IN ('granted', 'updated', 'revoked', 'friendship_removed'));

ALTER TABLE sharing_grants DROP COLUMN pause_reason;
ALTER TABLE sharing_grants DROP CONSTRAINT sharing_grants_status_check;
ALTER TABLE sharing_grants
    ADD CONSTRAINT sharing_grants_status_check CHECK (status IN ('active', 'revoked'));

DROP TABLE password_reset_codes;
