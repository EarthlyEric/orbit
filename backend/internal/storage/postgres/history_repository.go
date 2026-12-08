package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/location"
	"github.com/jackc/pgx/v5"
)

func (s Store) HistoryPreferences(ctx context.Context, ownerID string, maxDays int) (location.HistoryPreferences, error) {
	var status string
	var enabled bool
	var retentionDays int
	err := s.Pool.QueryRow(ctx, `
		SELECT owner.status, COALESCE(preference.enabled, false),
		       COALESCE(preference.retention_days, 30)
		FROM users owner
		LEFT JOIN history_preferences preference ON preference.user_id=owner.id
		WHERE owner.id=$1::uuid`, ownerID,
	).Scan(&status, &enabled, &retentionDays)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return location.HistoryPreferences{}, location.ErrHistoryForbidden
	}
	if err != nil {
		return location.HistoryPreferences{}, err
	}
	maxDays = historyMaxDays(maxDays)
	if retentionDays > maxDays {
		retentionDays = maxDays
	}
	return location.HistoryPreferences{
		Enabled: enabled, RetentionDays: retentionDays, MaxRetentionDays: maxDays,
	}, nil
}

func (s Store) SetHistoryPreferences(
	ctx context.Context,
	ownerID string,
	update location.HistoryPreferenceUpdate,
	maxDays int,
	now time.Time,
) (location.HistoryPreferences, error) {
	maxDays = historyMaxDays(maxDays)
	if update.RetentionDays < location.MinHistoryRetentionDays ||
		update.RetentionDays > maxDays {
		return location.HistoryPreferences{}, location.ErrHistoryInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return location.HistoryPreferences{}, err
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, `
		SELECT status
		FROM users
		WHERE id=$1::uuid
		FOR UPDATE`, ownerID,
	).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return location.HistoryPreferences{}, location.ErrHistoryForbidden
	}
	if err != nil {
		return location.HistoryPreferences{}, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO history_preferences (user_id, enabled, retention_days, updated_at)
		VALUES ($1::uuid, $2, $3, $4)
		ON CONFLICT (user_id) DO UPDATE SET
			enabled=EXCLUDED.enabled,
			retention_days=EXCLUDED.retention_days,
			updated_at=EXCLUDED.updated_at`,
		ownerID, update.Enabled, update.RetentionDays, now.UTC(),
	); err != nil {
		return location.HistoryPreferences{}, err
	}

	if update.Enabled {
		// A user-requested increase may extend only samples that have not already
		// expired; deleted history can never be revived by changing preferences.
		if _, err = tx.Exec(ctx, `
			UPDATE location_samples
			SET expires_at=recorded_at + ($3::integer * interval '1 day')
			WHERE owner_id=$1::uuid AND expires_at > $2::timestamptz
			  AND recorded_at > $2::timestamptz - ($4::integer * interval '1 day')`,
			ownerID, now.UTC(), update.RetentionDays, maxDays,
		); err != nil {
			return location.HistoryPreferences{}, err
		}
		if err = pruneHistoryTx(ctx, tx, now, maxDays); err != nil {
			return location.HistoryPreferences{}, err
		}
	} else {
		// Withdrawing consent clears both route samples and their grouping rows.
		if _, err = tx.Exec(ctx, `DELETE FROM location_samples WHERE owner_id=$1::uuid`, ownerID); err != nil {
			return location.HistoryPreferences{}, err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM trips WHERE owner_id=$1::uuid`, ownerID); err != nil {
			return location.HistoryPreferences{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return location.HistoryPreferences{}, err
	}
	return location.HistoryPreferences{
		Enabled: update.Enabled, RetentionDays: update.RetentionDays, MaxRetentionDays: maxDays,
	}, nil
}

