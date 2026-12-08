package postgres

import (
	"context"
	"strconv"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func (s Store) ListAdminAuditEvents(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	limit int,
	cursor string,
	now time.Time,
) (auth.AdminAuditPage, error) {
	if !validAdminPrincipal(principal) || now.IsZero() || limit < 1 || limit > 100 {
		return auth.AdminAuditPage{}, auth.ErrInvalidInput
	}
	var cursorID any
	if cursor != "" {
		id, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || id < 1 || strconv.FormatInt(id, 10) != cursor {
			return auth.AdminAuditPage{}, auth.ErrInvalidInput
		}
		cursorID = id
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.AdminAuditPage{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = authorizeAdminAuditReader(ctx, tx, principal, now.UTC()); err != nil {
		return auth.AdminAuditPage{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT id::text, actor_user_id::text, action, target_type, target_id::text,
		       result, request_id, occurred_at
		FROM admin_audit_events
		WHERE ($1::bigint IS NULL OR id < $1::bigint)
		ORDER BY id DESC
		LIMIT $2`, cursorID, limit+1)
	if err != nil {
		return auth.AdminAuditPage{}, err
	}
	defer rows.Close()

	items := make([]auth.AdminAuditEvent, 0, limit+1)
	for rows.Next() {
		var item auth.AdminAuditEvent
		if err = rows.Scan(
			&item.ID, &item.ActorID, &item.Action, &item.TargetType,
			&item.TargetID, &item.Result, &item.RequestID, &item.OccurredAt,
		); err != nil {
			return auth.AdminAuditPage{}, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return auth.AdminAuditPage{}, err
	}
	rows.Close()

	page := auth.AdminAuditPage{Items: items}
	if len(page.Items) > limit {
		nextCursor := page.Items[limit-1].ID
		page.Items = page.Items[:limit]
		page.NextCursor = &nextCursor
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.AdminAuditPage{}, err
	}
	return page, nil
}

var _ auth.AdminAuditRepository = Store{}
