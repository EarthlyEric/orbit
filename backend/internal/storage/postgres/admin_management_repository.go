package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const ownerMutationAdvisoryLock = int64(713024003)

func (s Store) ChangeAdminUserRole(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID, nextRole, reason, requestID string,
	now time.Time,
) (auth.User, error) {
	if !validAdminMutationInput(principal, targetID, reason, requestID, now) ||
		(principal.ElevationID == "" && nextRole != auth.RoleUser && nextRole != auth.RoleAdmin) {
		return auth.User{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return auth.User{}, err
	}
	if _, err = authorizeRecentOwnerMutation(ctx, tx, principal, now.UTC()); err != nil {
		return auth.User{}, err
	}

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `
		SELECT role, status FROM users WHERE id=$1::uuid FOR UPDATE`,
		targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, err
	}
	if targetStatus == "deleted" {
		return auth.User{}, auth.ErrNotFound
	}
	if !auth.CanChangeRole(auth.RoleOwner, targetRole, nextRole) {
		return auth.User{}, auth.ErrForbidden
	}

	var user auth.User
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET role=$2, auth_revision=auth_revision+1, updated_at=$3
		WHERE id=$1::uuid
		RETURNING id::text, display_name, status, role, created_at`,
		targetID, nextRole, now.UTC(),
	).Scan(&user.ID, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt)
	if err != nil {
		return auth.User{}, err
	}
	if err = revokeAdminMutationCredentials(ctx, tx, targetID, now.UTC()); err != nil {
		return auth.User{}, err
	}
	if err = appendAdminAuditEvent(
		ctx, tx, principal.UserID, "admin.user.role_changed", "user", targetID,
		"success", reason, requestID, now.UTC(),
	); err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

func (s Store) TransferAdminOwner(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID string,
	targetMFAStep int64,
	reason, requestID string,
	now time.Time,
) (auth.User, error) {
	if !validAdminMutationInput(principal, targetID, reason, requestID, now) ||
		principal.UserID == targetID || targetMFAStep < 0 ||
		!auth.TOTPStepWithinWindow(targetMFAStep, now) {
		return auth.User{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return auth.User{}, err
	}
	if _, err = authorizeRecentOwnerMutation(ctx, tx, principal, now.UTC()); err != nil {
		return auth.User{}, err
	}

	var targetRole, targetStatus string
	var targetLastUsedStep int64
	err = tx.QueryRow(ctx, `
		SELECT u.role, u.status, m.last_used_step
		FROM users u
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE u.id=$1::uuid
		FOR UPDATE OF u, m`,
		targetID,
	).Scan(&targetRole, &targetStatus, &targetLastUsedStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, err
	}
	if targetRole != auth.RoleAdmin || targetStatus != "active" {
		return auth.User{}, auth.ErrConflict
	}
	if targetMFAStep <= targetLastUsedStep {
		return auth.User{}, auth.ErrForbidden
	}
	tag, err := tx.Exec(ctx, `
		UPDATE user_mfa_credentials SET last_used_step=$2
		WHERE user_id=$1::uuid AND last_used_step < $2`,
		targetID, targetMFAStep,
	)
	if err != nil {
		return auth.User{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.User{}, auth.ErrForbidden
	}

	// The deferred owner invariant permits the temporary zero-owner state inside
	// this transaction, while the partial unique index remains satisfied.
	tag, err = tx.Exec(ctx, `
		UPDATE users
		SET role='admin', auth_revision=auth_revision+1, updated_at=$2
		WHERE id=$1::uuid AND role='owner' AND status='active'`,
		principal.UserID, now.UTC(),
	)
	if err != nil {
		return auth.User{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.User{}, auth.ErrForbidden
	}
	var newOwner auth.User
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET role='owner', auth_revision=auth_revision+1, updated_at=$2
		WHERE id=$1::uuid AND role='admin' AND status='active'
		RETURNING id::text, display_name, status, role, created_at`,
		targetID, now.UTC(),
	).Scan(&newOwner.ID, &newOwner.DisplayName, &newOwner.Status, &newOwner.Role, &newOwner.CreatedAt)
	if err != nil {
		return auth.User{}, err
	}
	for _, userID := range []string{principal.UserID, targetID} {
		if err = revokeAdminMutationCredentials(ctx, tx, userID, now.UTC()); err != nil {
			return auth.User{}, err
		}
	}
	if err = appendAdminAuditEvent(
		ctx, tx, principal.UserID, "admin.owner.transferred", "user", targetID,
		"success", reason, requestID, now.UTC(),
	); err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return newOwner, nil
}