func (s Store) ClearHistory(ctx context.Context, ownerID string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var active bool
	err = tx.QueryRow(ctx, `
		SELECT status='active' FROM users WHERE id=$1::uuid FOR UPDATE`, ownerID,
	).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return location.ErrHistoryForbidden
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM location_samples WHERE owner_id=$1::uuid`, ownerID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM trips WHERE owner_id=$1::uuid`, ownerID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) ListHistoryTrips(
	ctx context.Context,
	viewerID, ownerID string,
	query location.HistoryTripQuery,
	cursor *location.HistoryTripCursor,
	now time.Time,
	maxDays int,
) (location.HistoryTripPage, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return location.HistoryTripPage{}, err
	}
	defer tx.Rollback(ctx)
	allowed, err := historyReadAllowed(ctx, tx, viewerID, ownerID)
	if err != nil {
		return location.HistoryTripPage{}, err
	}
	if !allowed {
		return location.HistoryTripPage{}, location.ErrHistoryForbidden
	}
	enabled, err := historyEnabled(ctx, tx, ownerID)
	if err != nil {
		return location.HistoryTripPage{}, err
	}
	page := location.HistoryTripPage{
		Items: []location.HistoryTrip{}, HistoryEnabled: enabled,
	}
	if !enabled {
		return page, tx.Commit(ctx)
	}

	retentionDays, err := effectiveHistoryRetention(ctx, tx, ownerID, maxDays)
	if err != nil {
		return location.HistoryTripPage{}, err
	}
	var cursorAt any
	var cursorID any
	if cursor != nil {
		cursorAt = cursor.StartAt.UTC()
		cursorID = cursor.ID
	}
	rows, err := tx.Query(ctx, `
		WITH candidate_trips AS (
			SELECT DISTINCT sample.trip_id
			FROM location_samples sample
			JOIN devices device
			  ON device.id=sample.device_id AND device.user_id=sample.owner_id
			WHERE sample.owner_id=$1::uuid AND sample.trip_id IS NOT NULL
			  AND sample.recorded_at >= $2::timestamptz
			  AND sample.recorded_at < $3::timestamptz
			  AND sample.recorded_at > $4::timestamptz - ($5::integer * interval '1 day')
			  AND sample.expires_at > $4::timestamptz
			  AND sample.recorded_at <= $4::timestamptz
			  AND device.status='active' AND device.is_primary
		),
		ordered_samples AS (
			SELECT sample.trip_id, sample.recorded_at, sample.location, sample.id,
			       lag(sample.recorded_at) OVER (
			           PARTITION BY sample.trip_id ORDER BY sample.recorded_at, sample.id
			       ) AS previous_at,
			       lag(sample.location) OVER (
			           PARTITION BY sample.trip_id ORDER BY sample.recorded_at, sample.id
			       ) AS previous_location
			FROM location_samples sample
			JOIN candidate_trips candidate ON candidate.trip_id=sample.trip_id
			JOIN devices device
			  ON device.id=sample.device_id AND device.user_id=sample.owner_id
			WHERE sample.owner_id=$1::uuid
			  AND sample.recorded_at > $4::timestamptz - ($5::integer * interval '1 day')
			  AND sample.expires_at > $4::timestamptz
			  AND sample.recorded_at <= $4::timestamptz
			  AND device.status='active' AND device.is_primary
		),
		trip_summaries AS (
			SELECT trip_id, min(recorded_at) AS start_at, max(recorded_at) AS end_at,
			       count(*)::integer AS sample_count,
			       COALESCE(sum(
			           CASE WHEN previous_at IS NOT NULL
			                  AND recorded_at - previous_at <= interval '2 minutes'
			                THEN ST_Distance(location, previous_location)
			                ELSE 0 END
			       ), 0)::double precision AS distance_m,
			       count(*) FILTER (
			           WHERE previous_at IS NOT NULL
			             AND recorded_at - previous_at > interval '2 minutes'
			       )::integer AS gap_count
			FROM ordered_samples
			GROUP BY trip_id
		)
		SELECT trip_id::text, start_at, end_at, distance_m, sample_count, gap_count
		FROM trip_summaries
		WHERE sample_count >= 2 AND distance_m >= $6
		  AND start_at < $3::timestamptz AND end_at >= $2::timestamptz
		  AND ($7::timestamptz IS NULL OR (start_at, trip_id) < ($7::timestamptz, $8::uuid))
		ORDER BY start_at DESC, trip_id DESC
		LIMIT $9`,
		ownerID, query.From.UTC(), query.To.UTC(), now.UTC(), retentionDays,
		location.HistoryMinTripDistanceMeters, cursorAt, cursorID, query.Limit+1,
	)
	if err != nil {
		return location.HistoryTripPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item location.HistoryTrip
		if err = rows.Scan(&item.ID, &item.StartAt, &item.EndAt, &item.DistanceM, &item.SampleCount, &item.GapCount); err != nil {
			return location.HistoryTripPage{}, err
		}
		item.StartAt = item.StartAt.UTC()
		item.EndAt = item.EndAt.UTC()
		page.Items = append(page.Items, item)
	}
	if err = rows.Err(); err != nil {
		return location.HistoryTripPage{}, err
	}
	if len(page.Items) > query.Limit {
		page.HasMore = true
	}
	if err = tx.Commit(ctx); err != nil {
		return location.HistoryTripPage{}, err
	}
	return page, nil
}

