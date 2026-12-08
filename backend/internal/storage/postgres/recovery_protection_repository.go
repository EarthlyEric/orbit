package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Post-recovery protections (ADR 0030 §5, ACCOUNT-05), shared by the
// recovery-code, administrator-code and host CLI reset transactions.

const (
	notificationPasswordReset             = "password_reset"
	notificationViewerPasswordReset       = "viewer_password_reset"
	notificationViewerPasswordResetPaused = "viewer_password_reset_paused"
	recoveryNotificationLifetime          = 30 * 24 * time.Hour
)

// inboundGrantRecord is a sharing grant in which the recovered account is the
// viewer; OwnerID is the sharer who is notified.
type inboundGrantRecord = pausedGrantRecord

// RecoveredAt returns users.recovered_at, or nil when the account never
// recovered. Unknown accounts return nil: authentication already rejected them.
func (s Store) RecoveredAt(ctx context.Context, userID string) (*time.Time, error) {
	if !auth.IsCanonicalUUID(userID) {
		return nil, auth.ErrInvalidInput
	}
	var recoveredAt pgtype.Timestamptz
	err := s.Pool.QueryRow(ctx,
		"SELECT recovered_at FROM users WHERE id=$1::uuid", userID,
	).Scan(&recoveredAt)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !recoveredAt.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	value := recoveredAt.Time.UTC()
	return &value, nil
}

// SessionRevocation reports why the session of an access (or refresh) token
// digest was revoked. Only the stored password_reset reason is returned;
// anything else is ErrNotFound so the caller keeps the generic 401.
func (s Store) SessionRevocation(ctx context.Context, tokenHash string, refresh bool) (string, time.Time, error) {
	if tokenHash == "" {
		return "", time.Time{}, auth.ErrNotFound
	}
	column := "access_hash"
	if refresh {
		column = "refresh_hash"
	}
	var reason string
	var revokedAt time.Time
	err := s.Pool.QueryRow(ctx, `
		SELECT revoked_reason, revoked_at FROM sessions
		WHERE `+column+`=$1 AND revoked_reason IS NOT NULL AND revoked_at IS NOT NULL`,
		tokenHash,
	).Scan(&reason, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", time.Time{}, auth.ErrNotFound
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return reason, revokedAt.UTC(), nil
}

// beginPasswordResetProtections must run in the reset transaction before any
// generic session revocation: it starts the cooldown and revokes the live
// sessions with reason password_reset, so their clients receive
// 401 SESSION_REVOKED instead of a bare 401.
func beginPasswordResetProtections(ctx context.Context, tx pgx.Tx, userID string, now time.Time) error {
	if _, err := tx.Exec(ctx,
		"UPDATE users SET recovered_at=$2 WHERE id=$1::uuid", userID, now,
	); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE sessions
		SET revoked_at=$2, revoked_reason='password_reset',
		    access_expires_at=LEAST(access_expires_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		userID, now,
	)
	return err
}

// activeInboundGrants lists the grants whose viewer is userID and that stay
// active through the reset (recovery code and host CLI paths).
func activeInboundGrants(ctx context.Context, tx pgx.Tx, viewerID string) ([]inboundGrantRecord, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, owner_id::text, viewer_id::text, revision
		FROM sharing_grants
		WHERE viewer_id=$1::uuid AND status='active'
		ORDER BY owner_id`,
		viewerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var grants []inboundGrantRecord
	for rows.Next() {
		var record inboundGrantRecord
		if err = rows.Scan(&record.ID, &record.OwnerID, &record.ViewerID, &record.Revision); err != nil {
			return nil, err
		}
		grants = append(grants, record)
	}
	return grants, rows.Err()
}

// notifyPasswordReset writes the inbox notifications of a completed reset and
// queues their opaque pushes in the same transaction:
//   - password_reset to the account itself, whose devices are woken to learn
//     that their sessions ended;
//   - one viewer_password_reset(_paused) per sharer, carrying only the grant
//     reference so the sharer can keep, stop or resume sharing.
//
// No location, Place, username or password data is stored or pushed.
func notifyPasswordReset(
	ctx context.Context,
	tx pgx.Tx,
	userID string,
	grants []inboundGrantRecord,
	paused bool,
	now time.Time,
) error {
	expiresAt := now.Add(recoveryNotificationLifetime)
	var selfID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO notifications (recipient_id, actor_id, kind, created_at, expires_at)
		VALUES ($1::uuid, $1::uuid, $2, $3, $4)
		RETURNING id::text`,
		userID, notificationPasswordReset, now, expiresAt,
	).Scan(&selfID); err != nil {
		return err
	}
	if err := queuePushDelivery(ctx, tx, userID, selfID, now); err != nil {
		return err
	}
	kind := notificationViewerPasswordReset
	if paused {
		kind = notificationViewerPasswordResetPaused
	}
	for _, grant := range grants {
		var notificationID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO notifications (recipient_id, actor_id, kind, reference_id, created_at, expires_at)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5, $6)
			RETURNING id::text`,
			grant.OwnerID, userID, kind, grant.ID, now, expiresAt,
		).Scan(&notificationID); err != nil {
			return err
		}
		if err := insertNotificationOutbox(ctx, tx, userID, grant.OwnerID, notificationID, now); err != nil {
			return err
		}
		if err := queuePushDelivery(ctx, tx, grant.OwnerID, notificationID, now); err != nil {
			return err
		}
	}
	return nil
}

// queuePushDelivery is EnqueuePushDelivery inside an existing transaction.
func queuePushDelivery(ctx context.Context, tx pgx.Tx, recipientID, notificationID string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO notification_push_deliveries (
			notification_id, recipient_id, available_at, expires_at
		)
		SELECT id, recipient_id, $3::timestamptz, expires_at
		FROM notifications
		WHERE id=$2::uuid AND recipient_id=$1::uuid
		ON CONFLICT (notification_id) DO NOTHING`,
		recipientID, notificationID, now,
	)
	return err
}
