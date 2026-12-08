package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) ListAdminUsers(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	limit int,
	cursor string,
	now time.Time,
) (auth.AdminUserPage, error) {
	if !validAdminPrincipal(principal) || now.IsZero() ||
		limit < 1 || limit > 100 || (cursor != "" && !auth.IsCanonicalUUID(cursor)) {
		return auth.AdminUserPage{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.AdminUserPage{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = authorizeAdminUserStatusActor(ctx, tx, principal, now.UTC(), false); err != nil {
		return auth.AdminUserPage{}, err
	}

	var cursorTime any
	var cursorID any
	if cursor != "" {
		var createdAt time.Time
		err = tx.QueryRow(ctx, `
			SELECT created_at
			FROM users
			WHERE id=$1::uuid AND role='user' AND status <> 'deleted'`,
			cursor,
		).Scan(&createdAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.AdminUserPage{}, auth.ErrInvalidInput
		}
		if err != nil {
			return auth.AdminUserPage{}, err
		}
		cursorTime = createdAt
		cursorID = cursor
	}

	rows, err := tx.Query(ctx, `
		SELECT id::text, display_name, status, can_invite_users, created_at
		FROM users
		WHERE role='user' AND status <> 'deleted'
		  AND ($1::timestamptz IS NULL OR (created_at, id) < ($1::timestamptz, $2::uuid))
		ORDER BY created_at DESC, id DESC
		LIMIT $3`, cursorTime, cursorID, limit+1)
	if err != nil {
		return auth.AdminUserPage{}, err
	}
	defer rows.Close()

	items := make([]auth.AdminUserSummary, 0, limit+1)
	for rows.Next() {
		var item auth.AdminUserSummary
		if err = rows.Scan(
			&item.ID, &item.DisplayName, &item.Status, &item.CanInviteUsers, &item.CreatedAt,
		); err != nil {
			return auth.AdminUserPage{}, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return auth.AdminUserPage{}, err
	}
	rows.Close()

	page := auth.AdminUserPage{Items: items}
	if len(page.Items) > limit {
		nextCursor := page.Items[limit-1].ID
		page.Items = page.Items[:limit]
		page.NextCursor = &nextCursor
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.AdminUserPage{}, err
	}
	return page, nil
}

func (s Store) ChangeAdminUserStatus(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID, nextStatus, reason, requestID string,
	now time.Time,
) error {
	if !validAdminMutationInput(principal, targetID, reason, requestID, now) ||
		!auth.IsCanonicalUUID(targetID) ||
		(nextStatus != "active" && nextStatus != "suspended") {
		return auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return err
	}
	if _, err = authorizeRecentAdminUserStatusMutation(ctx, tx, principal, now.UTC()); err != nil {
		return err
	}

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `
		SELECT role, status
		FROM users
		WHERE id=$1::uuid
		FOR UPDATE`, targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (targetRole != auth.RoleUser || targetStatus == "deleted")) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if targetStatus == nextStatus {
		return auth.ErrConflict
	}
	if targetStatus != "active" && targetStatus != "suspended" {
		return auth.ErrNotFound
	}

	if _, err = tx.Exec(ctx, `
		UPDATE users
		SET status=$2, auth_revision=auth_revision+1, updated_at=$3
		WHERE id=$1::uuid`,
		targetID, nextStatus, now.UTC(),
	); err != nil {
		return err
	}
	if err = revokeAdminMutationCredentials(ctx, tx, targetID, now.UTC()); err != nil {
		return err
	}
	action := "admin.user.suspended"
	if nextStatus == "active" {
		action = "admin.user.reactivated"
	}
	if err = appendAdminAuditEvent(
		ctx, tx, principal.UserID, action, "user", targetID,
		"success", reason, requestID, now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func authorizeRecentAdminUserStatusMutation(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.AdminMutationPrincipal,
	now time.Time,
) (string, error) {
	return authorizeAdminUserStatusActor(ctx, tx, principal, now, true)
}

func authorizeAdminUserStatusActor(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.AdminMutationPrincipal,
	now time.Time,
	requireRecentMFA bool,
) (string, error) {
	return authorizeAdminCapabilityActor(
		ctx, tx, principal, now, auth.CapabilityAdminUserStatusManage, requireRecentMFA,
	)
}

func authorizeAdminAuditReader(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.AdminMutationPrincipal,
	now time.Time,
) (string, error) {
	return authorizeAdminCapabilityActor(
		ctx, tx, principal, now, auth.CapabilityAdminAuditRead, false,
	)
}

func authorizeAdminCapabilityActor(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.AdminMutationPrincipal,
	now time.Time,
	requiredCapability auth.Capability,
	requireRecentMFA bool,
) (string, error) {
	if principal.ElevationID != "" {
		var role, status string
		var userRevision, elevationRevision, sessionRevision int64
		var elevationRevokedAt, sessionRevokedAt pgtype.Timestamptz
		var createdAt, elevationExpiry, sessionAccessExpiry, sessionExpiry, lastUsedAt time.Time
		var elevationDeviceID, sessionDeviceID pgtype.UUID
		err := tx.QueryRow(ctx, `
			SELECT u.role, u.status, u.auth_revision, e.auth_revision, s.auth_revision,
			       e.revoked_at, s.revoked_at, e.created_at, e.expires_at, e.last_used_at,
			       s.access_expires_at, s.expires_at, e.device_id, s.device_id
			FROM admin_elevations e
			JOIN users u ON u.id=e.user_id
			JOIN sessions s ON s.id=e.session_id AND s.user_id=e.user_id
			JOIN devices d ON d.id=s.device_id AND d.user_id=s.user_id AND d.status='active'
			WHERE e.id=$1::uuid AND e.user_id=$2::uuid AND e.session_id=$3::uuid
			  AND e.instance_id=$4::uuid
			  AND EXISTS (
			      SELECT 1 FROM server_instance i
			      WHERE i.singleton=true AND i.instance_id=$4::uuid
			  )
			FOR UPDATE OF u, e, s`,
			principal.ElevationID, principal.UserID, principal.SessionID, principal.InstanceID,
		).Scan(
			&role, &status, &userRevision, &elevationRevision, &sessionRevision,
			&elevationRevokedAt, &sessionRevokedAt, &createdAt, &elevationExpiry, &lastUsedAt,
			&sessionAccessExpiry, &sessionExpiry, &elevationDeviceID, &sessionDeviceID,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", auth.ErrUnauthenticated
		}
		if err != nil {
			return "", err
		}
		if status != "active" || !auth.HasCapability(role, requiredCapability) {
			return "", auth.ErrForbidden
		}
		if elevationRevokedAt.Valid || sessionRevokedAt.Valid ||
			userRevision != elevationRevision || userRevision != sessionRevision ||
			!elevationExpiry.After(now) || !sessionAccessExpiry.After(now) || !sessionExpiry.After(now) ||
			!lastUsedAt.After(now.Add(-30*time.Minute)) || createdAt.After(now) ||
			!elevationDeviceID.Valid || !sessionDeviceID.Valid ||
			elevationDeviceID.Bytes != sessionDeviceID.Bytes {
			return "", auth.ErrUnauthenticated
		}
		if requireRecentMFA && createdAt.Before(now.Add(-5*time.Minute)) {
			return "", auth.ErrForbidden
		}
		return role, nil
	}

	var role, status string
	var userRevision, sessionRevision int64
	var revokedAt pgtype.Timestamptz
	var createdAt, expiresAt, lastUsedAt time.Time
	err := tx.QueryRow(ctx, `
		SELECT u.role, u.status, u.auth_revision, s.auth_revision, s.revoked_at,
		       s.created_at, s.expires_at, s.last_used_at
		FROM admin_sessions s
		JOIN users u ON u.id=s.user_id
		WHERE s.id=$1::uuid AND s.user_id=$2::uuid
		  AND EXISTS (
		      SELECT 1 FROM server_instance i
		      WHERE i.singleton=true AND i.instance_id=$3::uuid
		  )
		FOR UPDATE OF u, s`,
		principal.SessionID, principal.UserID, principal.InstanceID,
	).Scan(&role, &status, &userRevision, &sessionRevision, &revokedAt, &createdAt, &expiresAt, &lastUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", auth.ErrUnauthenticated
	}
	if err != nil {
		return "", err
	}
	if status != "active" || !auth.HasCapability(role, requiredCapability) {
		return "", auth.ErrForbidden
	}
	if revokedAt.Valid || userRevision != sessionRevision || !expiresAt.After(now) ||
		!lastUsedAt.After(now.Add(-30*time.Minute)) || createdAt.After(now) {
		return "", auth.ErrUnauthenticated
	}
	if requireRecentMFA && createdAt.Before(now.Add(-5*time.Minute)) {
		return "", auth.ErrForbidden
	}
	return role, nil
}
