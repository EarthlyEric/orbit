package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) OwnerInitialized(ctx context.Context) (bool, error) {
	var initialized bool
	err := s.Pool.QueryRow(ctx, `
		SELECT initialized_at IS NOT NULL
		FROM owner_bootstrap_state
		WHERE singleton=true`,
	).Scan(&initialized)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errors.New("owner bootstrap state unavailable")
	}
	return initialized, err
}

func (s Store) GetMFASecret(ctx context.Context, userID string) ([]byte, int64, error) {
	if userID == "" {
		return nil, 0, auth.ErrNotFound
	}
	var ciphertext []byte
	var lastUsedStep int64
	err := s.Pool.QueryRow(ctx, `
		SELECT totp_secret_ciphertext, last_used_step
		FROM user_mfa_credentials WHERE user_id=$1::uuid`,
		userID,
	).Scan(&ciphertext, &lastUsedStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, auth.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return ciphertext, lastUsedStep, nil
}

// ProvisionAdminWithMFA promotes one active User and enrolls MFA atomically.
// It is used only by the interactive Owner-approved offline provisioning CLI.
func (s Store) ProvisionAdminWithMFA(
	ctx context.Context,
	ownerID string,
	ownerRevision int64,
	ownerStep int64,
	targetID string,
	ciphertext []byte,
	targetStep int64,
	now time.Time,
) error {
	if ownerID == "" || targetID == "" || ownerID == targetID ||
		ownerRevision < 0 || ownerStep < 0 || targetStep < 0 ||
		len(ciphertext) != 48 || now.IsZero() {
		return auth.ErrInvalidInput
	}
	if !auth.TOTPStepWithinWindow(ownerStep, now) ||
		!auth.TOTPStepWithinWindow(targetStep, now) {
		return auth.ErrForbidden
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024003)"); err != nil {
		return err
	}

	var ownerRole, ownerStatus string
	var actualRevision, lastOwnerStep int64
	err = tx.QueryRow(ctx, `
		SELECT u.role, u.status, u.auth_revision, m.last_used_step
		FROM users u
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE u.id=$1::uuid
		FOR UPDATE OF u, m`,
		ownerID,
	).Scan(&ownerRole, &ownerStatus, &actualRevision, &lastOwnerStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrForbidden
	}
	if err != nil {
		return err
	}
	if ownerRole != auth.RoleOwner || ownerStatus != "active" ||
		actualRevision != ownerRevision || ownerStep <= lastOwnerStep {
		return auth.ErrForbidden
	}

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `
		SELECT role, status FROM users WHERE id=$1::uuid FOR UPDATE`,
		targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if targetRole != auth.RoleUser || targetStatus != "active" {
		return auth.ErrForbidden
	}
	var hasMFA bool
	if err = tx.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM user_mfa_credentials WHERE user_id=$1::uuid)",
		targetID,
	).Scan(&hasMFA); err != nil {
		return err
	}
	if hasMFA {
		return auth.ErrForbidden
	}

	tag, err := tx.Exec(ctx, `
		UPDATE user_mfa_credentials
		SET last_used_step=$2
		WHERE user_id=$1::uuid AND last_used_step < $2`,
		ownerID, ownerStep,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrForbidden
	}
	tag, err = tx.Exec(ctx, `
		UPDATE users
		SET role='admin', auth_revision=auth_revision+1, updated_at=$2
		WHERE id=$1::uuid AND role='user' AND status='active'`,
		targetID, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrForbidden
	}
	if _, err = tx.Exec(ctx, `
		UPDATE sessions
		SET revoked_at=COALESCE(revoked_at, $2),
		    access_expires_at=LEAST(access_expires_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		targetID, now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_sessions
		SET revoked_at=COALESCE(revoked_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		targetID, now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_mfa_challenges
		SET consumed_at=COALESCE(consumed_at, $2)
		WHERE user_id=$1::uuid AND consumed_at IS NULL`,
		targetID, now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO user_mfa_credentials
			(user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
		VALUES ($1::uuid, $2, $3, $4)`,
		targetID, ciphertext, targetStep, now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) EnrollAdminMFA(
	ctx context.Context,
	ownerID string,
	ownerRevision int64,
	ownerStep int64,
	targetID string,
	ciphertext []byte,
	targetStep int64,
	now time.Time,
) error {
	if ownerID == "" || targetID == "" || ownerID == targetID ||
		ownerRevision < 0 || ownerStep < 0 || targetStep < 0 ||
		len(ciphertext) != 48 || now.IsZero() {
		return auth.ErrInvalidInput
	}
	if !auth.TOTPStepWithinWindow(ownerStep, now) ||
		!auth.TOTPStepWithinWindow(targetStep, now) {
		return auth.ErrForbidden
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024003)"); err != nil {
		return err
	}
	var ownerRole, ownerStatus string
	var actualRevision, lastOwnerStep int64
	err = tx.QueryRow(ctx, `
		SELECT u.role, u.status, u.auth_revision, m.last_used_step
		FROM users u
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE u.id=$1::uuid
		FOR UPDATE OF u, m`,
		ownerID,
	).Scan(&ownerRole, &ownerStatus, &actualRevision, &lastOwnerStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrForbidden
	}
	if err != nil {
		return err
	}
	if ownerRole != auth.RoleOwner || ownerStatus != "active" ||
		actualRevision != ownerRevision || ownerStep <= lastOwnerStep {
		return auth.ErrForbidden
	}
	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `
		SELECT role, status FROM users WHERE id=$1::uuid FOR UPDATE`,
		targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if targetRole != auth.RoleAdmin || targetStatus != "active" {
		return auth.ErrForbidden
	}
	var hasMFA bool
	if err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM user_mfa_credentials WHERE user_id=$1::uuid)`,
		targetID,
	).Scan(&hasMFA); err != nil {
		return err
	}
	if hasMFA {
		return auth.ErrForbidden
	}
	tag, err := tx.Exec(ctx, `
		UPDATE user_mfa_credentials
		SET last_used_step=$2
		WHERE user_id=$1::uuid AND last_used_step < $2`,
		ownerID, ownerStep,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrForbidden
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO user_mfa_credentials
			(user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
		VALUES ($1::uuid, $2, $3, $4)`,
		targetID, ciphertext, targetStep, now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) CreateAdminMFAChallenge(
	ctx context.Context,
	userID string,
	authRevision int64,
	challengeHash string,
	now, expiresAt time.Time,
) error {
	if userID == "" || authRevision < 0 || len(challengeHash) != 64 ||
		now.IsZero() || !expiresAt.After(now) || expiresAt.Sub(now) > 2*time.Minute {
		return auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var role, status string
	var currentRevision int64
	err = tx.QueryRow(ctx, `
		SELECT u.role, u.status, u.auth_revision
		FROM users u
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE u.id=$1::uuid
		FOR UPDATE OF u, m`,
		userID,
	).Scan(&role, &status, &currentRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "active" || (role != auth.RoleOwner && role != auth.RoleAdmin) ||
		currentRevision != authRevision {
		return auth.ErrUnauthenticated
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_mfa_challenges SET consumed_at=$2
		WHERE user_id=$1::uuid AND consumed_at IS NULL`,
		userID, now.UTC(),
	); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_mfa_challenges
			(challenge_hash, user_id, auth_revision, created_at, expires_at)
		VALUES ($1, $2::uuid, $3, $4, $5)`,
		challengeHash, userID, authRevision, now.UTC(), expiresAt.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) GetAdminMFAChallenge(
	ctx context.Context,
	challengeHash string,
	now time.Time,
) (auth.AdminMFAChallengeData, error) {
	if len(challengeHash) != 64 || now.IsZero() {
		return auth.AdminMFAChallengeData{}, auth.ErrNotFound
	}
	var challenge auth.AdminMFAChallengeData
	var role, status string
	var currentRevision int64
	err := s.Pool.QueryRow(ctx, `
		SELECT c.user_id::text, u.username::text, c.auth_revision,
		       m.totp_secret_ciphertext, m.last_used_step,
		       u.role, u.status, u.auth_revision
		FROM admin_mfa_challenges c
		JOIN users u ON u.id=c.user_id
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE c.challenge_hash=$1
		  AND c.consumed_at IS NULL
		  AND c.failed_attempts < 5
		  AND c.expires_at > $2
		FOR UPDATE OF c`,
		challengeHash, now.UTC(),
	).Scan(
		&challenge.UserID, &challenge.Username, &challenge.AuthRevision,
		&challenge.SecretCiphertext, &challenge.LastUsedStep,
		&role, &status, &currentRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.AdminMFAChallengeData{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.AdminMFAChallengeData{}, err
	}
	if status != "active" || (role != auth.RoleOwner && role != auth.RoleAdmin) ||
		currentRevision != challenge.AuthRevision {
		clear(challenge.SecretCiphertext)
		return auth.AdminMFAChallengeData{}, auth.ErrNotFound
	}
	return challenge, nil
}

func (s Store) FailAdminMFAChallenge(ctx context.Context, challengeHash string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE admin_mfa_challenges
		SET failed_attempts=failed_attempts+1,
		    consumed_at=CASE WHEN failed_attempts+1 >= 5 THEN $2 ELSE consumed_at END
		WHERE challenge_hash=$1
		  AND consumed_at IS NULL
		  AND failed_attempts < 5
		  AND expires_at > $2`,
		challengeHash, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrNotFound
	}
	return nil
}