func (s Store) ListHistoryRoute(
	ctx context.Context,
	viewerID, ownerID string,
	query location.HistoryRouteQuery,
	cursor *location.HistoryPointCursor,
	now time.Time,
	maxDays int,
) (location.HistoryRoutePage, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return location.HistoryRoutePage{}, err
	}
	defer tx.Rollback(ctx)
	allowed, err := historyReadAllowed(ctx, tx, viewerID, ownerID)
	if err != nil {
		return location.HistoryRoutePage{}, err
	}
	if !allowed {
		return location.HistoryRoutePage{}, location.ErrHistoryForbidden
	}
	enabled, err := historyEnabled(ctx, tx, ownerID)
	if err != nil {
		return location.HistoryRoutePage{}, err
	}
	if !enabled {
		return location.HistoryRoutePage{}, location.ErrHistoryNotFound
	}
	retentionDays, err := effectiveHistoryRetention(ctx, tx, ownerID, maxDays)
	if err != nil {
		return location.HistoryRoutePage{}, err
	}
	if err = historyTripAvailable(ctx, tx, ownerID, query.TripID, now, retentionDays); err != nil {
		return location.HistoryRoutePage{}, err
	}

	var cursorAt any
	var cursorID any
	if cursor != nil {
		cursorAt = cursor.RecordedAt.UTC()
		cursorID = cursor.ID
	}
	rows, err := tx.Query(ctx, `
		WITH ordered_samples AS (
			SELECT sample.id, sample.recorded_at, sample.location, sample.accuracy_m,
			       lag(sample.recorded_at) OVER (
			           ORDER BY sample.recorded_at, sample.id
			       ) AS previous_at
			FROM location_samples sample
			JOIN trips trip
			  ON trip.id=sample.trip_id AND trip.owner_id=sample.owner_id
			JOIN devices device
			  ON device.id=sample.device_id AND device.user_id=sample.owner_id
			WHERE sample.owner_id=$1::uuid AND trip.id=$2::uuid
			  AND sample.recorded_at > $3::timestamptz - ($4::integer * interval '1 day')
			  AND sample.expires_at > $3::timestamptz
			  AND sample.recorded_at <= $3::timestamptz
			  AND device.status='active' AND device.is_primary
		)
		SELECT id::text, recorded_at, ST_Y(location::geometry), ST_X(location::geometry),
		       accuracy_m, COALESCE(recorded_at - previous_at > interval '2 minutes', false)
		FROM ordered_samples
		WHERE ($5::timestamptz IS NULL OR (recorded_at, id) > ($5::timestamptz, $6::uuid))
		ORDER BY recorded_at, id
		LIMIT $7`,
		ownerID, query.TripID, now.UTC(), retentionDays, cursorAt, cursorID, query.Limit+1,
	)
	if err != nil {
		return location.HistoryRoutePage{}, err
	}
	defer rows.Close()
	page := location.HistoryRoutePage{TripID: query.TripID, Points: []location.HistoryPoint{}}
	for rows.Next() {
		var sampleID string
		var point location.HistoryPoint
		if err = rows.Scan(
			&sampleID, &point.RecordedAt, &point.Latitude, &point.Longitude,
			&point.AccuracyM, &point.GapBefore,
		); err != nil {
			return location.HistoryRoutePage{}, err
		}
		point.RecordedAt = point.RecordedAt.UTC()
		point.CursorID = sampleID
		page.Points = append(page.Points, point)
	}
	if err = rows.Err(); err != nil {
		return location.HistoryRoutePage{}, err
	}
	if len(page.Points) > query.Limit {
		page.HasMore = true
	}
	if err = tx.Commit(ctx); err != nil {
		return location.HistoryRoutePage{}, err
	}
	return page, nil
}

func historyReadAllowed(ctx context.Context, tx pgx.Tx, viewerID, ownerID string) (bool, error) {
	var allowed bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM users viewer
			JOIN users owner ON owner.id=$2::uuid AND owner.status='active'
			WHERE viewer.id=$1::uuid AND viewer.status='active'
			  AND (
			    viewer.id=owner.id
			    OR EXISTS (
			      SELECT 1
			      FROM friendships friendship
			      JOIN sharing_grants grant_row
			        ON grant_row.owner_id=owner.id AND grant_row.viewer_id=viewer.id
			       AND grant_row.status='active' AND grant_row.revoked_at IS NULL
			       AND grant_row.can_view_latest AND grant_row.can_view_history
			      JOIN history_preferences preference
			        ON preference.user_id=owner.id AND preference.enabled
			      WHERE friendship.pair_key=CASE
			          WHEN viewer.id < owner.id THEN viewer.id::text || ':' || owner.id::text
			          ELSE owner.id::text || ':' || viewer.id::text
			        END
			        AND friendship.status='accepted' AND friendship.blocked_by IS NULL
			        AND EXISTS (
			          SELECT 1 FROM devices device
			          WHERE device.user_id=owner.id
			            AND device.status='active' AND device.is_primary
			        )
			    )
			  )
		)`, viewerID, ownerID,
	).Scan(&allowed)
	return allowed, err
}

func historyEnabled(ctx context.Context, tx pgx.Tx, ownerID string) (bool, error) {
	var enabled bool
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(preference.enabled, false)
		FROM users owner
		LEFT JOIN history_preferences preference ON preference.user_id=owner.id
		WHERE owner.id=$1::uuid AND owner.status='active'`, ownerID,
	).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, location.ErrHistoryForbidden
	}
	return enabled, err
}

