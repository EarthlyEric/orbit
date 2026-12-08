package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/location"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) IngestLocation(ctx context.Context, ownerID string, input location.IngestInput, receivedAt time.Time, historyMaxDays, geofenceCooldownSeconds int) (location.IngestReceipt, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return location.IngestReceipt{}, err
	}
	defer tx.Rollback(ctx)

	var deviceStatus, userStatus string
	var devicePrimary, deviceBatteryShared bool
	var lastIngest pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT d.status, u.status, d.is_primary, d.battery_shared, d.last_location_ingest_at
		FROM devices d
		JOIN users u ON u.id=d.user_id
		WHERE d.id=$1::uuid AND d.user_id=$2::uuid
		FOR UPDATE OF d, u`, input.DeviceID, ownerID,
	).Scan(&deviceStatus, &userStatus, &devicePrimary, &deviceBatteryShared, &lastIngest)
	if errors.Is(err, pgx.ErrNoRows) ||
		(err == nil && (deviceStatus != "active" || userStatus != "active" || !devicePrimary)) {
		return location.IngestReceipt{}, location.ErrDeviceNotAvailable
	}
	if err != nil {
		return location.IngestReceipt{}, err
	}
	if !deviceBatteryShared {
		// The device preference controls storage too, not only viewer visibility.
		input.BatteryPct = nil
		input.IsCharging = nil
	}

	var priorReceipt time.Time
	err = tx.QueryRow(ctx, `
		SELECT received_at
		FROM location_ingest_dedup
		WHERE device_id=$1::uuid AND client_event_id=$2::uuid`,
		input.DeviceID, input.ClientEventID,
	).Scan(&priorReceipt)
	if err == nil {
		if err = tx.Commit(ctx); err != nil {
			return location.IngestReceipt{}, err
		}
		return location.IngestReceipt{
			EventID: input.ClientEventID, ReceivedAt: priorReceipt.UTC(), Duplicate: true,
		}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return location.IngestReceipt{}, err
	}

	if lastIngest.Valid && receivedAt.Before(lastIngest.Time.Add(time.Second)) {
		return location.IngestReceipt{}, location.ErrRateLimited
	}
	if _, err = tx.Exec(ctx, `
		UPDATE devices
		SET last_location_ingest_at=$2,
		    last_seen_at=GREATEST(COALESCE(last_seen_at, $2), $2),
		    battery_pct=$4
		WHERE id=$1::uuid AND user_id=$3::uuid`,
		input.DeviceID, receivedAt, ownerID, input.BatteryPct,
	); err != nil {
		return location.IngestReceipt{}, err
	}

	receipt := location.IngestReceipt{EventID: input.ClientEventID, ReceivedAt: receivedAt.UTC()}
	previous, err := readPreviousLocation(ctx, tx, input.DeviceID)
	if err != nil {
		return location.IngestReceipt{}, err
	}
	if previous != nil && !input.RecordedAt.After(previous.RecordedAt) {
		receipt.Superseded = true
		if err = insertLocationDedup(ctx, tx, ownerID, input, receivedAt); err != nil {
			return location.IngestReceipt{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return location.IngestReceipt{}, err
		}
		return receipt, nil
	}

	displacementM := 0.0
	if previous != nil && input.AccuracyM <= location.MaxMotionAccuracyMeters &&
		previous.AccuracyM <= location.MaxMotionAccuracyMeters {
		err = tx.QueryRow(ctx, `
			SELECT ST_Distance(
				location,
				ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography
			)
			FROM latest_locations
			WHERE device_id=$1::uuid`,
			input.DeviceID, input.Longitude, input.Latitude,
		).Scan(&displacementM)
		if err != nil {
			return location.IngestReceipt{}, err
		}
		elapsed := input.RecordedAt.Sub(previous.RecordedAt).Seconds()
		maxPlausibleDistance := location.MaxSpeedMetersPerSecond*elapsed +
			previous.AccuracyM + input.AccuracyM
		if displacementM > maxPlausibleDistance {
			// Keep the device-level rate reservation while rejecting the sample.
			if err = tx.Commit(ctx); err != nil {
				return location.IngestReceipt{}, err
			}
			return location.IngestReceipt{}, location.ErrUnreasonableJump
		}
	}

	motion := location.DeriveMotion(input, previous, displacementM)
	if err = insertLocationDedup(ctx, tx, ownerID, input, receivedAt); err != nil {
		return location.IngestReceipt{}, err
	}
	if err = insertHistorySample(ctx, tx, ownerID, input, receivedAt, motion.State, historyMaxDays); err != nil {
		return location.IngestReceipt{}, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO latest_locations (
			device_id, owner_id, location, accuracy_m, recorded_at, received_at,
			speed_mps, speed_accuracy_mps, motion_state, moving_sample_count,
			moving_window_started_at, stationary_sample_count,
			stationary_window_started_at, battery_pct, is_charging, client_event_id, updated_at
		) VALUES (
			$1::uuid, $2::uuid, ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography,
			$5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::uuid, $7
		)
		ON CONFLICT (device_id) DO UPDATE SET
			owner_id=EXCLUDED.owner_id,
			location=EXCLUDED.location,
			accuracy_m=EXCLUDED.accuracy_m,
			recorded_at=EXCLUDED.recorded_at,
			received_at=EXCLUDED.received_at,
			speed_mps=EXCLUDED.speed_mps,
			speed_accuracy_mps=EXCLUDED.speed_accuracy_mps,
			motion_state=EXCLUDED.motion_state,
			moving_sample_count=EXCLUDED.moving_sample_count,
			moving_window_started_at=EXCLUDED.moving_window_started_at,
			stationary_sample_count=EXCLUDED.stationary_sample_count,
			stationary_window_started_at=EXCLUDED.stationary_window_started_at,
			battery_pct=EXCLUDED.battery_pct,
			is_charging=EXCLUDED.is_charging,
			client_event_id=EXCLUDED.client_event_id,
			updated_at=EXCLUDED.updated_at
		WHERE latest_locations.recorded_at < EXCLUDED.recorded_at`,
		input.DeviceID, ownerID, input.Longitude, input.Latitude, input.AccuracyM,
		input.RecordedAt, receivedAt, input.SpeedMPS, input.SpeedAccuracyMPS,
		motion.State, motion.MovingSampleCount, motion.MovingWindowStartedAt,
		motion.StationarySampleCount, motion.StationaryWindowStartedAt,
		input.BatteryPct, input.IsCharging, input.ClientEventID,
	); err != nil {
		return location.IngestReceipt{}, err
	}
	if err = processPlaceSample(ctx, tx, ownerID, input, receivedAt, geofenceCooldownSeconds); err != nil {
		return location.IngestReceipt{}, err
	}
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, receivedAt); err != nil {
		return location.IngestReceipt{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return location.IngestReceipt{}, err
	}
	return receipt, nil
}

