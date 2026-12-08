package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/notification"
	"example.com/orbit/backend/internal/social"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) ListNotifications(ctx context.Context, recipientID string, limit int) (notification.Page, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, kind, place_alias, message_key, created_at, read_at,
		       CASE WHEN kind IN ('viewer_password_reset', 'viewer_password_reset_paused') THEN actor_id::text END
		FROM notifications
		WHERE recipient_id=$1::uuid AND expires_at > now()
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, recipientID, limit)
	if err != nil {
		return notification.Page{}, err
	}
	defer rows.Close()
	page := notification.Page{Items: make([]notification.Item, 0)}
	for rows.Next() {
		item, scanErr := scanNotification(rows)
		if scanErr != nil {
			return notification.Page{}, scanErr
		}
		page.Items = append(page.Items, item)
	}
	if err = rows.Err(); err != nil {
		return notification.Page{}, err
	}
	return page, nil
}

func (s Store) MarkNotificationRead(
	ctx context.Context,
	recipientID, notificationID string,
	now time.Time,
) (notification.Item, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return notification.Item{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanNotification(tx.QueryRow(ctx, `
		UPDATE notifications
		SET read_at=COALESCE(read_at, $3::timestamptz)
		WHERE id=$1::uuid AND recipient_id=$2::uuid AND expires_at > $3::timestamptz
		RETURNING id::text, kind, place_alias, message_key, created_at, read_at,
		          CASE WHEN kind IN ('viewer_password_reset', 'viewer_password_reset_paused') THEN actor_id::text END`,
		notificationID, recipientID, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.Item{}, notification.ErrNotFound
	}
	if err != nil {
		return notification.Item{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE sos_event_recipients
		SET status='recipient_viewed', updated_at=$2::timestamptz
		WHERE notification_id=$1::uuid`, notificationID, now.UTC()); err != nil {
		return notification.Item{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return notification.Item{}, err
	}
	return item, nil
}

func (s Store) AcknowledgeNotification(
	ctx context.Context,
	recipientID, notificationID string,
	now time.Time,
) error {
	var acknowledgedID string
	err := s.Pool.QueryRow(ctx, `
		UPDATE notifications
		SET push_status=CASE WHEN push_status='queued' THEN 'accepted' ELSE push_status END
		WHERE id=$1::uuid AND recipient_id=$2::uuid AND expires_at > $3::timestamptz
		RETURNING id::text`,
		notificationID, recipientID, now.UTC()).Scan(&acknowledgedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		UPDATE sos_event_recipients
		SET status='provider_accepted', updated_at=$3::timestamptz
		WHERE notification_id=$1::uuid
		  AND recipient_id=$2::uuid
		  AND status='server_received'`,
		notificationID, recipientID, now.UTC())
	return err
}

func (s Store) CreateSOS(
	ctx context.Context,
	ownerID string,
	input notification.SOSInput,
	now time.Time,
) (notification.SOSReceipt, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	defer tx.Rollback(ctx)
	var ownerStatus string
	if err = tx.QueryRow(ctx, `SELECT status FROM users WHERE id=$1::uuid FOR UPDATE`, ownerID).Scan(&ownerStatus); errors.Is(err, pgx.ErrNoRows) ||
		(err == nil && ownerStatus != "active") {
		return notification.SOSReceipt{}, notification.ErrForbidden
	}
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	var recent int
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM sos_events
		WHERE owner_id=$1::uuid AND created_at > $2::timestamptz - interval '1 hour'`,
		ownerID, now.UTC()).Scan(&recent); err != nil {
		return notification.SOSReceipt{}, err
	}
	if recent >= 3 {
		return notification.SOSReceipt{}, notification.ErrRateLimited
	}
	for _, recipientID := range input.RecipientIDs {
		var eligible bool
		err = tx.QueryRow(ctx, `
			SELECT true
			FROM users owner
			JOIN users recipient ON recipient.id=$2::uuid AND recipient.status='active'
			JOIN friendships friendship
			  ON friendship.status='accepted' AND friendship.blocked_by IS NULL
			 AND ((friendship.requester_id=owner.id AND friendship.addressee_id=recipient.id)
			   OR (friendship.addressee_id=owner.id AND friendship.requester_id=recipient.id))
			WHERE owner.id=$1::uuid AND owner.status='active'
			FOR UPDATE OF owner, recipient, friendship`, ownerID, recipientID).Scan(&eligible)
		if errors.Is(err, pgx.ErrNoRows) || !eligible {
			return notification.SOSReceipt{}, notification.ErrForbidden
		}
		if err != nil {
			return notification.SOSReceipt{}, err
		}
	}

	var sosID string
	err = tx.QueryRow(ctx, `
		INSERT INTO sos_events (owner_id, message_key, created_at, expires_at)
		VALUES ($1::uuid, $2, $3::timestamptz, $4::timestamptz)
		RETURNING id::text`,
		ownerID, string(input.MessageKey), now.UTC(), now.UTC().Add(24*time.Hour),
	).Scan(&sosID)
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	receipt := notification.SOSReceipt{
		ID:              sosID,
		Status:          "server_received",
		Recipients:      make([]notification.SOSRecipient, 0, len(input.RecipientIDs)),
		NotificationIDs: make(map[string]string, len(input.RecipientIDs)),
	}
	for _, recipientID := range input.RecipientIDs {
		var notificationID string
		err = tx.QueryRow(ctx, `
			INSERT INTO notifications (
				recipient_id, actor_id, kind, message_key, reference_id, created_at, expires_at
			) VALUES ($1::uuid, $2::uuid, 'sos', $3, $4::uuid, $5::timestamptz, $6::timestamptz)
			RETURNING id::text`,
			recipientID, ownerID, string(input.MessageKey), sosID, now.UTC(), now.UTC().Add(30*24*time.Hour),
		).Scan(&notificationID)
		if err != nil {
			return notification.SOSReceipt{}, err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO sos_event_recipients (sos_id, recipient_id, notification_id, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::timestamptz, $4::timestamptz)`,
			sosID, recipientID, notificationID, now.UTC()); err != nil {
			return notification.SOSReceipt{}, err
		}
		if err = insertNotificationOutbox(ctx, tx, ownerID, recipientID, notificationID, now); err != nil {
			return notification.SOSReceipt{}, err
		}
		receipt.NotificationIDs[recipientID] = notificationID
		receipt.Recipients = append(receipt.Recipients, notification.SOSRecipient{
			UserID: recipientID, Status: "server_received",
		})
	}
	if err = tx.Commit(ctx); err != nil {
		return notification.SOSReceipt{}, err
	}
	return receipt, nil
}

func (s Store) GetSOSStatus(ctx context.Context, ownerID, sosID string) (notification.SOSReceipt, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	defer tx.Rollback(ctx)
	var receipt notification.SOSReceipt
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM sos_events
		WHERE id=$1::uuid AND owner_id=$2::uuid AND expires_at > now()`,
		sosID, ownerID).Scan(&receipt.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return notification.SOSReceipt{}, notification.ErrNotFound
	}
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	receipt.Status = "server_received"
	receipt.Recipients = make([]notification.SOSRecipient, 0)
	rows, err := tx.Query(ctx, `
		SELECT recipient_id::text, status
		FROM sos_event_recipients
		WHERE sos_id=$1::uuid
		ORDER BY recipient_id`, sosID)
	if err != nil {
		return notification.SOSReceipt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item notification.SOSRecipient
		if err = rows.Scan(&item.UserID, &item.Status); err != nil {
			return notification.SOSReceipt{}, err
		}
		receipt.Recipients = append(receipt.Recipients, item)
	}
	if err = rows.Err(); err != nil {
		return notification.SOSReceipt{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return notification.SOSReceipt{}, err
	}
	return receipt, nil
}

func (s Store) SendQuickMessage(
	ctx context.Context,
	senderID string,
	recipientID string,
	input notification.QuickMessageInput,
	now time.Time,
) (notification.Item, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return notification.Item{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockActiveUsers(ctx, tx, senderID, recipientID); err != nil {
		if errors.Is(err, social.ErrNotFound) {
			return notification.Item{}, notification.ErrForbidden
		}
		return notification.Item{}, err
	}
	var eligible bool
	err = tx.QueryRow(ctx, `
		SELECT true FROM friendships
		WHERE pair_key=$1 AND status='accepted' AND blocked_by IS NULL
		FOR UPDATE`, friendshipPairKey(senderID, recipientID)).Scan(&eligible)
	if errors.Is(err, pgx.ErrNoRows) || !eligible {
		return notification.Item{}, notification.ErrForbidden
	}
	if err != nil {
		return notification.Item{}, err
	}
	var recent int
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM notifications
		WHERE actor_id=$1::uuid AND kind='quick_message'
		  AND created_at > $2::timestamptz - interval '1 hour'`,
		senderID, now.UTC()).Scan(&recent); err != nil {
		return notification.Item{}, err
	}
	if recent >= 30 {
		return notification.Item{}, notification.ErrRateLimited
	}
	item, err := scanNotification(tx.QueryRow(ctx, `
		INSERT INTO notifications (
			recipient_id, actor_id, kind, message_key, created_at, expires_at
		) VALUES ($1::uuid, $2::uuid, 'quick_message', $3, $4::timestamptz, $5::timestamptz)
		RETURNING id::text, kind, place_alias, message_key, created_at, read_at,
		          CASE WHEN kind IN ('viewer_password_reset', 'viewer_password_reset_paused') THEN actor_id::text END`,
		recipientID, senderID, string(input.MessageKey), now.UTC(), now.UTC().Add(30*24*time.Hour)))
	if err != nil {
		return notification.Item{}, err
	}
	if err = insertNotificationOutbox(ctx, tx, senderID, recipientID, item.ID, now); err != nil {
		return notification.Item{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return notification.Item{}, err
	}
	return item, nil
}

func (s Store) CleanupExpiredNotifications(ctx context.Context, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM notifications WHERE expires_at <= $1::timestamptz`, now.UTC()); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sos_events WHERE expires_at <= $1::timestamptz`, now.UTC()); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM geofence_events WHERE occurred_at <= $1::timestamptz - interval '90 days'`, now.UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) EnqueuePushDelivery(
	ctx context.Context,
	recipientID, notificationID string,
	now time.Time,
) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO notification_push_deliveries (
			notification_id, recipient_id, available_at, expires_at
		)
		SELECT id, recipient_id, $3::timestamptz, expires_at
		FROM notifications
		WHERE id=$1::uuid AND recipient_id=$2::uuid AND expires_at > $3::timestamptz
		ON CONFLICT (notification_id) DO NOTHING`,
		notificationID, recipientID, now.UTC())
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		UPDATE notifications
		SET push_status='queued'
		WHERE id=$1::uuid AND recipient_id=$2::uuid
		  AND expires_at > $3::timestamptz
		  AND push_status <> 'accepted'`,
		notificationID, recipientID, now.UTC())
	return err
}

func (s Store) ClaimPushDeliveries(
	ctx context.Context,
	now, lockedUntil time.Time,
	limit int,
) ([]notification.PushDelivery, error) {
	if limit < 1 {
		return []notification.PushDelivery{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		WITH candidates AS (
			SELECT notification_id
			FROM notification_push_deliveries
			WHERE delivered_at IS NULL
			  AND failed_at IS NULL
			  AND expires_at > $1::timestamptz
			  AND available_at <= $1::timestamptz
			  AND (locked_until IS NULL OR locked_until <= $1::timestamptz)
			ORDER BY available_at, notification_id
			FOR UPDATE SKIP LOCKED
			LIMIT $3
		)
		UPDATE notification_push_deliveries AS deliveries
		SET locked_until=$2::timestamptz,
		    attempts=deliveries.attempts + 1,
		    updated_at=$1::timestamptz
		FROM candidates
		WHERE deliveries.notification_id=candidates.notification_id
		RETURNING deliveries.notification_id::text,
		          deliveries.recipient_id::text,
		          deliveries.attempts,
		          deliveries.expires_at`,
		now.UTC(), lockedUntil.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deliveries := make([]notification.PushDelivery, 0)
	for rows.Next() {
		var delivery notification.PushDelivery
		if err := rows.Scan(
			&delivery.NotificationID,
			&delivery.RecipientID,
			&delivery.Attempts,
			&delivery.ExpiresAt,
		); err != nil {
			return nil, err
		}
		delivery.ExpiresAt = delivery.ExpiresAt.UTC()
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return deliveries, nil
}

