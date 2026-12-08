ALTER TABLE realtime_outbox
    DROP CONSTRAINT realtime_outbox_check,
    DROP CONSTRAINT realtime_outbox_event_type_check;
DELETE FROM realtime_outbox WHERE event_type = 'notification.created';
ALTER TABLE realtime_outbox DROP COLUMN notification_id;
ALTER TABLE realtime_outbox
    ADD CONSTRAINT realtime_outbox_event_type_check
        CHECK (event_type IN ('location.changed', 'sharing.revoked'));
ALTER TABLE realtime_outbox
    ADD CONSTRAINT realtime_outbox_check
        CHECK (
            (event_type = 'location.changed'
                AND viewer_id IS NULL AND grant_revision IS NULL)
            OR
            (event_type = 'sharing.revoked'
                AND viewer_id IS NOT NULL AND grant_revision IS NOT NULL
                AND grant_revision >= 0)
        );

DROP TABLE IF EXISTS sos_event_recipients;
DROP TABLE IF EXISTS sos_events;
DROP TABLE IF EXISTS notifications;
DROP TABLE IF EXISTS geofence_subscriptions;
DROP TABLE IF EXISTS geofence_events;
DROP TABLE IF EXISTS place_memberships;
DROP TABLE IF EXISTS places;
