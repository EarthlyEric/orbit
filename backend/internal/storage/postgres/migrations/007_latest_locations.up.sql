-- M2 LOC-01/MOTION-01: one private latest row per registered device.
-- Coordinates are not copied to an event/outbox table or stored as history.
ALTER TABLE devices
    ADD COLUMN last_location_ingest_at timestamptz;

CREATE TABLE latest_locations (
    device_id uuid PRIMARY KEY,
    owner_id uuid NOT NULL,
    location geography(Point, 4326) NOT NULL,
    accuracy_m double precision NOT NULL
        CHECK (accuracy_m > 0 AND accuracy_m <= 10000),
    recorded_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    speed_mps double precision CHECK (speed_mps BETWEEN 0 AND 120),
    speed_accuracy_mps double precision
        CHECK (speed_accuracy_mps BETWEEN 0 AND 50),
    motion_state text NOT NULL DEFAULT 'unknown'
        CHECK (motion_state IN ('moving', 'stationary', 'unknown')),
    moving_sample_count smallint NOT NULL DEFAULT 0
        CHECK (moving_sample_count BETWEEN 0 AND 3),
    moving_window_started_at timestamptz,
    stationary_sample_count smallint NOT NULL DEFAULT 0
        CHECK (stationary_sample_count BETWEEN 0 AND 2),
    stationary_window_started_at timestamptz,
    battery_pct smallint CHECK (battery_pct BETWEEN 0 AND 100),
    is_charging boolean,
    client_event_id uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT latest_locations_device_owner_fk
        FOREIGN KEY (device_id, owner_id)
        REFERENCES devices (id, user_id) ON DELETE RESTRICT,
    CONSTRAINT latest_locations_speed_pair_ck
        CHECK ((speed_mps IS NULL) = (speed_accuracy_mps IS NULL)),
    CONSTRAINT latest_locations_moving_window_ck
        CHECK ((moving_sample_count = 0) = (moving_window_started_at IS NULL)),
    CONSTRAINT latest_locations_stationary_window_ck
        CHECK ((stationary_sample_count = 0) = (stationary_window_started_at IS NULL)),
    CONSTRAINT latest_locations_recorded_bounds_ck
        CHECK (recorded_at >= received_at - interval '24 hours'
               AND recorded_at <= received_at + interval '2 minutes'),
    CONSTRAINT latest_locations_coordinates_ck
        CHECK (NOT ST_IsEmpty(location::geometry)
               AND ST_X(location::geometry) BETWEEN -180 AND 180
               AND ST_Y(location::geometry) BETWEEN -90 AND 90)
);

CREATE INDEX latest_locations_owner_received_idx
    ON latest_locations (owner_id, received_at DESC);
CREATE INDEX latest_locations_expiry_idx
    ON latest_locations (recorded_at);
CREATE INDEX latest_locations_location_gist_idx
    ON latest_locations USING GIST (location);

-- Stores only idempotency metadata, never coordinates or the request body.
CREATE TABLE location_ingest_dedup (
    device_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    client_event_id uuid NOT NULL,
    recorded_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    PRIMARY KEY (device_id, client_event_id),
    CONSTRAINT location_ingest_dedup_device_owner_fk
        FOREIGN KEY (device_id, owner_id)
        REFERENCES devices (id, user_id) ON DELETE RESTRICT,
    CONSTRAINT location_ingest_dedup_recorded_bounds_ck
        CHECK (recorded_at >= received_at - interval '24 hours'
               AND recorded_at <= received_at + interval '2 minutes')
);

CREATE INDEX location_ingest_dedup_expiry_idx
    ON location_ingest_dedup (received_at);