func (s Store) CompletePushDelivery(ctx context.Context, notificationID string, deliveredAt time.Time) error {
	_, err := s.Pool.Exec(ctx, `
		UPDATE notification_push_deliveries
		SET delivered_at=$2::timestamptz, locked_until=NULL, updated_at=$2::timestamptz
		WHERE notification_id=$1::uuid`,
		notificationID, deliveredAt.UTC())
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		UPDATE notifications
		SET push_status='accepted'
		WHERE id=$1::uuid`,
		notificationID)
	return err
}

func (s Store) ReleasePushDelivery(
	ctx context.Context,
	notificationID string,
	nextAttemptAt time.Time,
	failed bool,
) error {
	status := "queued"
	if failed {
		status = "failed"
	}
	_, err := s.Pool.Exec(ctx, `
		UPDATE notification_push_deliveries
		SET available_at=$2::timestamptz,
		    locked_until=NULL,
		    failed_at=CASE WHEN $3::boolean THEN $2::timestamptz ELSE failed_at END,
		    updated_at=$2::timestamptz
		WHERE notification_id=$1::uuid`,
		notificationID, nextAttemptAt.UTC(), failed)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		UPDATE notifications
		SET push_status=$2
		WHERE id=$1::uuid`,
		notificationID, status)
	return err
}

