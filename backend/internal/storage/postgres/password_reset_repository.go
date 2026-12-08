package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// IssuePasswordResetCode stores an administrator-issued reset code (ADR 0030
// §3). Authorization is checked inside the transaction: capability
// admin.users.password_reset with MFA in the last 5 minutes, Owner → Admin/User
// and Admin → User only, never self or an Owner, active target only.
func (s Store) IssuePasswordResetCode(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID string,
	codeHash []byte,
	reason, requestID string,
	now, expiresAt time.Time,
) error {
	if !validAdminMutationInput(principal, targetID, reason, requestID, now) ||
		!auth.IsCanonicalUUID(targetID) || len(codeHash) != 32 || !expiresAt.After(now) {
		return auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize with role changes and Owner transfer so the role rule below
	// is evaluated against the committed roles.
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return err
	}
	actorRole, err := authorizeAdminCapabilityActor(
		ctx, tx, principal, now, auth.CapabilityAdminUsersPasswordReset, true,
	)
	if err != nil {
		return err
	}
	if _, err = lockPasswordResetTarget(ctx, tx, principal.UserID, actorRole, targetID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE password_reset_codes SET revoked_at=$2
		WHERE user_id=$1::uuid AND used_at IS NULL AND revoked_at IS NULL`,
		targetID, now,
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO password_reset_codes (user_id, issued_by, code_hash, created_at, expires_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5)`,
		targetID, principal.UserID, codeHash, now, expiresAt.UTC(),
	); err != nil {
		return err
	}
	if err = appendAdminAuditEvent(
		ctx, tx, principal.UserID, "admin.user.password_reset_issued", "user", targetID,
		"success", reason, requestID, now,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokePasswordResetCode revokes the target's outstanding code under the
// same authorization as issuing. ErrNotFound when no code is outstanding.
func (s Store) RevokePasswordResetCode(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID, requestID string,
	now time.Time,
) error {
	if !validAdminMutationInput(principal, targetID, auth.PasswordResetRevokedReason, requestID, now) ||
		!auth.IsCanonicalUUID(targetID) {
		return auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return err
	}
	actorRole, err := authorizeAdminCapabilityActor(
		ctx, tx, principal, now, auth.CapabilityAdminUsersPasswordReset, true,
	)
	if err != nil {
		return err
	}
	if _, err = lockPasswordResetTarget(ctx, tx, principal.UserID, actorRole, targetID); err != nil &&
		!errors.Is(err, auth.ErrConflict) {
		// A suspended target may still have a code to revoke.
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE password_reset_codes SET revoked_at=$2
		WHERE user_id=$1::uuid AND used_at IS NULL AND revoked_at IS NULL AND expires_at>$2`,
		targetID, now,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return auth.ErrNotFound
	}
	if err = appendAdminAuditEvent(
		ctx, tx, principal.UserID, "admin.user.password_reset_revoked", "user", targetID,
		"success", auth.PasswordResetRevokedReason, requestID, now,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// lockPasswordResetTarget locks the target row and applies the role rule.
// Unknown, deleted and Owner targets that the actor may not see are
// ErrNotFound for Admins; an Owner actor gets ErrForbidden for an Owner target.
func lockPasswordResetTarget(
	ctx context.Context,
	tx pgx.Tx,
	actorID, actorRole, targetID string,
) (string, error) {
	if targetID == actorID {
		return "", auth.ErrForbidden
	}
	var targetRole, targetStatus string
	err := tx.QueryRow(ctx, `
		SELECT role, status FROM users WHERE id=$1::uuid FOR UPDATE`, targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && targetStatus == "deleted") {
		return "", auth.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !auth.CanIssuePasswordReset(actorRole, targetRole) {
		return "", auth.ErrForbidden
	}
	if targetStatus != "active" {
		return "", auth.ErrConflict
	}
	return targetRole, nil
}

// FindPasswordResetCode looks up an outstanding code by username without
// consuming it, so the caller can check it before hashing a password.
func (s Store) FindPasswordResetCode(ctx context.Context, username string, codeHash []byte, now time.Time) (string, error) {
	if len(codeHash) != 32 || now.IsZero() {
		return "", auth.ErrNotFound
	}
	var userID string
	err := s.Pool.QueryRow(ctx, `
		SELECT u.id::text
		FROM password_reset_codes c
		JOIN users u ON u.id=c.user_id
		WHERE c.code_hash=$1 AND c.used_at IS NULL AND c.revoked_at IS NULL AND c.expires_at>$3
		  AND u.username=$2::citext AND u.status='active' AND u.role<>'owner'`,
		codeHash, username, now.UTC(),
	).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", auth.ErrNotFound
	}
	return userID, err
}

type pausedGrantRecord struct {
	ID       string
	OwnerID  string
	ViewerID string
	Revision int64
}

// RedeemPasswordResetCode consumes the code and replaces the password. In the
// same transaction it revokes every session, elevation and pending MFA
// challenge of the account and pauses every active grant in which the account
// is the viewer (ADR 0030 §5), so an administrator who issued a code to take
// over an account still cannot read locations shared with it.
func (s Store) RedeemPasswordResetCode(
	ctx context.Context,
	userID string,
	codeHash []byte,
	passwordHash string,
	requestID string,
	now time.Time,
) error {
	if !auth.IsCanonicalUUID(userID) || len(codeHash) != 32 || passwordHash == "" || now.IsZero() {
		return auth.ErrNotFound
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return err
	}

	// The issuer must still be allowed to issue for the target's current
	// role: a code issued by an Admin dies if the target became an Admin, and
	// any code dies if the issuer lost the capability or was suspended.
	var codeID, targetRole, issuerRole, issuerStatus string
	err = tx.QueryRow(ctx, `
		SELECT c.id::text, u.role, i.role, i.status
		FROM password_reset_codes c
		JOIN users u ON u.id=c.user_id
		JOIN users i ON i.id=c.issued_by
		WHERE c.code_hash=$1 AND c.user_id=$2::uuid
		  AND c.used_at IS NULL AND c.revoked_at IS NULL AND c.expires_at>$3
		  AND u.status='active'
		FOR UPDATE OF c, u`,
		codeHash, userID, now,
	).Scan(&codeID, &targetRole, &issuerRole, &issuerStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if issuerStatus != "active" ||
		!auth.HasCapability(issuerRole, auth.CapabilityAdminUsersPasswordReset) ||
		!auth.CanIssuePasswordReset(issuerRole, targetRole) {
		return auth.ErrNotFound
	}
	if err = beginPasswordResetProtections(ctx, tx, userID, now); err != nil {
		return err
	}

	statements := []struct {
		query string
		args  []any
	}{
		{"UPDATE password_reset_codes SET used_at=$2 WHERE id=$1::uuid", []any{codeID, now}},
		{`UPDATE users
			SET password_hash=$2, auth_revision=auth_revision+1, updated_at=$3
			WHERE id=$1::uuid`, []any{userID, passwordHash, now}},
	}
	for _, statement := range statements {
		if _, err = tx.Exec(ctx, statement.query, statement.args...); err != nil {
			return err
		}
	}
	if err = revokeAdminMutationCredentials(ctx, tx, userID, now); err != nil {
		return err
	}
	paused, err := pauseInboundGrants(ctx, tx, userID, now)
	if err != nil {
		return err
	}
	if err = notifyPasswordReset(ctx, tx, userID, paused, true, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_audit_events (
			actor_user_id, action, target_type, target_id, result,
			reason, request_id, occurred_at
		) VALUES ($1::uuid, 'auth.password_recovered', 'user', $1::uuid, 'success', $2, $3, $4)`,
		userID, auth.PasswordRecoveredByAdminReason, requestID, now,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// pauseInboundGrants pauses every active grant whose viewer is userID and
// returns them. The sharer resumes with POST /sharing/grants/{viewer_id}/resume
// (or by saving the grant again).
// Realtime receives sharing.revoked so connected viewers drop the location.
func pauseInboundGrants(ctx context.Context, tx pgx.Tx, viewerID string, now time.Time) ([]pausedGrantRecord, error) {
	rows, err := tx.Query(ctx, `
		UPDATE sharing_grants
		SET status='paused', pause_reason=$3, revision=revision+1, updated_at=$2
		WHERE viewer_id=$1::uuid AND status='active'
		RETURNING id::text, owner_id::text, viewer_id::text, revision`,
		viewerID, now, auth.PausedByAdminRecovery,
	)
	if err != nil {
		return nil, err
	}
	var paused []pausedGrantRecord
	for rows.Next() {
		var record pausedGrantRecord
		if err = rows.Scan(&record.ID, &record.OwnerID, &record.ViewerID, &record.Revision); err != nil {
			rows.Close()
			return nil, err
		}
		paused = append(paused, record)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, record := range paused {
		if _, err = tx.Exec(ctx, `
			INSERT INTO sharing_grant_events
				(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $3::uuid, 'paused', $4, $5)`,
			record.ID, record.OwnerID, record.ViewerID, record.Revision, now,
		); err != nil {
			return nil, err
		}
		if err = disableGeofenceSubscriptions(ctx, tx, record.OwnerID, record.ViewerID, now); err != nil {
			return nil, err
		}
		if err = insertRealtimeOutbox(
			ctx, tx, "sharing.revoked", record.OwnerID, &record.ViewerID, &record.Revision, now,
		); err != nil {
			return nil, err
		}
	}
	return paused, nil
}
