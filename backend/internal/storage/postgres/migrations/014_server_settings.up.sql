CREATE TABLE server_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    instance_id uuid NOT NULL UNIQUE REFERENCES server_instance(instance_id) ON DELETE CASCADE,
    console_origin text NOT NULL DEFAULT '',
    registration_mode text NOT NULL DEFAULT 'invite_only'
        CHECK (registration_mode IN ('invite_only', 'open', 'disabled')),
    map_style_url text NOT NULL DEFAULT '',
    history_retention_max_days integer NOT NULL DEFAULT 30
        CHECK (history_retention_max_days BETWEEN 1 AND 90),
    geofence_cooldown_seconds integer NOT NULL DEFAULT 300
        CHECK (geofence_cooldown_seconds BETWEEN 30 AND 3600),
    unifiedpush_subscriber text NOT NULL,
    unifiedpush_vapid_public_key text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO server_settings (
    instance_id,
    unifiedpush_subscriber,
    unifiedpush_vapid_public_key
)
SELECT instance_id, '', ''
FROM server_instance
WHERE singleton = true;