func insertHistorySample(
	ctx context.Context,
	tx pgx.Tx,
	ownerID string,
	input location.IngestInput,
	receivedAt time.Time,
	motion location.MotionState,
	historyMaxDays int,
) error {
	var enabled bool
	var retentionDays int
	err := tx.QueryRow(ctx, `
		SELECT enabled, retention_days
		FROM history_preferences
		WHERE user_id=$1::uuid
		FOR SHARE`, ownerID,
	).Scan(&enabled, &retentionDays)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !enabled) {
		return nil
	}
	if err != nil {
		return err
	}
	if historyMaxDays < location.MinHistoryRetentionDays || historyMaxDays > location.MaxHistoryRetentionDays {
		historyMaxDays = location.DefaultHistoryRetentionMaxDays
	}
	if retentionDays > historyMaxDays {
		retentionDays = historyMaxDays
	}

	var tripID *string
	if motion == location.MotionMoving || motion == location.MotionStationary {
		var previousTrip pgtype.Text
		var previousAt pgtype.Timestamptz
		var previousMotion string
		previousErr := tx.QueryRow(ctx, `
			SELECT sample.trip_id::text, sample.recorded_at, sample.motion_state
			FROM location_samples sample
			JOIN devices device
			  ON device.id=sample.device_id AND device.user_id=sample.owner_id
			WHERE sample.owner_id=$1::uuid AND sample.device_id=$2::uuid
			  AND sample.expires_at > $3::timestamptz
			  AND sample.recorded_at > $3::timestamptz - ($4::integer * interval '1 day')
			  AND device.status='active' AND device.is_primary
			ORDER BY sample.recorded_at DESC, sample.id DESC
			LIMIT 1
			FOR UPDATE OF sample`,
			ownerID, input.DeviceID, receivedAt, historyMaxDays,
		).Scan(&previousTrip, &previousAt, &previousMotion)
		if previousErr != nil && !errors.Is(previousErr, pgx.ErrNoRows) {
			return previousErr
		}
		if previousErr == nil && previousTrip.Valid && previousAt.Valid {
			gap := input.RecordedAt.Sub(previousAt.Time)
			if gap > 0 && gap <= location.HistoryTripBreakThreshold &&
				previousMotion == string(location.MotionMoving) {
				value := previousTrip.String
				tripID = &value
			}
		}
		if motion == location.MotionMoving && tripID == nil {
			var id string
			if err = tx.QueryRow(ctx, `
				INSERT INTO trips (owner_id, created_at)
				VALUES ($1::uuid, $2::timestamptz)
				RETURNING id::text`, ownerID, input.RecordedAt,
			).Scan(&id); err != nil {
				return err
			}
			tripID = &id
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO location_samples (
			owner_id, device_id, trip_id, location, accuracy_m,
			recorded_at, received_at, expires_at, motion_state, client_event_id
		) VALUES (
			$1::uuid, $2::uuid, $3::uuid,
			ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography, $6,
			$7::timestamptz, $8::timestamptz,
			$7::timestamptz + ($9::integer * interval '1 day'), $10, $11::uuid
		)`,
		ownerID, input.DeviceID, tripID, input.Longitude, input.Latitude, input.AccuracyM,
		input.RecordedAt, receivedAt, retentionDays, string(motion), input.ClientEventID,
	)
	return err
}

func readPreviousLocation(ctx context.Context, tx pgx.Tx, deviceID string) (*location.PreviousMotion, error) {
	var previous location.PreviousMotion
	var movingStarted, stationaryStarted pgtype.Timestamptz
	err := tx.QueryRow(ctx, `
		SELECT recorded_at, accuracy_m, moving_sample_count,
		       moving_window_started_at, stationary_sample_count,
		       stationary_window_started_at
		FROM latest_locations
		WHERE device_id=$1::uuid
		FOR UPDATE`, deviceID,
	).Scan(
		&previous.RecordedAt, &previous.AccuracyM, &previous.MovingSampleCount,
		&movingStarted, &previous.StationarySampleCount, &stationaryStarted,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if movingStarted.Valid {
		value := movingStarted.Time.UTC()
		previous.MovingWindowStartedAt = &value
	}
	if stationaryStarted.Valid {
		value := stationaryStarted.Time.UTC()
		previous.StationaryWindowStartedAt = &value
	}
	previous.RecordedAt = previous.RecordedAt.UTC()
	return &previous, nil
}

func insertLocationDedup(ctx context.Context, tx pgx.Tx, ownerID string, input location.IngestInput, receivedAt time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO location_ingest_dedup (
			device_id, owner_id, client_event_id, recorded_at, received_at
		) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5)`,
		input.DeviceID, ownerID, input.ClientEventID, input.RecordedAt, receivedAt,
	)
	return err
}

func (s Store) CleanupExpiredLocations(ctx context.Context, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `
		WITH expired AS (
			DELETE FROM latest_locations
			WHERE recorded_at <= $1::timestamptz - interval '24 hours'
			RETURNING owner_id
		)
		INSERT INTO realtime_outbox (event_type, owner_id, created_at)
		SELECT 'location.changed', owner_id, $1::timestamptz FROM expired`, now.UTC()); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		DELETE FROM location_ingest_dedup WHERE received_at <= $1::timestamptz - interval '24 hours'`, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