func (s Store) CompleteAdminMFALogin(
	ctx context.Context,
	challengeHash string,
	matchedStep int64,
	sessionHash string,
	csrfHash string,
	now time.Time,
	expiresAt time.Time,
) (auth.User, error) {
	if len(challengeHash) != 64 || matchedStep < 0 || len(sessionHash) != 64 ||
		len(csrfHash) != 64 || now.IsZero() || !expiresAt.After(now) ||
		expiresAt.Sub(now) > 8*time.Hour {
		return auth.User{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	var user auth.User
	var authRevision, challengeRevision, lastUsedStep, failedAttempts int64
	var challengeExpiry time.Time
	err = tx.QueryRow(ctx, `
		SELECT u.id::text, u.display_name, u.status, u.role, u.created_at,
		       u.auth_revision, c.auth_revision, c.expires_at, c.failed_attempts,
		       m.last_used_step
		FROM admin_mfa_challenges c
		JOIN users u ON u.id=c.user_id
		JOIN user_mfa_credentials m ON m.user_id=u.id
		WHERE c.challenge_hash=$1
		  AND c.consumed_at IS NULL
		  AND c.failed_attempts < 5
		FOR UPDATE OF c, u, m`,
		challengeHash,
	).Scan(
		&user.ID, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt,
		&authRevision, &challengeRevision, &challengeExpiry, &failedAttempts, &lastUsedStep,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.User{}, err
	}
	if user.Status != "active" || (user.Role != auth.RoleOwner && user.Role != auth.RoleAdmin) ||
		authRevision != challengeRevision || !challengeExpiry.After(now) ||
		failedAttempts >= 5 || matchedStep <= lastUsedStep {
		return auth.User{}, auth.ErrUnauthenticated
	}
	tag, err := tx.Exec(ctx, `
		UPDATE user_mfa_credentials
		SET last_used_step=$2
		WHERE user_id=$1::uuid AND last_used_step < $2`,
		user.ID, matchedStep,
	)
	if err != nil {
		return auth.User{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.User{}, auth.ErrUnauthenticated
	}
	tag, err = tx.Exec(ctx, `
		UPDATE admin_mfa_challenges SET consumed_at=$2
		WHERE challenge_hash=$1 AND consumed_at IS NULL AND failed_attempts < 5`,
		challengeHash, now.UTC(),
	)
	if err != nil {
		return auth.User{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.User{}, auth.ErrUnauthenticated
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_sessions
			(user_id, session_hash, csrf_hash, auth_revision, created_at, last_used_at, expires_at)
		VALUES ($1::uuid, $2, $3, $4, $5, $5, $6)`,
		user.ID, sessionHash, csrfHash, authRevision, now.UTC(), expiresAt.UTC(),
	); err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

func (s Store) AuthenticateAdminSession(
	ctx context.Context,
	sessionHash string,
	now time.Time,
) (auth.AdminSessionRecord, error) {
	if len(sessionHash) != 64 || now.IsZero() {
		return auth.AdminSessionRecord{}, auth.ErrUnauthenticated
	}
	var session auth.AdminSessionRecord
	err := s.Pool.QueryRow(ctx, `
		UPDATE admin_sessions s
		SET last_used_at=GREATEST(s.last_used_at, $2)
		FROM users u
		WHERE s.user_id=u.id
		  AND s.session_hash=$1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > $2
		  AND s.last_used_at > $2 - interval '30 minutes'
		  AND s.auth_revision=u.auth_revision
		  AND u.status='active'
		  AND u.role IN ('owner', 'admin')
		RETURNING s.id::text, s.user_id::text, u.role`,
		sessionHash, now.UTC(),
	).Scan(&session.SessionID, &session.UserID, &session.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.AdminSessionRecord{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.AdminSessionRecord{}, err
	}
	return session, nil
}

func (s Store) LogoutAdminSession(
	ctx context.Context,
	sessionID string,
	userID string,
	csrfHash string,
	now time.Time,
) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE admin_sessions
		SET revoked_at=COALESCE(revoked_at, $4)
		WHERE id=$1::uuid AND user_id=$2::uuid AND csrf_hash=$3 AND revoked_at IS NULL`,
		sessionID, userID, csrfHash, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrUnauthenticated
	}
	return nil
}

func (s Store) InitializeOwner(
	ctx context.Context,
	username string,
	passwordHash string,
	displayName string,
	totpSecret []byte,
	encryptionKey []byte,
	lastUsedStep int64,
	now time.Time,
) (auth.User, error) {
	normalizedUsername, usernameErr := auth.NormalizeNewUsername(username)
	if errors.Is(usernameErr, auth.ErrUsernameUnavailable) {
		return auth.User{}, auth.ErrUsernameUnavailable
	}
	if usernameErr != nil || normalizedUsername != username ||
		!auth.ValidDisplayName(displayName) ||
		!strings.HasPrefix(passwordHash, "$argon2id$") ||
		len(totpSecret) != auth.TOTPSecretSize ||
		len(encryptionKey) != 32 ||
		lastUsedStep < 0 ||
		now.IsZero() {
		return auth.User{}, auth.ErrInvalidInput
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024002)"); err != nil {
		return auth.User{}, err
	}

	var initialized bool
	err = tx.QueryRow(ctx, `
		SELECT initialized_at IS NOT NULL
		FROM owner_bootstrap_state
		WHERE singleton=true
		FOR UPDATE`,
	).Scan(&initialized)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, errors.New("owner bootstrap state unavailable")
	}
	if err != nil {
		return auth.User{}, err
	}
	if initialized {
		return auth.User{}, auth.ErrOwnerAlreadyInitialized
	}
	var ownerExists bool
	if err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM users WHERE role='owner' AND status='active'
		)`,
	).Scan(&ownerExists); err != nil {
		return auth.User{}, err
	}
	if ownerExists {
		return auth.User{}, auth.ErrOwnerAlreadyInitialized
	}

	if err = reserveUsername(ctx, tx, username, ""); err != nil {
		return auth.User{}, err
	}
	var user auth.User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, username_confirmed, password_hash, display_name, role, status)
		VALUES ($1::citext, true, $2, $3, 'owner', 'active')
		RETURNING id::text, username::text, display_name, status, role, created_at`,
		username, passwordHash, strings.TrimSpace(displayName),
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt)
	if usernameConflict(err) {
		return auth.User{}, auth.ErrUsernameUnavailable
	}
	if err != nil {
		return auth.User{}, err
	}
	encryptedSecret, err := auth.EncryptMFASecret(encryptionKey, user.ID, totpSecret)
	if err != nil {
		return auth.User{}, err
	}
	defer clear(encryptedSecret)
	if _, err = tx.Exec(ctx, `
		INSERT INTO user_mfa_credentials (user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
		VALUES ($1::uuid, $2, $3, $4)`,
		user.ID, encryptedSecret, lastUsedStep, now.UTC(),
	); err != nil {
		return auth.User{}, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE owner_bootstrap_state
		SET initialized_at=$1
		WHERE singleton=true AND initialized_at IS NULL`,
		now.UTC(),
	)
	if err != nil {
		return auth.User{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.User{}, auth.ErrOwnerAlreadyInitialized
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

// ValidateMFAEncryptionKey fails closed if stored MFA credentials cannot be
// decrypted with the configured key. It never returns ciphertext or secrets.
func (s Store) ValidateMFAEncryptionKey(ctx context.Context, key []byte) error {
	rows, err := s.Pool.Query(ctx, `
		SELECT user_id::text, totp_secret_ciphertext
		FROM user_mfa_credentials
		ORDER BY user_id`)
	if err != nil {
		return errors.New("MFA credential state unavailable")
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		var ciphertext []byte
		if err = rows.Scan(&userID, &ciphertext); err != nil {
			return errors.New("MFA credential state unavailable")
		}
		secret, decryptErr := auth.DecryptMFASecret(key, userID, ciphertext)
		clear(ciphertext)
		if decryptErr != nil {
			return errors.New("MFA encryption key unavailable")
		}
		clear(secret)
	}
	if rows.Err() != nil {
		return errors.New("MFA credential state unavailable")
	}
	return nil
}

func (s Store) CreateUser(ctx context.Context, username, passwordHash, displayName string) (auth.User, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	if err = reserveUsername(ctx, tx, username, ""); err != nil {
		return auth.User{}, err
	}
	var user auth.User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, username_confirmed, password_hash, display_name, role, status)
		VALUES ($1::citext, true, $2, $3, 'user', 'active')
		RETURNING id::text, username::text, display_name, status, role, created_at`,
		username, passwordHash, displayName,
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt)
	if usernameConflict(err) {
		return auth.User{}, auth.ErrUsernameUnavailable
	}
	if err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

// FindCredentials looks up an account by username or, during the ADR 0030
// transition release, by a legacy email. Usernames cannot contain '@'.
func (s Store) FindCredentials(ctx context.Context, identifier string) (auth.Credentials, error) {
	var credentials auth.Credentials
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, username::text, display_name, status, role, created_at, password_hash, auth_revision
		FROM users
		WHERE CASE WHEN strpos($1, '@') > 0 THEN email=$1::citext ELSE username=$1::citext END`, identifier,
	).Scan(&credentials.ID, &credentials.Username, &credentials.DisplayName, &credentials.Status, &credentials.Role,
		&credentials.CreatedAt, &credentials.PasswordHash, &credentials.AuthRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Credentials{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.Credentials{}, err
	}
	return credentials, nil
}

func (s Store) GetProfile(ctx context.Context, userID string) (auth.User, error) {
	var user auth.User
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, username::text, display_name, status, role, created_at, can_invite_users, username_confirmed
		FROM users WHERE id=$1::uuid AND status='active'`, userID,
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt,
		&user.InvitePermission, &user.UsernameConfirmed)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, err
	}
	return user, nil
}