func (s Store) CleanupPushDeliveries(ctx context.Context, now time.Time) error {
	_, err := s.Pool.Exec(ctx, `
		DELETE FROM notification_push_deliveries
		WHERE expires_at <= $1::timestamptz
		   OR delivered_at <= $1::timestamptz - interval '7 days'
		   OR failed_at <= $1::timestamptz - interval '7 days'`,
		now.UTC())
	return err
}

func (s Store) PushQueueDepth(ctx context.Context, now time.Time) (int, error) {
	var depth int
	err := s.Pool.QueryRow(ctx, `
		SELECT count(*)
		FROM notification_push_deliveries
		WHERE delivered_at IS NULL
		  AND failed_at IS NULL
		  AND expires_at > $1::timestamptz`, now.UTC()).Scan(&depth)
	return depth, err
}

type notificationRow interface {
	Scan(...any) error
}

func scanNotification(row notificationRow) (notification.Item, error) {
	var item notification.Item
	var alias, messageKey pgtype.Text
	var readAt pgtype.Timestamptz
	var subject pgtype.Text
	if err := row.Scan(
		&item.ID, &item.Kind, &alias, &messageKey, &item.CreatedAt, &readAt, &subject,
	); err != nil {
		return notification.Item{}, err
	}
	if alias.Valid {
		item.PlaceAlias = alias.String
	}
	if messageKey.Valid {
		item.MessageKey = notification.MessageKey(messageKey.String)
	}
	if subject.Valid {
		item.SubjectUserID = subject.String
	}
	item.CreatedAt = item.CreatedAt.UTC()
	if readAt.Valid {
		value := readAt.Time.UTC()
		item.ReadAt = &value
	}
	return item, nil
}
