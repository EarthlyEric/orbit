DROP TABLE notification_push_deliveries;

UPDATE notifications
SET push_status='not_configured'
WHERE push_status IN ('queued', 'expired');

ALTER TABLE notifications
    ALTER COLUMN push_status SET DEFAULT 'not_configured',
    DROP CONSTRAINT notifications_push_status_check,
    ADD CONSTRAINT notifications_push_status_check
        CHECK (push_status IN ('not_configured', 'accepted', 'failed'));
