package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// GetCredentialsByID returns the credential material for the current session
// owner. Step-up never trusts an email supplied by the client.
func (s Store) GetCredentialsByID(ctx context.Context, userID string) (auth.Credentials, error) {
	var credentials auth.Credentials
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, display_name, status, role, created_at, password_hash, auth_revision
		FROM users
		WHERE id=$1::uuid`, userID,
	).Scan(
		&credentials.ID, &credentials.DisplayName, &credentials.Status,
		&credentials.Role, &credentials.CreatedAt, &credentials.PasswordHash,
		&credentials.AuthRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Credentials{}, auth.ErrNotFound
	}
	return credentials, err
}

func (s Store) CreateAdminElevation(
	ctx context.Context,
	principal auth.Principal,
	instanceID string,
	tokenHash string,
	matchedStep int64,
	now time.Time,
	expiresAt time.Time,
) (string, error) {
	if principal.UserID == "" || principal.SessionID == "" || len(tokenHash) != 64 ||
		instanceID == "" ||
		matchedStep < 0 || now.IsZero() || !expiresAt.After(now) ||
		expiresAt.Sub(now) > 5*time.Minute {
		return "", auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var status, role string
	var userRevision, sessionRevision, lastUsedStep int64
	var sessionRevokedAt pgtype.Timestamptz
	var accessExpiry, sessionExpiry time.Time
	var deviceID pgtype.Text
	err = tx.QueryRow(ctx, `
		SELECT u.status, u.role, u.auth_revision, s.auth_revision,
		       s.revoked_at, s.access_expires_at, s.expires_at, s.device_id::text,
		       m.last_used_step
		FROM users u
		JOIN sessions s ON s.user_id=u.id
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE u.id=$1::uuid AND s.id=$2::uuid
		FOR UPDATE OF u, s, m`,
		principal.UserID, principal.SessionID,
	).Scan(
		&status, &role, &userRevision, &sessionRevision,
		&sessionRevokedAt, &accessExpiry, &sessionExpiry, &deviceID,
		&lastUsedStep,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", auth.ErrUnauthenticated
	}
	if err != nil {
		return "", err
	}
	if status != "active" || (role != auth.RoleOwner && role != auth.RoleAdmin) ||
		sessionRevokedAt.Valid || !accessExpiry.After(now) || !sessionExpiry.After(now) ||
		userRevision != sessionRevision || matchedStep <= lastUsedStep {
		return "", auth.ErrUnauthenticated
	}
	tag, err := tx.Exec(ctx, `
		UPDATE user_mfa_credentials
		SET last_used_step=$2
		WHERE user_id=$1::uuid AND last_used_step < $2`,
		principal.UserID, matchedStep,
	)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", auth.ErrUnauthenticated
	}
	var elevationID string
	err = tx.QueryRow(ctx, `
		INSERT INTO admin_elevations
			(user_id, session_id, device_id, instance_id, token_hash, auth_revision, created_at, last_used_at, expires_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, $7, $7, $8)
		RETURNING id::text`,
		principal.UserID, principal.SessionID, deviceID, instanceID, tokenHash,
		userRevision, now.UTC(), expiresAt.UTC(),
	).Scan(&elevationID)
	if err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return elevationID, nil
}

func (s Store) AuthenticateAdminElevation(
	ctx context.Context,
	tokenHash string,
	now time.Time,
) (auth.ElevationPrincipal, error) {
	if len(tokenHash) != 64 || now.IsZero() {
		return auth.ElevationPrincipal{}, auth.ErrUnauthenticated
	}
	var principal auth.ElevationPrincipal
	err := s.Pool.QueryRow(ctx, `
		UPDATE admin_elevations e
		SET last_used_at=GREATEST(e.last_used_at, $2)
		FROM sessions s, users u
		WHERE e.token_hash=$1
		  AND e.revoked_at IS NULL
		  AND e.expires_at > $2
		  AND e.session_id=s.id
		  AND e.user_id=u.id
		  AND s.user_id=u.id
		  AND s.revoked_at IS NULL
		  AND s.access_expires_at > $2
		  AND s.expires_at > $2
		  AND e.auth_revision=u.auth_revision
		  AND s.auth_revision=u.auth_revision
		  AND u.status='active'
		  AND u.role IN ('owner', 'admin')
		RETURNING e.id::text, e.session_id::text, e.user_id::text, e.instance_id::text`,
		tokenHash, now.UTC(),
	).Scan(&principal.ElevationID, &principal.SessionID, &principal.UserID, &principal.InstanceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ElevationPrincipal{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.ElevationPrincipal{}, err
	}
	return principal, nil
}
