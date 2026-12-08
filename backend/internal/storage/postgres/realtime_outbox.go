package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func insertRealtimeOutbox(
	ctx context.Context,
	tx pgx.Tx,
	eventType, ownerID string,
	viewerID *string,
	grantRevision *int64,
	now time.Time,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO realtime_outbox (
			event_type, owner_id, viewer_id, grant_revision, created_at
		) VALUES ($1, $2::uuid, $3::uuid, $4, $5)`,
		eventType, ownerID, viewerID, grantRevision, now.UTC(),
	)
	return err
}
