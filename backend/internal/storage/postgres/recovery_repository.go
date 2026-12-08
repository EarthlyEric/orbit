package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// ReplaceRecoveryCodes deletes the user's unused recovery codes and stores a
// new batch (ADR 0030 §2). Used codes stay as history until the account is
// deleted. A non-empty requestID records auth.recovery_codes.regenerated.
func (s Store) ReplaceRecoveryCodes(ctx context.Context, userID string, hashes [][]byte, requestID string, now time.Time) error {
	if !auth.IsCanonicalUUID(userID) || len(hashes) != auth.RecoveryCodeCount || now.IsZero() {
		return auth.ErrInvalidInput
	}
	for _, hash := range hashes {
		if len(hash) != 32 {
			return auth.ErrInvalidInput
		}
	}
	batchID, err := newUUID()
	if err != nil {
		return err
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var status string
	err = tx.QueryRow(ctx, "SELECT status FROM users WHERE id=$1::uuid FOR UPDATE", userID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return auth.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx,
		"DELETE FROM account_recovery_codes WHERE user_id=$1::uuid AND used_at IS NULL", userID,
	); err != nil {
		return err
	}
	for _, hash := range hashes {
		if _, err = tx.Exec(ctx, `
			INSERT INTO account_recovery_codes (user_id, batch_id, code_hash, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4)`,
			userID, batchID, hash, now,
		); err != nil {
			return err
		}
	}
	if requestID != "" {
		if _, err = tx.Exec(ctx, `
			INSERT INTO admin_audit_events (
				actor_user_id, action, target_type, target_id, result,
				reason, request_id, occurred_at
			) VALUES ($1::uuid, 'auth.recovery_codes.regenerated', 'user', $1::uuid, 'success', $2, $3, $4)`,
			userID, auth.RecoveryCodesRegeneratedReason, requestID, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// CountRecoveryCodes returns the number of unused codes of the user.
func (s Store) CountRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var count int
	err := s.Pool.QueryRow(ctx,
		"SELECT count(*) FROM account_recovery_codes WHERE user_id=$1::uuid AND used_at IS NULL", userID,
	).Scan(&count)
	return count, err
}

// FindRecoveryCode looks up an unused code of an active account by username
// without consuming it, so the caller can check it before hashing a password.
func (s Store) FindRecoveryCode(ctx context.Context, username string, codeHash []byte) (string, error) {
	if len(codeHash) != 32 {
		return "", auth.ErrNotFound
	}
	var userID string
	err := s.Pool.QueryRow(ctx, `
		SELECT u.id::text
		FROM account_recovery_codes c
		JOIN users u ON u.id=c.user_id
		WHERE c.code_hash=$1 AND c.used_at IS NULL
		  AND u.username=$2::citext AND u.status='active'`,
		codeHash, username,
	).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", auth.ErrNotFound
	}
	return userID, err
}

// RedeemRecoveryCode consumes the code, replaces the password and revokes
// every session, elevation and pending MFA challenge of the account in one
// transaction. auth_revision is bumped so refresh tokens die too. It also
// starts the 24 h cooldown and notifies the account and its inbound sharers
// (ADR 0030 §5); inbound grants stay active on this self-service path.
func (s Store) RedeemRecoveryCode(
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

	var codeID string
	err = tx.QueryRow(ctx, `
		SELECT c.id::text
		FROM account_recovery_codes c
		JOIN users u ON u.id=c.user_id
		WHERE c.code_hash=$1 AND c.user_id=$2::uuid AND c.used_at IS NULL AND u.status='active'
		FOR UPDATE OF c, u`,
		codeHash, userID,
	).Scan(&codeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err = beginPasswordResetProtections(ctx, tx, userID, now); err != nil {
		return err
	}
	statements := []struct {
		query string
		args  []any
	}{
		{"UPDATE account_recovery_codes SET used_at=$2 WHERE id=$1::uuid", []any{codeID, now}},
		{`UPDATE users
			SET password_hash=$2, auth_revision=auth_revision+1, updated_at=$3
			WHERE id=$1::uuid`, []any{userID, passwordHash, now}},
		{`UPDATE sessions
			SET revoked_at=COALESCE(revoked_at, $2),
			    access_expires_at=LEAST(access_expires_at, $2)
			WHERE user_id=$1::uuid AND revoked_at IS NULL AND expires_at>$2`, []any{userID, now}},
		{`UPDATE admin_sessions
			SET revoked_at=COALESCE(revoked_at, $2)
			WHERE user_id=$1::uuid AND revoked_at IS NULL AND expires_at>$2`, []any{userID, now}},
		{`UPDATE admin_elevations
			SET revoked_at=COALESCE(revoked_at, $2)
			WHERE user_id=$1::uuid AND revoked_at IS NULL`, []any{userID, now}},
		{`UPDATE admin_mfa_challenges
			SET consumed_at=$2
			WHERE user_id=$1::uuid AND consumed_at IS NULL`, []any{userID, now}},
		{`INSERT INTO admin_audit_events (
				actor_user_id, action, target_type, target_id, result,
				reason, request_id, occurred_at
			) VALUES ($1::uuid, 'auth.password_recovered', 'user', $1::uuid, 'success', $2, $3, $4)`,
			[]any{userID, auth.PasswordRecoveredReason, requestID, now}},
	}
	for _, statement := range statements {
		if _, err = tx.Exec(ctx, statement.query, statement.args...); err != nil {
			return err
		}
	}
	grants, err := activeInboundGrants(ctx, tx, userID)
	if err != nil {
		return err
	}
	if err = notifyPasswordReset(ctx, tx, userID, grants, false, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}