func effectiveHistoryRetention(ctx context.Context, tx pgx.Tx, ownerID string, maxDays int) (int, error) {
	maxDays = historyMaxDays(maxDays)
	var retentionDays int
	err := tx.QueryRow(ctx, `
		SELECT LEAST(COALESCE(preference.retention_days, $2::integer), $2::integer)
		FROM users owner
		LEFT JOIN history_preferences preference ON preference.user_id=owner.id
		WHERE owner.id=$1::uuid AND owner.status='active'`,
		ownerID, maxDays,
	).Scan(&retentionDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, location.ErrHistoryForbidden
	}
	return retentionDays, err
}

func historyTripAvailable(ctx context.Context, tx pgx.Tx, ownerID, tripID string, now time.Time, retentionDays int) error {
	var available bool
	err := tx.QueryRow(ctx, `
		WITH ordered_samples AS (
			SELECT sample.recorded_at, sample.location,
			       lag(sample.recorded_at) OVER (
			           ORDER BY sample.recorded_at, sample.id
			       ) AS previous_at,
			       lag(sample.location) OVER (
			           ORDER BY sample.recorded_at, sample.id
			       ) AS previous_location
			FROM location_samples sample
			JOIN trips trip
			  ON trip.id=sample.trip_id AND trip.owner_id=sample.owner_id
			JOIN devices device
			  ON device.id=sample.device_id AND device.user_id=sample.owner_id
			WHERE sample.owner_id=$1::uuid AND trip.id=$2::uuid
			  AND sample.recorded_at > $3::timestamptz - ($4::integer * interval '1 day')
			  AND sample.expires_at > $3::timestamptz
			  AND sample.recorded_at <= $3::timestamptz
			  AND device.status='active' AND device.is_primary
		),
		summary AS (
			SELECT count(*) AS sample_count,
			       COALESCE(sum(
			           CASE WHEN previous_at IS NOT NULL
			                  AND recorded_at - previous_at <= interval '2 minutes'
			                THEN ST_Distance(location, previous_location)
			                ELSE 0 END
			       ), 0) AS distance_m
			FROM (
				SELECT recorded_at, location, previous_at, previous_location
				FROM ordered_samples
				-- Include current time in the summary so no raw coordinates leave SQL.
			) trip_points
		)
		SELECT sample_count >= 2 AND distance_m >= $5 FROM summary`,
		ownerID, tripID, now.UTC(), retentionDays, location.HistoryMinTripDistanceMeters,
	).Scan(&available)
	if err != nil {
		return err
	}
	if !available {
		return location.ErrHistoryNotFound
	}
	return nil
}

func (s Store) CleanupExpiredHistory(ctx context.Context, now time.Time, maxDays int) error {
	maxDays = historyMaxDays(maxDays)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = pruneHistoryTx(ctx, tx, now.UTC(), maxDays); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func pruneHistoryTx(ctx context.Context, tx pgx.Tx, now time.Time, maxDays int) error {
	if _, err := tx.Exec(ctx, `
		UPDATE location_samples sample
		SET expires_at=LEAST(
			sample.expires_at,
			sample.recorded_at + (LEAST(preference.retention_days, $2::integer) * interval '1 day')
		)
		FROM history_preferences preference
		WHERE preference.user_id=sample.owner_id AND preference.enabled
		  AND sample.expires_at > $1::timestamptz
		  AND sample.recorded_at + (
		      LEAST(preference.retention_days, $2::integer) * interval '1 day'
		  ) < sample.expires_at`,
		now.UTC(), maxDays,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM location_samples sample
		WHERE sample.expires_at <= $1::timestamptz
		   OR sample.recorded_at <= $1::timestamptz - (
		       LEAST(
		           $2::integer,
		           COALESCE((
		               SELECT preference.retention_days
		               FROM history_preferences preference
		               WHERE preference.user_id=sample.owner_id AND preference.enabled
		           ), $2::integer)
		       ) * interval '1 day'
		   )
		   OR NOT EXISTS (
		       SELECT 1 FROM history_preferences preference
		       WHERE preference.user_id=sample.owner_id AND preference.enabled
		   )`,
		now.UTC(), maxDays,
	); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		DELETE FROM trips trip
		WHERE NOT EXISTS (
			SELECT 1 FROM location_samples sample
			WHERE sample.trip_id=trip.id AND sample.owner_id=trip.owner_id
		)`)
	return err
}

func historyMaxDays(value int) int {
	if value < location.MinHistoryRetentionDays || value > location.MaxHistoryRetentionDays {
		return location.DefaultHistoryRetentionMaxDays
	}
	return value
}
