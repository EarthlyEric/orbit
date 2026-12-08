package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/device"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) ListDevices(ctx context.Context, userID string) ([]device.Device, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, name, platform, app_version, is_primary, status,
		       last_seen_at, battery_pct, battery_shared
		FROM devices
		WHERE user_id=$1::uuid
		ORDER BY created_at DESC, id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]device.Device, 0)
	for rows.Next() {
		var item device.Device
		var appVersion pgtype.Text
		var lastSeen pgtype.Timestamptz
		var battery pgtype.Int2
		if err = rows.Scan(
			&item.ID, &item.Name, &item.Platform, &appVersion, &item.IsPrimary,
			&item.Status, &lastSeen, &battery, &item.BatteryShared,
		); err != nil {
			return nil, err
		}
		if appVersion.Valid {
			value := appVersion.String
			item.AppVersion = &value
		}
		if lastSeen.Valid {
			value := lastSeen.Time.UTC()
			item.LastSeenAt = &value
		}
		if battery.Valid {
			value := int(battery.Int16)
			item.BatteryPct = &value
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) RegisterDevice(ctx context.Context, principal auth.Principal, input device.RegisterInput, now time.Time) (device.Device, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return device.Device{}, err
	}
	defer tx.Rollback(ctx)

	var userStatus string
	var userRevision int64
	err = tx.QueryRow(ctx, `
		SELECT status, auth_revision FROM users
		WHERE id=$1::uuid FOR UPDATE`,
		principal.UserID,
	).Scan(&userStatus, &userRevision)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && userStatus != "active") {
		return device.Device{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return device.Device{}, err
	}

	var sessionDevice pgtype.Text
	var sessionRevision int64
	var accessExpiry, sessionExpiry time.Time
	var revokedAt pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		SELECT device_id::text, auth_revision, access_expires_at, expires_at, revoked_at
		FROM sessions
		WHERE id=$1::uuid AND user_id=$2::uuid
		FOR UPDATE`,
		principal.SessionID, principal.UserID,
	).Scan(&sessionDevice, &sessionRevision, &accessExpiry, &sessionExpiry, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) ||
		(err == nil && (revokedAt.Valid || !accessExpiry.After(now) ||
			!sessionExpiry.After(now) || sessionRevision != userRevision)) {
		return device.Device{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return device.Device{}, err
	}
	if sessionDevice.Valid && sessionDevice.String != input.ID {
		return device.Device{}, device.ErrConflict
	}
	if principal.DeviceID != nil && *principal.DeviceID != input.ID {
		return device.Device{}, device.ErrConflict
	}

	var existingOwner, existingStatus string
	err = tx.QueryRow(ctx, `
		SELECT user_id::text, status FROM devices
		WHERE id=$1::uuid FOR UPDATE`,
		input.ID,
	).Scan(&existingOwner, &existingStatus)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		var isPrimary bool
		if err = tx.QueryRow(ctx, `
			SELECT NOT EXISTS (
				SELECT 1 FROM devices
				WHERE user_id=$1::uuid AND status='active' AND is_primary
			)`, principal.UserID,
		).Scan(&isPrimary); err != nil {
			return device.Device{}, err
		}
		var inserted bool
		tag, insertErr := tx.Exec(ctx, `
			INSERT INTO devices (
				id, user_id, name, platform, app_version, is_primary,
				status, last_seen_at
			) VALUES ($1::uuid, $2::uuid, $3, $4, NULLIF($5, ''), $6, 'active', $7)
			ON CONFLICT (id) DO NOTHING`,
			input.ID, principal.UserID, input.Name, input.Platform, input.AppVersion, isPrimary, now,
		)
		if insertErr != nil {
			return device.Device{}, insertErr
		}
		inserted = tag.RowsAffected() == 1
		if !inserted {
			err = tx.QueryRow(ctx, `
				SELECT user_id::text, status FROM devices
				WHERE id=$1::uuid FOR UPDATE`, input.ID,
			).Scan(&existingOwner, &existingStatus)
			if err != nil {
				return device.Device{}, err
			}
			if existingOwner != principal.UserID {
				return device.Device{}, device.ErrForbidden
			}
			if existingStatus != "active" {
				return device.Device{}, device.ErrConflict
			}
			if _, err = tx.Exec(ctx, `
				UPDATE devices SET name=$3, app_version=NULLIF($4, ''),
					last_seen_at=GREATEST(COALESCE(last_seen_at, $5), $5)
				WHERE id=$1::uuid AND user_id=$2::uuid AND status='active'`,
				input.ID, principal.UserID, input.Name, input.AppVersion, now,
			); err != nil {
				return device.Device{}, err
			}
		}
	case err != nil:
		return device.Device{}, err
	case existingOwner != principal.UserID:
		return device.Device{}, device.ErrForbidden
	case existingStatus != "active":
		return device.Device{}, device.ErrConflict
	default:
		if _, err = tx.Exec(ctx, `
			UPDATE devices SET name=$3, app_version=NULLIF($4, ''),
				last_seen_at=GREATEST(COALESCE(last_seen_at, $5), $5)
			WHERE id=$1::uuid AND user_id=$2::uuid AND status='active'`,
			input.ID, principal.UserID, input.Name, input.AppVersion, now,
		); err != nil {
			return device.Device{}, err
		}
	}

	tag, err := tx.Exec(ctx, `
		UPDATE sessions SET device_id=$2::uuid
		WHERE id=$1::uuid AND user_id=$3::uuid
		  AND (device_id IS NULL OR device_id=$2::uuid)`,
		principal.SessionID, input.ID, principal.UserID,
	)
	if err != nil {
		return device.Device{}, err
	}
	if tag.RowsAffected() != 1 {
		return device.Device{}, device.ErrConflict
	}

	result, err := readDevice(ctx, tx, principal.UserID, input.ID)
	if err != nil {
		return device.Device{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return device.Device{}, err
	}
	return result, nil
}

func (s Store) UpdateDevice(ctx context.Context, userID, id string, input device.UpdateInput, now time.Time) (device.Device, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return device.Device{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockActiveDeviceOwner(ctx, tx, userID); err != nil {
		return device.Device{}, err
	}
	var status string
	var wasPrimary, wasBatteryShared bool
	err = tx.QueryRow(ctx, `
		SELECT status, is_primary, battery_shared FROM devices
		WHERE id=$1::uuid AND user_id=$2::uuid
		FOR UPDATE`,
		id, userID,
	).Scan(&status, &wasPrimary, &wasBatteryShared)
	if errors.Is(err, pgx.ErrNoRows) {
		return device.Device{}, device.ErrNotFound
	}
	if err != nil {
		return device.Device{}, err
	}
	if status != "active" {
		return device.Device{}, device.ErrConflict
	}
	if input.IsPrimary != nil && *input.IsPrimary {
		if _, err = tx.Exec(ctx, `
			UPDATE devices SET is_primary=false
			WHERE user_id=$1::uuid AND status='active' AND is_primary AND id<>$2::uuid`,
			userID, id,
		); err != nil {
			return device.Device{}, err
		}
	}
	if _, err = tx.Exec(ctx, `
		UPDATE devices
		SET is_primary=COALESCE($3, is_primary),
		    battery_shared=COALESCE($4, battery_shared),
		    last_seen_at=GREATEST(COALESCE(last_seen_at, $5), $5)
		WHERE id=$1::uuid AND user_id=$2::uuid AND status='active'`,
		id, userID, input.IsPrimary, input.BatteryShared, now,
	); err != nil {
		return device.Device{}, err
	}
	if input.BatteryShared != nil && !*input.BatteryShared {
		if _, err = tx.Exec(ctx, `
			UPDATE latest_locations
			SET battery_pct=NULL, is_charging=NULL
			WHERE device_id=$1::uuid`, id,
		); err != nil {
			return device.Device{}, err
		}
		if _, err = tx.Exec(ctx, `
			UPDATE devices SET battery_pct=NULL
			WHERE id=$1::uuid AND user_id=$2::uuid`, id, userID,
		); err != nil {
			return device.Device{}, err
		}
	}
	visibilityChanged := (input.IsPrimary != nil && *input.IsPrimary != wasPrimary) ||
		(input.BatteryShared != nil && *input.BatteryShared != wasBatteryShared)
	if visibilityChanged {
		if err = insertRealtimeOutbox(ctx, tx, "location.changed", userID, nil, nil, now); err != nil {
			return device.Device{}, err
		}
	}
	result, err := readDevice(ctx, tx, userID, id)
	if err != nil {
		return device.Device{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return device.Device{}, err
	}
	return result, nil
}

func (s Store) RevokeDevice(ctx context.Context, userID, id string, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockActiveDeviceOwner(ctx, tx, userID); err != nil {
		return err
	}
	var deviceStatus string
	err = tx.QueryRow(ctx, `
		SELECT status FROM devices
		WHERE id=$1::uuid AND user_id=$2::uuid
		FOR UPDATE`,
		id, userID,
	).Scan(&deviceStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return device.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE devices
		SET status='revoked', is_primary=false, battery_pct=NULL,
		    battery_shared=false, last_location_ingest_at=NULL
		WHERE id=$1::uuid AND user_id=$2::uuid`,
		id, userID,
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE sessions SET revoked_at=COALESCE(revoked_at, $2)
		WHERE device_id=$1::uuid AND user_id=$3::uuid`,
		id, now, userID,
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_elevations SET revoked_at=COALESCE(revoked_at, $2)
		WHERE session_id IN (
			SELECT id FROM sessions WHERE device_id=$1::uuid AND user_id=$3::uuid
		) AND revoked_at IS NULL`,
		id, now, userID,
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		WITH removed AS (
			DELETE FROM latest_locations
			WHERE device_id=$1::uuid AND owner_id=$2::uuid
			RETURNING owner_id
		)
		INSERT INTO realtime_outbox (event_type, owner_id, created_at)
		SELECT 'location.changed', owner_id, $3::timestamptz FROM removed`,
		id, userID, now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM location_ingest_dedup WHERE device_id=$1::uuid`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockActiveDeviceOwner(ctx context.Context, tx pgx.Tx, userID string) error {
	var status string
	err := tx.QueryRow(ctx, `
		SELECT status FROM users WHERE id=$1::uuid FOR UPDATE`, userID,
	).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return auth.ErrUnauthenticated
	}
	return err
}

func readDevice(ctx context.Context, tx pgx.Tx, userID, id string) (device.Device, error) {
	var result device.Device
	var appVersion pgtype.Text
	var lastSeen pgtype.Timestamptz
	var battery pgtype.Int2
	err := tx.QueryRow(ctx, `
		SELECT id::text, name, platform, app_version, is_primary, status,
		       last_seen_at, battery_pct, battery_shared
		FROM devices WHERE id=$1::uuid AND user_id=$2::uuid`,
		id, userID,
	).Scan(
		&result.ID, &result.Name, &result.Platform, &appVersion,
		&result.IsPrimary, &result.Status, &lastSeen, &battery, &result.BatteryShared,
	)
	if err != nil {
		return device.Device{}, err
	}
	if appVersion.Valid {
		value := appVersion.String
		result.AppVersion = &value
	}
	if lastSeen.Valid {
		value := lastSeen.Time.UTC()
		result.LastSeenAt = &value
	}
	if battery.Valid {
		value := int(battery.Int16)
		result.BatteryPct = &value
	}
	return result, nil
}