// ChangeUserRole is an internal policy operation. It trusts neither a role
// supplied by the caller nor a cached actor profile; the active Owner role is
// reloaded and locked inside the same transaction as the target mutation.
func (s Store) ChangeUserRole(
	ctx context.Context,
	principal auth.Principal,
	targetID string,
	nextRole string,
	now time.Time,
) (auth.User, error) {
	if principal.UserID == "" || principal.SessionID == "" || targetID == "" ||
		principal.UserID == targetID ||
		(nextRole != auth.RoleUser && nextRole != auth.RoleAdmin) || now.IsZero() {
		return auth.User{}, auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)

	var actorRole, actorStatus string
	var actorRevision, sessionRevision int64
	var sessionRevokedAt pgtype.Timestamptz
	var sessionAccessExpiry, sessionExpiry time.Time
	err = tx.QueryRow(ctx, `
		SELECT u.role, u.status, u.auth_revision,
		       s.auth_revision, s.revoked_at, s.access_expires_at, s.expires_at
		FROM users u
		JOIN sessions s ON s.user_id=u.id
		WHERE u.id=$1::uuid AND s.id=$2::uuid
		FOR UPDATE OF u, s`, principal.UserID, principal.SessionID,
	).Scan(
		&actorRole, &actorStatus, &actorRevision,
		&sessionRevision, &sessionRevokedAt, &sessionAccessExpiry, &sessionExpiry,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.User{}, err
	}
	if sessionRevokedAt.Valid || !sessionAccessExpiry.After(now) ||
		!sessionExpiry.After(now) || sessionRevision != actorRevision {
		return auth.User{}, auth.ErrUnauthenticated
	}
	if actorStatus != "active" || actorRole != auth.RoleOwner {
		return auth.User{}, auth.ErrForbidden
	}

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `
		SELECT role, status
		FROM users
		WHERE id=$1::uuid
		FOR UPDATE`, targetID,
	).Scan(&targetRole, &targetStatus)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && targetStatus == "deleted") {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, err
	}
	if !auth.CanChangeRole(actorRole, targetRole, nextRole) {
		return auth.User{}, auth.ErrForbidden
	}

	now = now.UTC()
	var user auth.User
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET role=$2, auth_revision=auth_revision+1, updated_at=$3
		WHERE id=$1::uuid
		RETURNING id::text, display_name, status, role, created_at`,
		targetID, nextRole, now,
	).Scan(&user.ID, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt)
	if err != nil {
		return auth.User{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE sessions
		SET revoked_at=COALESCE(revoked_at, $2),
		    access_expires_at=LEAST(access_expires_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL AND expires_at>$2`,
		targetID, now,
	); err != nil {
		return auth.User{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_sessions
		SET revoked_at=COALESCE(revoked_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL AND expires_at>$2`,
		targetID, now,
	); err != nil {
		return auth.User{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_elevations
		SET revoked_at=COALESCE(revoked_at, $2)
		WHERE user_id=$1::uuid AND revoked_at IS NULL`,
		targetID, now,
	); err != nil {
		return auth.User{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_mfa_challenges
		SET consumed_at=$2
		WHERE user_id=$1::uuid AND consumed_at IS NULL`,
		targetID, now,
	); err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

func (s Store) CreateSession(ctx context.Context, userID string, authRevision int64, accessHash, refreshHash string, accessExpiresAt, expiresAt, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO sessions (
			user_id, access_hash, refresh_hash, access_expires_at, expires_at,
			last_used_at, auth_revision
		)
		SELECT id, $3, $4, $5, $6, $7, $2 FROM users
		WHERE id=$1::uuid AND status='active' AND auth_revision=$2`,
		userID, authRevision, accessHash, refreshHash, accessExpiresAt, expiresAt, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrUnauthenticated
	}
	return nil
}

func (s Store) RotateRefresh(ctx context.Context, oldRefreshHash, accessHash, refreshHash string, requestedAccessExpiry, now time.Time) (auth.RotationResult, time.Time, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.RotationInvalid, time.Time{}, err
	}
	defer tx.Rollback(ctx)

	var sessionID, userID, status string
	var oldSessionExpiry time.Time
	var revokedAt pgtype.Timestamptz
	var sessionRevision, userRevision int64
	err = tx.QueryRow(ctx, `
		SELECT s.id::text, s.user_id::text, s.expires_at, s.revoked_at,
		       s.auth_revision, u.auth_revision, u.status
		FROM sessions s
		JOIN users u ON u.id=s.user_id
		WHERE s.refresh_hash=$1
		FOR UPDATE OF s`, oldRefreshHash,
	).Scan(&sessionID, &userID, &oldSessionExpiry, &revokedAt, &sessionRevision, &userRevision, &status)

	if errors.Is(err, pgx.ErrNoRows) {
		var historySessionID, historyUserID string
		var historyExpiry time.Time
		err = tx.QueryRow(ctx, `
			SELECT h.session_id::text, s.user_id::text, h.expires_at
			FROM session_refresh_history h
			JOIN sessions s ON s.id=h.session_id
			WHERE h.refresh_hash=$1
			FOR UPDATE OF h, s`, oldRefreshHash,
		).Scan(&historySessionID, &historyUserID, &historyExpiry)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !historyExpiry.After(now)) {
			return auth.RotationInvalid, time.Time{}, nil
		}
		if err != nil {
			return auth.RotationInvalid, time.Time{}, err
		}
		if _, err = tx.Exec(ctx, `
			UPDATE sessions
			SET revoked_at=COALESCE(revoked_at, $2), access_expires_at=LEAST(access_expires_at, $2)
			WHERE id=$1::uuid`, historySessionID, now); err != nil {
			return auth.RotationInvalid, time.Time{}, err
		}
		if _, err = tx.Exec(ctx, `
			UPDATE session_refresh_history
			SET reuse_detected_at=COALESCE(reuse_detected_at, $2)
			WHERE refresh_hash=$1`, oldRefreshHash, now); err != nil {
			return auth.RotationInvalid, time.Time{}, err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO auth_security_events (user_id, session_id, event_type, occurred_at)
			VALUES ($1::uuid, $2::uuid, 'refresh_token_reuse', $3)
			ON CONFLICT (session_id, event_type) DO NOTHING`,
			historyUserID, historySessionID, now); err != nil {
			return auth.RotationInvalid, time.Time{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return auth.RotationInvalid, time.Time{}, err
		}
		return auth.RotationReused, time.Time{}, nil
	}
	if err != nil {
		return auth.RotationInvalid, time.Time{}, err
	}
	if revokedAt.Valid || !oldSessionExpiry.After(now) || status != "active" || sessionRevision != userRevision {
		return auth.RotationInvalid, time.Time{}, nil
	}

	accessExpiresAt := requestedAccessExpiry
	if oldSessionExpiry.Before(accessExpiresAt) {
		accessExpiresAt = oldSessionExpiry
	}
	if !accessExpiresAt.After(now.Add(time.Second)) {
		return auth.RotationInvalid, time.Time{}, nil
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO session_refresh_history (session_id, refresh_hash, expires_at, used_at)
		VALUES ($1::uuid, $2, $3, $4)`, sessionID, oldRefreshHash, oldSessionExpiry, now); err != nil {
		return auth.RotationInvalid, time.Time{}, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE sessions
		SET access_hash=$2, refresh_hash=$3, access_expires_at=$4,
		    last_used_at=$5
		WHERE id=$1::uuid AND revoked_at IS NULL`,
		sessionID, accessHash, refreshHash, accessExpiresAt, now)
	if err != nil {
		return auth.RotationInvalid, time.Time{}, err
	}
	if tag.RowsAffected() != 1 {
		return auth.RotationInvalid, time.Time{}, errors.New("session rotation invariant failed")
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.RotationInvalid, time.Time{}, err
	}
	return auth.RotationSucceeded, accessExpiresAt, nil
}

func (s Store) AuthenticateAccess(ctx context.Context, accessHash string, now time.Time) (auth.Principal, error) {
	var principal auth.Principal
	var deviceID pgtype.Text
	err := s.Pool.QueryRow(ctx, `
		UPDATE sessions s
		SET last_used_at=GREATEST(s.last_used_at, $2)
		FROM users u
		WHERE s.user_id=u.id AND s.access_hash=$1
		  AND s.revoked_at IS NULL
		  AND s.access_expires_at>$2
		  AND s.expires_at>$2
		  AND s.auth_revision=u.auth_revision
		  AND u.status='active'
		RETURNING s.id::text, s.user_id::text, s.device_id::text`,
		accessHash, now,
	).Scan(&principal.SessionID, &principal.UserID, &deviceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.Principal{}, err
	}
	if deviceID.Valid {
		value := deviceID.String
		principal.DeviceID = &value
	}
	return principal, nil
}

func (s Store) RevokeSession(ctx context.Context, sessionID, userID string, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE sessions
		SET revoked_at=COALESCE(revoked_at, $3), access_expires_at=LEAST(access_expires_at, $3)
		WHERE id=$1::uuid AND user_id=$2::uuid`, sessionID, userID, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("session unavailable")
	}
	if _, err = tx.Exec(ctx, `
		UPDATE admin_elevations
		SET revoked_at=COALESCE(revoked_at, $2)
		WHERE session_id=$1::uuid AND revoked_at IS NULL`, sessionID, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) CleanupExpiredSessions(ctx context.Context, now time.Time) error {
	if _, err := s.Pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= $1", now); err != nil {
		return err
	}
	if _, err := s.Pool.Exec(ctx, `
		DELETE FROM admin_sessions
		WHERE expires_at <= $1 OR last_used_at <= $1 - interval '30 minutes' OR revoked_at IS NOT NULL`,
		now.UTC(),
	); err != nil {
		return err
	}
	if _, err := s.Pool.Exec(ctx, `
		DELETE FROM admin_elevations
		WHERE expires_at <= $1 OR revoked_at IS NOT NULL`, now.UTC()); err != nil {
		return err
	}
	if _, err := s.Pool.Exec(ctx, `
		DELETE FROM admin_mfa_challenges
		WHERE expires_at <= $1 OR consumed_at IS NOT NULL`, now.UTC()); err != nil {
		return err
	}
	// ADR 0030 §6: device link requests live minutes; keep one day past
	// expiry for diagnosis. Only digests and timestamps are stored.
	if _, err := s.Pool.Exec(ctx, `
		DELETE FROM device_link_requests
		WHERE expires_at <= $1::timestamptz - interval '1 day'`, now.UTC()); err != nil {
		return err
	}
	// ADR 0030 §3: reset codes are kept 7 days past expiry for diagnosis,
	// then deleted. Only digests are stored.
	_, err := s.Pool.Exec(ctx, `
		DELETE FROM password_reset_codes
		WHERE expires_at <= $1::timestamptz - interval '7 days'`, now.UTC())
	return err
}
