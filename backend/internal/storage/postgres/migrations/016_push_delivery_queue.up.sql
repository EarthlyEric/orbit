UPDATE notifications
SET push_status=CASE WHEN expires_at > now() THEN 'queued' ELSE 'expired' END
WHERE push_status='not_configured';

ALTER TABLE notifications
    ALTER COLUMN push_status SET DEFAULT 'queued',
    DROP CONSTRAINT notifications_push_status_check,
    ADD CONSTRAINT notifications_push_status_check
        CHECK (push_status IN ('queued', 'accepted', 'failed', 'expired'));

CREATE TABLE notification_push_deliveries (
    notification_id uuid PRIMARY KEY REFERENCES notifications(id) ON DELETE CASCADE,
    recipient_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL,
    locked_until timestamptz,
    expires_at timestamptz NOT NULL,
    delivered_at timestamptz,
    failed_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (delivered_at IS NULL OR failed_at IS NULL)
);

INSERT INTO notification_push_deliveries (
    notification_id, recipient_id, available_at, expires_at
)
SELECT id, recipient_id, now(), expires_at
FROM notifications
WHERE push_status='queued' AND expires_at > now()
ON CONFLICT (notification_id) DO NOTHING;

CREATE INDEX notification_push_deliveries_claim_idx
    ON notification_push_deliveries (available_at, locked_until)
    WHERE delivered_at IS NULL;
