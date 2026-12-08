ALTER TABLE sharing_grant_events DROP CONSTRAINT sharing_grant_events_action_check;
UPDATE sharing_grant_events SET action='granted' WHERE action='resumed';
ALTER TABLE sharing_grant_events
    ADD CONSTRAINT sharing_grant_events_action_check
    CHECK (action IN ('granted', 'updated', 'revoked', 'friendship_removed', 'paused'));

DELETE FROM notifications
WHERE kind IN ('password_reset', 'viewer_password_reset', 'viewer_password_reset_paused');
ALTER TABLE notifications DROP CONSTRAINT notifications_content_check;
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('geofence_entered', 'geofence_exited', 'sos', 'quick_message'));
ALTER TABLE notifications
    ADD CONSTRAINT notifications_check1 CHECK (
        (kind IN ('geofence_entered', 'geofence_exited')
            AND place_alias IS NOT NULL AND message_key IS NULL AND reference_id IS NOT NULL)
        OR
        (kind IN ('sos', 'quick_message')
            AND place_alias IS NULL AND message_key IS NOT NULL)
    );

-- Revoked sessions stay revoked; only the reason is forgotten.
ALTER TABLE sessions DROP CONSTRAINT sessions_revoked_reason_check;
ALTER TABLE sessions DROP COLUMN revoked_reason;

-- Dropping recovered_at ends any running cooldown. Rolling back is an
-- operator decision taken on the host; documented in docs/16.
ALTER TABLE users DROP COLUMN recovered_at;
