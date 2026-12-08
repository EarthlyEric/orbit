package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// ResetOwnerPasswordFromHost replaces the password of the active Owner named
// username (ADR 0030 §4, `orbitctl owner reset-password`). In one transaction
// it bumps auth_revision, revokes every session, admin session, elevation and
// pending MFA challenge of the Owner, starts the post-recovery cooldown,
// notifies the Owner and inbound sharers (ADR 0030 §5) and writes
// auth.password_recovered with the host_cli reason. Any account that is not the active Owner returns
// ErrNotFound, so the command cannot reset an Admin or User.
func (s Store) ResetOwnerPasswordFromHost(
	ctx context.Context,
	username, passwordHash, requestID string,
	now time.Time,
) (string, error) {
	if username == "" || passwordHash == "" || requestID == "" || now.IsZero() {
		return "", auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err = lockOwnerMutation(ctx, tx); err != nil {
		return "", err
	}
	var ownerID string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM users
		WHERE username=$1::citext AND role='owner' AND status='active'
		FOR UPDATE`,
		username,
	).Scan(&ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", auth.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if err = beginPasswordResetProtections(ctx, tx, ownerID, now); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE users
		SET password_hash=$2, auth_revision=auth_revision+1, updated_at=$3
		WHERE id=$1::uuid`,
		ownerID, passwordHash, now,
	); err != nil {
		return "", err
	}
	if err = revokeAdminMutationCredentials(ctx, tx, ownerID, now); err != nil {
		return "", err
	}
	grants, err := activeInboundGrants(ctx, tx, ownerID)
	if err != nil {
		return "", err
	}
	if err = notifyPasswordReset(ctx, tx, ownerID, grants, false, now); err != nil {
		return "", err
	}
	if err = appendAdminAuditEvent(
		ctx, tx, ownerID, "auth.password_recovered", "user", ownerID, "success",
		auth.PasswordRecoveredByHostCLIReason, requestID, now,
	); err != nil {
		return "", err
	}
	return ownerID, tx.Commit(ctx)
}

// ResetOwnerMFAFromHost replaces the Owner's TOTP credential with a freshly
// enrolled one (ADR 0030 §4, `orbitctl owner mfa reset`). The caller has
// verified the Owner password and the new authenticator code; ownerRevision
// is the auth_revision read when the password was checked, so a concurrent
// password change aborts the reset. The transaction bumps auth_revision,
// revokes every session, admin session, elevation and pending MFA challenge
// and writes auth.mfa_reset.
func (s Store) ResetOwnerMFAFromHost(
	ctx context.Context,
	ownerID string,
	ownerRevision int64,
	ciphertext []byte,
	enrolledStep int64,
	requestID string,
	now time.Time,
) error {
	if !auth.IsCanonicalUUID(ownerID) || ownerRevision < 0 || len(ciphertext) != 48 ||
		enrolledStep < 0 || requestID == "" || now.IsZero() {
		return auth.ErrInvalidInput
	}
	if !auth.TOTPStepWithinWindow(enrolledStep, now) {
		return auth.ErrForbidden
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
	var role, status string
	var revision int64
	err = tx.QueryRow(ctx, `
		SELECT role, status, auth_revision FROM users WHERE id=$1::uuid FOR UPDATE`,
		ownerID,
	).Scan(&role, &status, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrForbidden
	}
	if err != nil {
		return err
	}
	if role != auth.RoleOwner || status != "active" || revision != ownerRevision {
		return auth.ErrForbidden
	}
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO user_mfa_credentials (user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
			VALUES ($1::uuid, $2, $3, $4)
			ON CONFLICT (user_id) DO UPDATE
			SET totp_secret_ciphertext=EXCLUDED.totp_secret_ciphertext,
			    last_used_step=EXCLUDED.last_used_step,
			    enrolled_at=EXCLUDED.enrolled_at`,
			[]any{ownerID, ciphertext, enrolledStep, now}},
		{`UPDATE users SET auth_revision=auth_revision+1, updated_at=$2 WHERE id=$1::uuid`,
			[]any{ownerID, now}},
	}
	for _, statement := range statements {
		if _, err = tx.Exec(ctx, statement.query, statement.args...); err != nil {
			return err
		}
	}
	if err = revokeAdminMutationCredentials(ctx, tx, ownerID, now); err != nil {
		return err
	}
	if err = appendAdminAuditEvent(
		ctx, tx, ownerID, "auth.mfa_reset", "user", ownerID, "success",
		auth.OwnerMFAResetByHostCLIReason, requestID, now,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
