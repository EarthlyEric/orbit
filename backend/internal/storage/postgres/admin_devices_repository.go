package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const adminDeviceRefSQL = `encode(sha256(convert_to(id::text, 'UTF8')), 'hex')`

func (s Store) ListAdminDevices(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	limit int,
	cursor string,
	now time.Time,
) (auth.AdminDevicePage, error) {
	if !validAdminPrincipal(principal) || now.IsZero() ||
		limit < 1 || limit > 100 || !auth.ValidAdminDeviceCursor(cursor) {
		return auth.AdminDevicePage{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.AdminDevicePage{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = authorizeAdminCapabilityActor(
		ctx, tx, principal, now.UTC(), auth.CapabilityAdminDevicesRead, false,
	); err != nil {
		return auth.AdminDevicePage{}, err
	}

	var cursorCreatedAt any
	var cursorDeviceRef any
	if cursor != "" {
		var createdAt time.Time
		err = tx.QueryRow(ctx, `
			SELECT created_at FROM devices
			WHERE `+adminDeviceRefSQL+`=$1`,
			cursor,
		).Scan(&createdAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.AdminDevicePage{}, auth.ErrInvalidInput
		}
		if err != nil {
			return auth.AdminDevicePage{}, err
		}
		cursorCreatedAt = createdAt
		cursorDeviceRef = cursor
	}

	rows, err := tx.Query(ctx, `
		SELECT device_ref, platform, app_version, status, last_seen_at, battery_pct
		FROM (
			SELECT id, `+adminDeviceRefSQL+` AS device_ref, created_at, platform,
			       app_version, status, last_seen_at,
			       CASE WHEN battery_shared THEN battery_pct ELSE NULL END AS battery_pct
			FROM devices
		) AS device_summary
		WHERE ($1::timestamptz IS NULL OR (created_at, device_ref) < ($1::timestamptz, $2::text))
		ORDER BY created_at DESC, device_ref DESC
		LIMIT $3`,
		cursorCreatedAt, cursorDeviceRef, limit+1,
	)
	if err != nil {
		return auth.AdminDevicePage{}, err
	}
	defer rows.Close()

	items := make([]auth.AdminDeviceSummary, 0, limit+1)
	for rows.Next() {
		var item auth.AdminDeviceSummary
		var appVersion pgtype.Text
		var lastSeen pgtype.Timestamptz
		var battery pgtype.Int2
		if err = rows.Scan(
			&item.DeviceRef, &item.Platform, &appVersion, &item.Status,
			&lastSeen, &battery,
		); err != nil {
			return auth.AdminDevicePage{}, err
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
		return auth.AdminDevicePage{}, err
	}

	page := auth.AdminDevicePage{Items: items}
	if len(page.Items) > limit {
		nextCursor := page.Items[limit-1].DeviceRef
		page.Items = page.Items[:limit]
		page.NextCursor = &nextCursor
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.AdminDevicePage{}, err
	}
	return page, nil
}

var _ auth.AdminDeviceRepository = Store{}
