package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/place"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) ListOwnedPlaces(ctx context.Context, ownerID string) ([]place.Place, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT p.id::text, p.name, p.icon_key,
		       ST_Y(p.center::geometry), ST_X(p.center::geometry),
		       p.radius_m, p.priority, p.enabled, p.created_at, p.updated_at
		FROM places p
		JOIN users owner ON owner.id=p.owner_id AND owner.status='active'
		WHERE p.owner_id=$1::uuid
		ORDER BY p.priority, p.name, p.id
		LIMIT $2`, ownerID, place.MaxPlacesPerOwner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]place.Place, 0)
	for rows.Next() {
		var item place.Place
		var icon string
		if err = rows.Scan(
			&item.ID, &item.Name, &icon, &item.Latitude, &item.Longitude,
			&item.RadiusM, &item.Priority, &item.Enabled, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		item.IconKey = place.IconKey(icon)
		item.CreatedAt = item.CreatedAt.UTC()
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) CreateOwnedPlace(ctx context.Context, ownerID string, input place.CreateInput, now time.Time) (place.Place, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return place.Place{}, err
	}
	defer tx.Rollback(ctx)
	var ownerStatus string
	if err = tx.QueryRow(ctx, `
		SELECT status FROM users WHERE id=$1::uuid FOR UPDATE`, ownerID,
	).Scan(&ownerStatus); errors.Is(err, pgx.ErrNoRows) || (err == nil && ownerStatus != "active") {
		return place.Place{}, place.ErrNotFound
	}
	if err != nil {
		return place.Place{}, err
	}
	var count int
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM places WHERE owner_id=$1::uuid`, ownerID,
	).Scan(&count); err != nil {
		return place.Place{}, err
	}
	if count >= place.MaxPlacesPerOwner {
		return place.Place{}, place.ErrLimitReached
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	item, err := scanPlace(tx.QueryRow(ctx, `
		INSERT INTO places (owner_id, name, icon_key, center, radius_m, priority, enabled, created_at, updated_at)
		VALUES ($1::uuid, $2, $3, ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography, $6, $7, $8, $9, $9)
		RETURNING id::text, name, icon_key,
		          ST_Y(center::geometry), ST_X(center::geometry),
		          radius_m, priority, enabled, created_at, updated_at`,
		ownerID, input.Name, string(input.IconKey), input.Longitude, input.Latitude,
		input.RadiusM, input.Priority, enabled, now.UTC(),
	))
	if err != nil {
		if isUniqueViolation(err) {
			return place.Place{}, place.ErrInvalidInput
		}
		return place.Place{}, err
	}
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, now); err != nil {
		return place.Place{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return place.Place{}, err
	}
	return item, nil
}