func validAdminMutationInput(
	principal auth.AdminMutationPrincipal,
	targetID, reason, requestID string,
	now time.Time,
) bool {
	return validAdminPrincipal(principal) &&
		targetID != "" && len(reason) >= 5 && len(reason) <= 1000 &&
		requestID != "" && len(requestID) <= 128 && !now.IsZero()
}

func validAdminPrincipal(principal auth.AdminMutationPrincipal) bool {
	consoleSession := principal.SessionID != "" && principal.ElevationID == "" && principal.InstanceID != ""
	appElevation := principal.SessionID != "" && principal.ElevationID != "" && principal.InstanceID != ""
	return principal.UserID != "" && (consoleSession || appElevation)
}

func lockOwnerMutation(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", ownerMutationAdvisoryLock)
	return err
}

func authorizeRecentOwnerMutation(
	ctx context.Context,
	tx pgx.Tx,
	principal auth.AdminMutationPrincipal,
	now time.Time,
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
		if status != "active" || role != auth.RoleOwner {
			return "", auth.ErrForbidden
		}
		if elevationRevokedAt.Valid || sessionRevokedAt.Valid ||
			userRevision != elevationRevision || userRevision != sessionRevision ||
			!elevationExpiry.After(now) || !sessionAccessExpiry.After(now) || !sessionExpiry.After(now) ||
			!lastUsedAt.After(now.Add(-30*time.Minute)) ||
			createdAt.After(now) || createdAt.Before(now.Add(-5*time.Minute)) ||
			!elevationDeviceID.Valid || !sessionDeviceID.Valid ||
			elevationDeviceID.Bytes != sessionDeviceID.Bytes {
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
	if status != "active" || role != auth.RoleOwner {
		return "", auth.ErrForbidden
	}
	if revokedAt.Valid || userRevision != sessionRevision || !expiresAt.After(now) ||
		!lastUsedAt.After(now.Add(-30*time.Minute)) ||
		createdAt.After(now) || createdAt.Before(now.Add(-5*time.Minute)) {
		return "", auth.ErrForbidden
	}
	return role, nil
}

func revokeAdminMutationCredentials(ctx context.Context, tx pgx.Tx, userID string, now time.Time) error {
	statements := []string{
		`UPDATE sessions SET revoked_at=COALESCE(revoked_at,$2),
		 access_expires_at=LEAST(access_expires_at,$2)
		 WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		`UPDATE admin_sessions SET revoked_at=COALESCE(revoked_at,$2)
		 WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		`UPDATE admin_elevations SET revoked_at=COALESCE(revoked_at,$2)
		 WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		`UPDATE admin_mfa_challenges SET consumed_at=COALESCE(consumed_at,$2)
		 WHERE user_id=$1::uuid AND consumed_at IS NULL`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement, userID, now); err != nil {
			return err
		}
	}
	return nil
}

func appendAdminAuditEvent(
	ctx context.Context,
	tx pgx.Tx,
	actorID, action, targetType, targetID, result, reason, requestID string,
	now time.Time,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO admin_audit_events
			(actor_user_id, action, target_type, target_id, result, reason, request_id, occurred_at)
		VALUES ($1::uuid, $2, $3, $4::uuid, $5, $6, $7, $8)`,
		actorID, action, targetType, targetID, result, reason, requestID, now.UTC(),
	)
	return err
}
