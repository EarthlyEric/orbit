-- M4 HIST-01: history is stored only after an owner explicitly opts in.
CREATE TABLE history_preferences (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    enabled boolean NOT NULL DEFAULT false,
    retention_days smallint NOT NULL DEFAULT 30
        CHECK (retention_days BETWEEN 1 AND 90),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Trip rows are stable grouping metadata only. All route coordinates and
-- derived trip statistics are read from location_samples.
CREATE TABLE trips (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    CONSTRAINT trips_id_owner_unique UNIQUE (id, owner_id)
);

CREATE TABLE location_samples (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id uuid NOT NULL,
    trip_id uuid,
    location geography(Point, 4326) NOT NULL,
    accuracy_m double precision NOT NULL
        CHECK (accuracy_m > 0 AND accuracy_m <= 10000),
    recorded_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    motion_state text NOT NULL
        CHECK (motion_state IN ('moving', 'stationary', 'unknown')),
    client_event_id uuid NOT NULL,
    CONSTRAINT location_samples_device_owner_fk
        FOREIGN KEY (device_id, owner_id)
        REFERENCES devices (id, user_id) ON DELETE RESTRICT,
    CONSTRAINT location_samples_trip_owner_fk
        FOREIGN KEY (trip_id, owner_id)
        REFERENCES trips (id, owner_id) ON DELETE CASCADE,
    CONSTRAINT location_samples_device_event_unique
        UNIQUE (device_id, client_event_id),
    CONSTRAINT location_samples_recorded_bounds_ck
        CHECK (recorded_at >= received_at - interval '24 hours'
               AND recorded_at <= received_at + interval '2 minutes'),
    CONSTRAINT location_samples_expiry_ck
        CHECK (expires_at > recorded_at),
    CONSTRAINT location_samples_coordinates_ck
        CHECK (NOT ST_IsEmpty(location::geometry)
               AND ST_X(location::geometry) BETWEEN -180 AND 180
               AND ST_Y(location::geometry) BETWEEN -90 AND 90)
);

CREATE INDEX location_samples_owner_recorded_idx
    ON location_samples (owner_id, recorded_at DESC);
CREATE INDEX location_samples_trip_recorded_idx
    ON location_samples (trip_id, owner_id, recorded_at, id);
CREATE INDEX location_samples_expiry_idx
    ON location_samples (expires_at);
CREATE INDEX trips_owner_created_idx
    ON trips (owner_id, created_at DESC, id DESC);