func (s Store) UpdateOwnedPlace(ctx context.Context, ownerID, placeID string, input place.UpdateInput, now time.Time) (place.Place, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return place.Place{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanPlace(tx.QueryRow(ctx, `
		SELECT id::text, name, icon_key,
		       ST_Y(center::geometry), ST_X(center::geometry),
		       radius_m, priority, enabled, created_at, updated_at
		FROM places
		WHERE id=$1::uuid AND owner_id=$2::uuid
		FOR UPDATE`, placeID, ownerID,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return place.Place{}, place.ErrNotFound
	}
	if err != nil {
		return place.Place{}, err
	}
	oldLatitude, oldLongitude, oldRadius, oldEnabled := item.Latitude, item.Longitude, item.RadiusM, item.Enabled
	if input.Name != nil {
		item.Name = *input.Name
	}
	if input.IconKey != nil {
		item.IconKey = *input.IconKey
	}
	if input.Latitude != nil && input.Longitude != nil {
		item.Latitude, item.Longitude = *input.Latitude, *input.Longitude
	}
	if input.RadiusM != nil {
		item.RadiusM = *input.RadiusM
	}
	if input.Priority != nil {
		item.Priority = *input.Priority
	}
	if input.Enabled != nil {
		item.Enabled = *input.Enabled
	}
	if _, err = tx.Exec(ctx, `
		UPDATE places
		SET name=$3, icon_key=$4,
		    center=ST_SetSRID(ST_MakePoint($5, $6), 4326)::geography,
		    radius_m=$7, priority=$8, enabled=$9, updated_at=$10
		WHERE id=$1::uuid AND owner_id=$2::uuid`,
		placeID, ownerID, item.Name, string(item.IconKey),
		item.Longitude, item.Latitude, item.RadiusM, item.Priority, item.Enabled, now.UTC(),
	); err != nil {
		if isUniqueViolation(err) {
			return place.Place{}, place.ErrInvalidInput
		}
		return place.Place{}, err
	}
	resetMembership := oldLatitude != item.Latitude || oldLongitude != item.Longitude ||
		oldRadius != item.RadiusM || oldEnabled != item.Enabled
	if resetMembership {
		if _, err = tx.Exec(ctx, `
			UPDATE place_memberships
			SET state='unknown', candidate_state='unknown', candidate_count=0,
			    last_sample_at=NULL, source_device_id=NULL, source_client_event_id=NULL,
			    updated_at=$2::timestamptz
			WHERE place_id=$1::uuid`, placeID, now.UTC()); err != nil {
			return place.Place{}, err
		}
	}
	if oldEnabled && !item.Enabled {
		if _, err = tx.Exec(ctx, `
			UPDATE geofence_subscriptions
			SET enabled=false, updated_at=$2::timestamptz
			WHERE place_id=$1::uuid`, placeID, now.UTC()); err != nil {
			return place.Place{}, err
		}
	}
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, now); err != nil {
		return place.Place{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return place.Place{}, err
	}
	item.UpdatedAt = now.UTC()
	return item, nil
}

func (s Store) DeleteOwnedPlace(ctx context.Context, ownerID, placeID string, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM places WHERE id=$1::uuid AND owner_id=$2::uuid`, placeID, ownerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return place.ErrNotFound
	}
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) ListGeofenceOptions(ctx context.Context, viewerID, ownerID string) ([]place.GeofenceOption, error) {
	tx, err := s.beginAuthorizedGeofenceRead(ctx, viewerID, ownerID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT p.id::text
		FROM places p
		WHERE p.owner_id=$1::uuid AND p.enabled
		ORDER BY p.id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]place.GeofenceOption, 0)
	for rows.Next() {
		var item place.GeofenceOption
		if err = rows.Scan(&item.PlaceID); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) ListGeofenceSubscriptions(ctx context.Context, viewerID, ownerID string) ([]place.GeofenceSubscription, error) {
	tx, err := s.beginAuthorizedGeofenceRead(ctx, viewerID, ownerID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT place_id::text, alias, enabled, updated_at
		FROM geofence_subscriptions
		WHERE viewer_id=$1::uuid AND owner_id=$2::uuid
		ORDER BY updated_at DESC, place_id`, viewerID, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]place.GeofenceSubscription, 0)
	for rows.Next() {
		var item place.GeofenceSubscription
		if err = rows.Scan(&item.PlaceID, &item.Alias, &item.Enabled, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.UpdatedAt = item.UpdatedAt.UTC()
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) beginAuthorizedGeofenceRead(ctx context.Context, viewerID, ownerID string) (pgx.Tx, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, err
	}
	var authorized bool
	err = tx.QueryRow(ctx, `
		SELECT true
		FROM users viewer
		JOIN users owner ON owner.id=$2::uuid AND owner.status='active'
		JOIN friendships f
		  ON f.status='accepted' AND f.blocked_by IS NULL
		 AND ((f.requester_id=viewer.id AND f.addressee_id=owner.id)
		   OR (f.addressee_id=viewer.id AND f.requester_id=owner.id))
		JOIN sharing_grants g
		  ON g.owner_id=owner.id AND g.viewer_id=viewer.id
		 AND g.status='active' AND g.revoked_at IS NULL
		 AND g.can_view_latest AND g.can_receive_geofence
		WHERE viewer.id=$1::uuid AND viewer.status='active'`, viewerID, ownerID).Scan(&authorized)
	if errors.Is(err, pgx.ErrNoRows) || !authorized {
		_ = tx.Rollback(ctx)
		return nil, place.ErrNotFound
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (s Store) PutGeofenceSubscription(
	ctx context.Context,
	viewerID, ownerID, placeID string,
	input place.SubscriptionInput,
	now time.Time,
) (place.GeofenceSubscription, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return place.GeofenceSubscription{}, err
	}
	defer tx.Rollback(ctx)
	var authorized bool
	err = tx.QueryRow(ctx, `
		SELECT true
		FROM users viewer
		JOIN users owner ON owner.id=$2::uuid AND owner.status='active'
		JOIN friendships f
		  ON f.status='accepted' AND f.blocked_by IS NULL
		 AND ((f.requester_id=viewer.id AND f.addressee_id=owner.id)
		   OR (f.addressee_id=viewer.id AND f.requester_id=owner.id))
		JOIN sharing_grants g
		  ON g.owner_id=owner.id AND g.viewer_id=viewer.id
		 AND g.status='active' AND g.revoked_at IS NULL
		 AND g.can_view_latest AND g.can_receive_geofence
		JOIN places p ON p.id=$3::uuid AND p.owner_id=owner.id AND p.enabled
		WHERE viewer.id=$1::uuid AND viewer.status='active'
		FOR UPDATE OF f, g, p`, viewerID, ownerID, placeID,
	).Scan(&authorized)
	if errors.Is(err, pgx.ErrNoRows) || !authorized {
		return place.GeofenceSubscription{}, place.ErrNotFound
	}
	if err != nil {
		return place.GeofenceSubscription{}, err
	}
	var result place.GeofenceSubscription
	err = tx.QueryRow(ctx, `
		INSERT INTO geofence_subscriptions (
			place_id, owner_id, viewer_id, alias, enabled, last_notified_at, created_at, updated_at
		) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $6, $6)
		ON CONFLICT (place_id, viewer_id) DO UPDATE SET
			alias=EXCLUDED.alias,
			enabled=EXCLUDED.enabled,
			last_notified_at=CASE
				WHEN EXCLUDED.enabled AND NOT geofence_subscriptions.enabled
				THEN EXCLUDED.updated_at
				ELSE geofence_subscriptions.last_notified_at
			END,
			updated_at=EXCLUDED.updated_at
		RETURNING place_id::text, alias, enabled, updated_at`,
		placeID, ownerID, viewerID, input.Alias, input.Enabled, now.UTC(),
	).Scan(&result.PlaceID, &result.Alias, &result.Enabled, &result.UpdatedAt)
	if err != nil {
		return place.GeofenceSubscription{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return place.GeofenceSubscription{}, err
	}
	result.UpdatedAt = result.UpdatedAt.UTC()
	return result, nil
}

func (s Store) DeleteGeofenceSubscription(ctx context.Context, viewerID, ownerID, placeID string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE geofence_subscriptions
		SET enabled=false, updated_at=$4::timestamptz
		WHERE viewer_id=$1::uuid AND owner_id=$2::uuid AND place_id=$3::uuid`,
		viewerID, ownerID, placeID, now.UTC())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return place.ErrNotFound
	}
	return nil
}

type placeMembershipRow struct {
	id             string
	radiusMeters   int
	distanceMeters float64
	state          place.Membership
	candidate      place.Membership
	candidateHits  int
	lastSampleAt   *time.Time
}

func processPlaceSample(
	ctx context.Context,
	tx pgx.Tx,
	ownerID string,
	input location.IngestInput,
	receivedAt time.Time,
	cooldownSeconds int,
) error {
	if cooldownSeconds < 30 || cooldownSeconds > 3600 {
		cooldownSeconds = location.DefaultGeofenceCooldown
	}
	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.radius_m,
		       ST_Distance(p.center, ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography),
		       COALESCE(m.state, 'unknown'), COALESCE(m.candidate_state, 'unknown'),
		       COALESCE(m.candidate_count, 0), m.last_sample_at
		FROM places p
		LEFT JOIN place_memberships m ON m.place_id=p.id AND m.owner_id=p.owner_id
		WHERE p.owner_id=$1::uuid AND p.enabled
		ORDER BY p.id
		FOR UPDATE OF p`,
		ownerID, input.Longitude, input.Latitude)
	if err != nil {
		return err
	}
	places := make([]placeMembershipRow, 0)
	for rows.Next() {
		var item placeMembershipRow
		var state, candidate string
		var lastSampleAt pgtype.Timestamptz
		if err = rows.Scan(
			&item.id, &item.radiusMeters, &item.distanceMeters,
			&state, &candidate, &item.candidateHits, &lastSampleAt,
		); err != nil {
			rows.Close()
			return err
		}
		item.state = place.Membership(state)
		item.candidate = place.Membership(candidate)
		if lastSampleAt.Valid {
			value := lastSampleAt.Time.UTC()
			item.lastSampleAt = &value
		}
		places = append(places, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, item := range places {
		decision := place.AdvanceMembership(
			place.MembershipState{
				State: item.state, Candidate: item.candidate,
				CandidateHits: item.candidateHits, LastSampleAt: item.lastSampleAt,
			},
			item.distanceMeters, item.radiusMeters, input.AccuracyM, input.RecordedAt, receivedAt,
		)
		if _, err = tx.Exec(ctx, `
			INSERT INTO place_memberships (
				place_id, owner_id, state, candidate_state, candidate_count,
				last_sample_at, source_device_id, source_client_event_id, updated_at
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::uuid, $8::uuid, $9::timestamptz)
			ON CONFLICT (place_id) DO UPDATE SET
				state=EXCLUDED.state, candidate_state=EXCLUDED.candidate_state,
				candidate_count=EXCLUDED.candidate_count, last_sample_at=EXCLUDED.last_sample_at,
				source_device_id=EXCLUDED.source_device_id,
				source_client_event_id=EXCLUDED.source_client_event_id, updated_at=EXCLUDED.updated_at`,
			item.id, ownerID, string(decision.State), string(decision.Candidate),
			decision.CandidateHits, decision.LastSampleAt, input.DeviceID, input.ClientEventID, receivedAt.UTC(),
		); err != nil {
			return err
		}
		if decision.Transition == "" || !decision.Trusted {
			continue
		}
		var geofenceEventID string
		err = tx.QueryRow(ctx, `
			INSERT INTO geofence_events (
				place_id, owner_id, transition, source_device_id, source_client_event_id, occurred_at
			) VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5::uuid, $6::timestamptz)
			ON CONFLICT (place_id, source_device_id, source_client_event_id, transition) DO NOTHING
			RETURNING id::text`,
			item.id, ownerID, decision.Transition, input.DeviceID, input.ClientEventID, input.RecordedAt.UTC(),
		).Scan(&geofenceEventID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err = createGeofenceNotifications(ctx, tx, ownerID, item.id, geofenceEventID, decision.Transition, cooldownSeconds, receivedAt); err != nil {
			return err
		}
	}
	return nil
}

func createGeofenceNotifications(
	ctx context.Context,
	tx pgx.Tx,
	ownerID, placeID, eventID, transition string,
	cooldownSeconds int,
	now time.Time,
) error {
	rows, err := tx.Query(ctx, `
		SELECT subscription.viewer_id::text, subscription.alias
		FROM geofence_subscriptions subscription
		JOIN users viewer ON viewer.id=subscription.viewer_id AND viewer.status='active'
		JOIN users owner ON owner.id=subscription.owner_id AND owner.status='active'
		JOIN friendships friendship
		  ON friendship.status='accepted' AND friendship.blocked_by IS NULL
		 AND ((friendship.requester_id=owner.id AND friendship.addressee_id=viewer.id)
		   OR (friendship.addressee_id=owner.id AND friendship.requester_id=viewer.id))
		JOIN sharing_grants grant_row
		  ON grant_row.owner_id=owner.id AND grant_row.viewer_id=viewer.id
		 AND grant_row.status='active' AND grant_row.revoked_at IS NULL
		 AND grant_row.can_view_latest AND grant_row.can_receive_geofence
		WHERE subscription.place_id=$1::uuid AND subscription.owner_id=$2::uuid
		  AND subscription.enabled
		  AND (subscription.last_notified_at IS NULL OR
		       subscription.last_notified_at <= $3::timestamptz - ($4::integer * interval '1 second'))
		ORDER BY subscription.viewer_id
		FOR UPDATE OF subscription`, placeID, ownerID, now.UTC(), cooldownSeconds)
	if err != nil {
		return err
	}
	type recipient struct {
		viewerID string
		alias    string
	}
	recipients := make([]recipient, 0)
	for rows.Next() {
		var item recipient
		if err = rows.Scan(&item.viewerID, &item.alias); err != nil {
			rows.Close()
			return err
		}
		recipients = append(recipients, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	kind := "geofence_entered"
	if transition == "exited" {
		kind = "geofence_exited"
	}
	for _, item := range recipients {
		var notificationID string
		err = tx.QueryRow(ctx, `
			INSERT INTO notifications (
				recipient_id, actor_id, kind, place_alias, reference_id, created_at, expires_at
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5::uuid, $6::timestamptz, $7::timestamptz)
			ON CONFLICT (recipient_id, kind, reference_id)
				WHERE kind IN ('geofence_entered', 'geofence_exited') DO NOTHING
			RETURNING id::text`,
			item.viewerID, ownerID, kind, item.alias, eventID, now.UTC(), now.UTC().Add(30*24*time.Hour),
		).Scan(&notificationID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if err = insertNotificationOutbox(ctx, tx, ownerID, item.viewerID, notificationID, now); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `
			UPDATE geofence_subscriptions
			SET last_notified_at=$3::timestamptz, updated_at=$3::timestamptz
			WHERE place_id=$1::uuid AND viewer_id=$2::uuid`,
			placeID, item.viewerID, now.UTC()); err != nil {
			return err
		}
	}
	return nil
}

func disableGeofenceSubscriptions(ctx context.Context, tx pgx.Tx, ownerID, viewerID string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE geofence_subscriptions
		SET enabled=false, updated_at=$3::timestamptz
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		ownerID, viewerID, now.UTC())
	return err
}

func disableGeofenceSubscriptionsForPair(ctx context.Context, tx pgx.Tx, userA, userB string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE geofence_subscriptions
		SET enabled=false, updated_at=$3::timestamptz
		WHERE (owner_id=$1::uuid AND viewer_id=$2::uuid)
		   OR (owner_id=$2::uuid AND viewer_id=$1::uuid)`,
		userA, userB, now.UTC())
	return err
}

type placeRow interface {
	Scan(...any) error
}

func scanPlace(row placeRow) (place.Place, error) {
	var item place.Place
	var icon string
	err := row.Scan(
		&item.ID, &item.Name, &icon, &item.Latitude, &item.Longitude,
		&item.RadiusM, &item.Priority, &item.Enabled, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		return place.Place{}, err
	}
	item.IconKey = place.IconKey(icon)
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	return item, nil
}

func isUniqueViolation(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.Code == "23505"
}

func insertNotificationOutbox(ctx context.Context, tx pgx.Tx, ownerID, viewerID, notificationID string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO realtime_outbox (
			event_type, owner_id, viewer_id, notification_id, created_at
		) VALUES ('notification.created', $1::uuid, $2::uuid, $3::uuid, $4::timestamptz)`,
		ownerID, viewerID, notificationID, now.UTC())
	return err
}
