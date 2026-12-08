package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/location"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) LatestForOwner(ctx context.Context, ownerID string, now time.Time) (*location.LatestRecord, error) {
	record, err := scanLatestLocationRow(s.Pool.QueryRow(ctx, `
		SELECT l.owner_id::text,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.accuracy_m, l.recorded_at, l.received_at, l.motion_state,
		       l.speed_mps, l.speed_accuracy_mps, l.battery_pct, l.is_charging,
		       true, true,
		       current_place.id, current_place.name, current_place.icon_key
		FROM latest_locations l
		JOIN users owner ON owner.id=l.owner_id AND owner.status='active'
		JOIN devices d ON d.id=l.device_id AND d.user_id=l.owner_id
		LEFT JOIN LATERAL (
			SELECT p.id::text, p.name, p.icon_key
			FROM places p
			JOIN place_memberships membership
			  ON membership.place_id=p.id AND membership.owner_id=p.owner_id
			WHERE p.owner_id=l.owner_id AND p.enabled
			  AND membership.state='inside'
			  AND membership.source_device_id=l.device_id
			  AND membership.source_client_event_id=l.client_event_id
			  AND membership.last_sample_at=l.recorded_at
			  AND l.recorded_at > $2::timestamptz - interval '120 seconds'
			  AND l.recorded_at <= $2::timestamptz
			  AND l.accuracy_m <= LEAST(p.radius_m / 2.0, 100.0)
			ORDER BY p.radius_m, p.priority, p.id
			LIMIT 1
		) current_place ON true
		WHERE l.owner_id=$1::uuid AND d.status='active' AND d.is_primary
		  AND l.recorded_at > $2::timestamptz - interval '24 hours'
		LIMIT 1`, ownerID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &record, nil
}

func (s Store) LatestForFriends(ctx context.Context, viewerID string, now time.Time) ([]location.LatestRecord, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT l.owner_id::text,
		       ST_Y(l.location::geometry), ST_X(l.location::geometry),
		       l.accuracy_m, l.recorded_at, l.received_at, l.motion_state,
		       l.speed_mps, l.speed_accuracy_mps, l.battery_pct, l.is_charging,
		       (g.can_view_battery AND d.battery_shared), g.can_view_place,
		       current_place.id, current_place.name, current_place.icon_key
		FROM users viewer
		JOIN sharing_grants g
		  ON g.viewer_id=viewer.id AND g.status='active' AND g.revoked_at IS NULL AND g.can_view_latest
		JOIN users owner
		  ON owner.id=g.owner_id AND owner.status='active'
		JOIN friendships f
		  ON f.status='accepted' AND f.blocked_by IS NULL
		 AND ((f.requester_id=viewer.id AND f.addressee_id=owner.id)
		   OR (f.addressee_id=viewer.id AND f.requester_id=owner.id))
		JOIN devices d
		  ON d.user_id=owner.id AND d.status='active' AND d.is_primary
		JOIN latest_locations l
		  ON l.device_id=d.id AND l.owner_id=owner.id
		LEFT JOIN LATERAL (
			SELECT p.id::text, p.name, p.icon_key
			FROM places p
			JOIN place_memberships membership
			  ON membership.place_id=p.id AND membership.owner_id=p.owner_id
			WHERE g.can_view_place
			  AND p.owner_id=owner.id AND p.enabled
			  AND membership.state='inside'
			  AND membership.source_device_id=l.device_id
			  AND membership.source_client_event_id=l.client_event_id
			  AND membership.last_sample_at=l.recorded_at
			  AND l.recorded_at > $2::timestamptz - interval '120 seconds'
			  AND l.recorded_at <= $2::timestamptz
			  AND l.accuracy_m <= LEAST(p.radius_m / 2.0, 100.0)
			ORDER BY p.radius_m, p.priority, p.id
			LIMIT 1
		) current_place ON true
		WHERE viewer.id=$1::uuid AND viewer.status='active'
		  AND l.recorded_at > $2::timestamptz - interval '24 hours'
		ORDER BY l.received_at DESC, l.owner_id`,
		viewerID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]location.LatestRecord, 0)
	for rows.Next() {
		record, scanErr := scanLatestLocationRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, record)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) CanViewOwner(ctx context.Context, viewerID, ownerID string) (bool, error) {
	var allowed bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM users viewer
			JOIN users owner ON owner.id=$2::uuid AND owner.status='active'
			JOIN friendships f
			  ON f.pair_key=CASE
			       WHEN $1::uuid < $2::uuid THEN $1::text || ':' || $2::text
			       ELSE $2::text || ':' || $1::text
			     END
			 AND f.status='accepted' AND f.blocked_by IS NULL
			JOIN sharing_grants g
			  ON g.owner_id=$2::uuid AND g.viewer_id=$1::uuid
			 AND g.status='active' AND g.revoked_at IS NULL AND g.can_view_latest
			WHERE viewer.id=$1::uuid AND viewer.status='active'
		)`, viewerID, ownerID,
	).Scan(&allowed)
	return allowed, err
}

type locationRow interface {
	Scan(...any) error
}

func scanLatestLocationRow(row locationRow) (location.LatestRecord, error) {
	var record location.LatestRecord
	var motionState string
	var speed, speedAccuracy pgtype.Float8
	var battery pgtype.Int2
	var charging, canViewBattery, canViewPlace pgtype.Bool
	var placeID, placeName, placeIcon pgtype.Text
	if err := row.Scan(
		&record.OwnerID,
		&record.Latitude, &record.Longitude,
		&record.AccuracyM, &record.RecordedAt, &record.ReceivedAt, &motionState,
		&speed, &speedAccuracy, &battery, &charging, &canViewBattery, &canViewPlace,
		&placeID, &placeName, &placeIcon,
	); err != nil {
		return location.LatestRecord{}, err
	}
	record.MotionState = location.MotionState(motionState)
	record.RecordedAt = record.RecordedAt.UTC()
	record.ReceivedAt = record.ReceivedAt.UTC()
	if speed.Valid {
		record.SpeedMPS = &speed.Float64
	}
	if speedAccuracy.Valid {
		record.SpeedAccuracyMPS = &speedAccuracy.Float64
	}
	if battery.Valid {
		value := int(battery.Int16)
		record.BatteryPct = &value
	}
	if charging.Valid {
		value := charging.Bool
		record.IsCharging = &value
	}
	record.CanViewBattery = canViewBattery.Valid && canViewBattery.Bool
	record.CanViewPlace = canViewPlace.Valid && canViewPlace.Bool
	if record.CanViewPlace && placeID.Valid && placeName.Valid && placeIcon.Valid {
		record.CurrentPlace = &location.PlaceSummary{
			ID: placeID.String, Name: placeName.String, IconKey: placeIcon.String,
		}
	}
	return record, nil
}
