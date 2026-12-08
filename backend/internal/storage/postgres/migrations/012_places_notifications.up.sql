CREATE TABLE places (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 80),
    icon_key text NOT NULL CHECK (icon_key IN ('home', 'work', 'school', 'custom')),
    center geography(Point, 4326) NOT NULL,
    radius_m integer NOT NULL CHECK (radius_m BETWEEN 50 AND 5000),
    priority integer NOT NULL DEFAULT 0 CHECK (priority BETWEEN -100 AND 100),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, owner_id)
);

CREATE UNIQUE INDEX places_owner_name_idx
    ON places (owner_id, lower(name));
CREATE INDEX places_owner_priority_idx
    ON places (owner_id, priority, id);
CREATE INDEX places_center_gist_idx
    ON places USING GIST (center);

-- Membership stores only a state and sample timestamp, never a coordinate.
-- Two matching trusted samples are required before publishing inside/outside.
CREATE TABLE place_memberships (
    place_id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    state text NOT NULL DEFAULT 'unknown'
        CHECK (state IN ('unknown', 'inside', 'outside')),
    candidate_state text NOT NULL DEFAULT 'unknown'
        CHECK (candidate_state IN ('unknown', 'inside', 'outside')),
    candidate_count smallint NOT NULL DEFAULT 0
        CHECK (candidate_count BETWEEN 0 AND 1),
    last_sample_at timestamptz,
    source_device_id uuid,
    source_client_event_id uuid,
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (place_id, owner_id)
        REFERENCES places(id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (source_device_id, owner_id)
        REFERENCES devices(id, user_id) ON DELETE CASCADE,
    CHECK (
        (candidate_state = 'unknown' AND candidate_count = 0)
        OR (candidate_state IN ('inside', 'outside') AND candidate_count = 1)
    )
);

CREATE TABLE geofence_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    place_id uuid NOT NULL,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    transition text NOT NULL CHECK (transition IN ('entered', 'exited')),
    source_device_id uuid NOT NULL,
    source_client_event_id uuid NOT NULL,
    occurred_at timestamptz NOT NULL,
    FOREIGN KEY (place_id, owner_id)
        REFERENCES places(id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (source_device_id, owner_id)
        REFERENCES devices(id, user_id) ON DELETE CASCADE,
    UNIQUE (place_id, source_device_id, source_client_event_id, transition)
);
CREATE INDEX geofence_events_owner_time_idx
    ON geofence_events (owner_id, occurred_at DESC);

CREATE TABLE geofence_subscriptions (
    place_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    viewer_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    alias text NOT NULL CHECK (length(btrim(alias)) BETWEEN 1 AND 80),
    enabled boolean NOT NULL DEFAULT false,
    last_notified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (place_id, viewer_id),
    FOREIGN KEY (place_id, owner_id)
        REFERENCES places(id, owner_id) ON DELETE CASCADE,
    CHECK (viewer_id <> owner_id)
);
CREATE INDEX geofence_subscriptions_viewer_idx
    ON geofence_subscriptions (viewer_id, updated_at DESC);

CREATE TABLE notifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    recipient_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    actor_id uuid REFERENCES users(id) ON DELETE SET NULL,
    kind text NOT NULL CHECK (
        kind IN ('geofence_entered', 'geofence_exited', 'sos', 'quick_message')
    ),
    place_alias text CHECK (place_alias IS NULL OR length(btrim(place_alias)) BETWEEN 1 AND 80),
    message_key text CHECK (
        message_key IS NULL OR message_key IN ('need_help', 'please_call', 'on_my_way', 'are_you_ok')
    ),
    reference_id uuid,
    push_status text NOT NULL DEFAULT 'not_configured'
        CHECK (push_status IN ('not_configured', 'accepted', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at),
    CHECK (
        (kind IN ('geofence_entered', 'geofence_exited')
            AND place_alias IS NOT NULL AND message_key IS NULL AND reference_id IS NOT NULL)
        OR
        (kind IN ('sos', 'quick_message')
            AND place_alias IS NULL AND message_key IS NOT NULL)
    )
);
CREATE INDEX notifications_recipient_time_idx
    ON notifications (recipient_id, created_at DESC, id DESC);
CREATE UNIQUE INDEX notifications_geofence_dedupe_idx
    ON notifications (recipient_id, kind, reference_id)
    WHERE kind IN ('geofence_entered', 'geofence_exited');

CREATE TABLE sos_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    message_key text NOT NULL CHECK (message_key IN ('need_help', 'please_call')),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE INDEX sos_events_owner_time_idx
    ON sos_events (owner_id, created_at DESC);

CREATE TABLE sos_event_recipients (
    sos_id uuid NOT NULL REFERENCES sos_events(id) ON DELETE CASCADE,
    recipient_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    notification_id uuid NOT NULL UNIQUE REFERENCES notifications(id) ON DELETE CASCADE,
    status text NOT NULL DEFAULT 'server_received'
        CHECK (status IN ('server_received', 'provider_accepted', 'recipient_viewed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sos_id, recipient_id)
);
CREATE INDEX sos_event_recipients_recipient_idx
    ON sos_event_recipients (recipient_id, created_at DESC);

ALTER TABLE realtime_outbox
    DROP CONSTRAINT realtime_outbox_event_type_check,
    DROP CONSTRAINT realtime_outbox_check;
ALTER TABLE realtime_outbox
    ADD COLUMN notification_id uuid
        REFERENCES notifications(id) ON DELETE CASCADE;
ALTER TABLE realtime_outbox
    ADD CONSTRAINT realtime_outbox_event_type_check
        CHECK (event_type IN ('location.changed', 'sharing.revoked', 'notification.created'));
ALTER TABLE realtime_outbox
    ADD CONSTRAINT realtime_outbox_check
        CHECK (
            (event_type = 'location.changed'
                AND viewer_id IS NULL AND grant_revision IS NULL AND notification_id IS NULL)
            OR
            (event_type = 'sharing.revoked'
                AND viewer_id IS NOT NULL AND grant_revision IS NOT NULL
                AND grant_revision >= 0 AND notification_id IS NULL)
            OR
            (event_type = 'notification.created'
                AND viewer_id IS NOT NULL AND grant_revision IS NULL
                AND notification_id IS NOT NULL AND owner_id <> viewer_id)
        );
