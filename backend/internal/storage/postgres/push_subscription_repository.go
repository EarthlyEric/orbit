package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/push"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) ListPushSubscriptions(ctx context.Context, userID string) ([]push.Subscription, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT p.endpoint, p.p256dh, p.auth
		FROM push_subscriptions p
		JOIN devices d ON d.id = p.device_id
		WHERE p.user_id=$1::uuid AND d.status='active'
		ORDER BY p.updated_at DESC, p.device_id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]push.Subscription, 0)
	for rows.Next() {
		var item push.Subscription
		if err = rows.Scan(&item.Endpoint, &item.P256dh, &item.Auth); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) DeletePushSubscription(ctx context.Context, userID, endpoint string) error {
	_, err := s.Pool.Exec(ctx, `
		DELETE FROM push_subscriptions
		WHERE user_id=$1::uuid AND endpoint=$2`,
		userID, endpoint,
	)
	return err
}

func (s Store) UpsertPushSubscription(
	ctx context.Context,
	principal auth.Principal,
	deviceID string,
	input push.SubscriptionInput,
	now time.Time,
) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = authorizePushDevice(ctx, tx, principal, deviceID, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO push_subscriptions (device_id, user_id, endpoint, p256dh, auth, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $6)
		ON CONFLICT (device_id) DO UPDATE
		SET user_id=EXCLUDED.user_id,
		    endpoint=EXCLUDED.endpoint,
		    p256dh=EXCLUDED.p256dh,
		    auth=EXCLUDED.auth,
		    updated_at=EXCLUDED.updated_at`,
		deviceID, principal.UserID, input.Endpoint, input.P256dh, input.Auth, now.UTC(),
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return push.ErrSubscriptionConflict
		}
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) DeletePushSubscriptionForDevice(
	ctx context.Context,
	principal auth.Principal,
	deviceID string,
	now time.Time,
) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = authorizePushDevice(ctx, tx, principal, deviceID, now); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		DELETE FROM push_subscriptions
		WHERE device_id=$1::uuid AND user_id=$2::uuid`,
		deviceID, principal.UserID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return push.ErrSubscriptionNotFound
	}
	return tx.Commit(ctx)
}

func authorizePushDevice(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.Principal,
	deviceID string,
	now time.Time,
) error {
	if principal.DeviceID == nil || !strings.EqualFold(*principal.DeviceID, deviceID) {
		return push.ErrSubscriptionForbidden
	}
	var userStatus string
	var userRevision int64
	if err := tx.QueryRow(ctx, `
		SELECT status, auth_revision
		FROM users
		WHERE id=$1::uuid
		FOR UPDATE`,
		principal.UserID,
	).Scan(&userStatus, &userRevision); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrUnauthenticated
		}
		return err
	}
	if userStatus != "active" {
		return auth.ErrUnauthenticated
	}
	var sessionDevice pgtype.Text
	var sessionRevision int64
	var accessExpiry, sessionExpiry time.Time
	var revokedAt pgtype.Timestamptz
	if err := tx.QueryRow(ctx, `
		SELECT device_id::text, auth_revision, access_expires_at, expires_at, revoked_at
		FROM sessions
		WHERE id=$1::uuid AND user_id=$2::uuid
		FOR UPDATE`,
		principal.SessionID, principal.UserID,
	).Scan(&sessionDevice, &sessionRevision, &accessExpiry, &sessionExpiry, &revokedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrUnauthenticated
		}
		return err
	}
	if !sessionDevice.Valid || !strings.EqualFold(sessionDevice.String, deviceID) ||
		revokedAt.Valid || !accessExpiry.After(now) || !sessionExpiry.After(now) ||
		sessionRevision != userRevision {
		return auth.ErrUnauthenticated
	}
	var status string
	if err := tx.QueryRow(ctx, `
		SELECT status
		FROM devices
		WHERE id=$1::uuid AND user_id=$2::uuid
		FOR UPDATE`,
		deviceID, principal.UserID,
	).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return push.ErrSubscriptionNotFound
		}
		return err
	}
	if status != "active" {
		return push.ErrSubscriptionConflict
	}
	return nil
}
