package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/realtime"
	"github.com/jackc/pgx/v5"
)

func (s Store) CreateRealtimeTicket(
	ctx context.Context,
	sessionID, userID, instanceID, tokenHash string,
	now, expiresAt time.Time,
) (time.Time, error) {
	if len(tokenHash) != 64 || !expiresAt.After(now) || expiresAt.After(now.Add(realtime.TicketTTL)) {
		return time.Time{}, realtime.ErrUnavailable
	}
	var actualExpiry time.Time
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO realtime_tickets (
			token_hash, session_id, user_id, instance_id, auth_revision, created_at, expires_at
		)
		SELECT $4, s.id, s.user_id, si.instance_id, s.auth_revision, $5,
		       LEAST($6, s.access_expires_at)
		FROM sessions s
		JOIN users u ON u.id=s.user_id AND u.status='active'
		JOIN devices d ON d.id=s.device_id AND d.user_id=s.user_id AND d.status='active'
		JOIN server_instance si ON si.singleton=true AND si.instance_id=$3::uuid
		WHERE s.id=$1::uuid AND s.user_id=$2::uuid
		  AND s.device_id IS NOT NULL
		  AND s.revoked_at IS NULL AND s.expires_at>$5
		  AND s.access_expires_at>$5 AND s.auth_revision=u.auth_revision
		RETURNING expires_at`,
		sessionID, userID, instanceID, tokenHash, now.UTC(), expiresAt.UTC(),
	).Scan(&actualExpiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, realtime.ErrInvalidTicket
	}
	if err != nil {
		return time.Time{}, err
	}
	return actualExpiry.UTC(), nil
}

func (s Store) ConsumeRealtimeTicket(ctx context.Context, tokenHash, instanceID string, now time.Time) (realtime.TicketIdentity, error) {
	var identity realtime.TicketIdentity
	err := s.Pool.QueryRow(ctx, `
		UPDATE realtime_tickets t
		SET consumed_at=$3
		FROM sessions s
		JOIN users u ON u.id=s.user_id AND u.status='active'
		JOIN devices d ON d.id=s.device_id AND d.user_id=s.user_id AND d.status='active'
		WHERE t.token_hash=$1
		  AND t.session_id=s.id AND t.user_id=s.user_id
		  AND t.instance_id=$2::uuid
		  AND t.consumed_at IS NULL AND t.expires_at>$3
		  AND s.revoked_at IS NULL AND s.expires_at>$3
		  AND s.access_expires_at>$3
		  AND s.auth_revision=t.auth_revision AND u.auth_revision=t.auth_revision
		RETURNING t.session_id::text, t.user_id::text, t.instance_id::text, t.auth_revision`,
		tokenHash, instanceID, now.UTC(),
	).Scan(&identity.SessionID, &identity.UserID, &identity.InstanceID, &identity.AuthRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return realtime.TicketIdentity{}, realtime.ErrInvalidTicket
	}
	if err != nil {
		return realtime.TicketIdentity{}, err
	}
	return identity, nil
}

func (s Store) RealtimeSessionActive(ctx context.Context, identity realtime.TicketIdentity, now time.Time) (bool, error) {
	var active bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM sessions s
			JOIN users u ON u.id=s.user_id AND u.status='active'
			JOIN devices d ON d.id=s.device_id AND d.user_id=s.user_id AND d.status='active'
			JOIN server_instance si ON si.singleton=true
			WHERE s.id=$1::uuid AND s.user_id=$2::uuid
			  AND si.instance_id=$3::uuid
			  AND s.auth_revision=$4 AND u.auth_revision=$4
			  AND s.revoked_at IS NULL AND s.expires_at>$5
			  AND s.access_expires_at>$5
		)`,
		identity.SessionID, identity.UserID, identity.InstanceID, identity.AuthRevision, now.UTC(),
	).Scan(&active)
	return active, err
}

func (s Store) ClaimRealtimeOutbox(ctx context.Context, now, leaseUntil time.Time, limit int) ([]realtime.OutboxEvent, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 256 {
		limit = 256
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		WITH candidates AS (
			SELECT event_id
			FROM realtime_outbox
			WHERE published_at IS NULL
			  AND available_at <= $1
			  AND (lease_until IS NULL OR lease_until <= $1)
			ORDER BY available_at, created_at, event_id
			FOR UPDATE SKIP LOCKED
			LIMIT $3
		)
		UPDATE realtime_outbox o
		SET lease_until=$2, attempts=o.attempts+1
		FROM candidates c
		WHERE o.event_id=c.event_id
		RETURNING o.event_id::text, o.event_type, o.owner_id::text,
		          o.viewer_id::text, o.notification_id::text,
		          o.grant_revision, o.created_at, o.attempts`,
		now.UTC(), leaseUntil.UTC(), limit,
	)
	if err != nil {
		return nil, err
	}
	events := make([]realtime.OutboxEvent, 0, limit)
	for rows.Next() {
		var event realtime.OutboxEvent
		var viewerID *string
		var notificationID *string
		var revision *int64
		if err = rows.Scan(
			&event.EventID, &event.EventType, &event.OwnerID, &viewerID,
			&notificationID, &revision, &event.CreatedAt, &event.Attempts,
		); err != nil {
			rows.Close()
			return nil, err
		}
		event.ViewerID = viewerID
		if notificationID != nil {
			event.NotificationID = *notificationID
		}
		event.GrantRevision = revision
		event.CreatedAt = event.CreatedAt.UTC()
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return events, nil
}

func (s Store) MarkRealtimeOutboxPublished(ctx context.Context, eventID string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE realtime_outbox
		SET published_at=$2, lease_until=NULL
		WHERE event_id=$1::uuid AND published_at IS NULL AND lease_until IS NOT NULL`,
		eventID, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return realtime.ErrOutboxLeaseLost
	}
	return nil
}

func (s Store) ReleaseRealtimeOutbox(ctx context.Context, eventID string, availableAt time.Time) error {
	_, err := s.Pool.Exec(ctx, `
		UPDATE realtime_outbox
		SET lease_until=NULL, available_at=$2
		WHERE event_id=$1::uuid AND published_at IS NULL`,
		eventID, availableAt.UTC(),
	)
	return err
}

func (s Store) CleanupRealtimeData(ctx context.Context, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `
		DELETE FROM realtime_tickets
		WHERE expires_at <= $1::timestamptz OR consumed_at <= $1::timestamptz - interval '1 hour'`,
		now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		DELETE FROM realtime_outbox
		WHERE created_at <= $1::timestamptz - interval '7 days'`,
		now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
