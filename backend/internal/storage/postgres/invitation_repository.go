package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s Store) CreateInvitation(
	ctx context.Context,
	creatorID string,
	codeHash []byte,
	expiresAt, now time.Time,
) (invitation.Invitation, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return invitation.Invitation{}, err
	}
	defer tx.Rollback(ctx)

	var role, status string
	var allowed bool
	err = tx.QueryRow(ctx, `
		SELECT role, status, can_invite_users
		FROM users
		WHERE id=$1::uuid
		FOR UPDATE`, creatorID).Scan(&role, &status, &allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return invitation.Invitation{}, invitation.ErrForbidden
	}
	if err != nil {
		return invitation.Invitation{}, err
	}
	// The policy row is share-locked so a concurrent policy change cannot
	// interleave with this creation.
	var policy auth.RegistrationPolicy
	if err = tx.QueryRow(ctx, `
		SELECT registration_mode, invitation_creators
		FROM server_settings
		WHERE singleton=true
		FOR SHARE`,
	).Scan(&policy.RegistrationMode, &policy.InvitationCreators); err != nil {
		return invitation.Invitation{}, err
	}
	if policy.RegistrationMode != auth.RegistrationInviteOnly {
		return invitation.Invitation{}, invitation.ErrNotInviteOnly
	}
	if !auth.CanCreateRegistrationInvitations(role, status, allowed, policy) {
		return invitation.Invitation{}, invitation.ErrForbidden
	}

	var instanceID string
	if err = tx.QueryRow(ctx, `
		SELECT instance_id::text FROM server_instance WHERE singleton=true`,
	).Scan(&instanceID); err != nil {
		return invitation.Invitation{}, err
	}

	var item invitation.Invitation
	var revokedAt, consumedAt pgtype.Timestamptz
	err = tx.QueryRow(ctx, `
		INSERT INTO registration_invitations (
			instance_id, creator_user_id, code_hash, expires_at, max_uses,
			use_count, created_at, updated_at
		) VALUES ($1::uuid, $2::uuid, $3::bytea, $4, 1, 0, $5, $5)
		RETURNING id::text, creator_user_id::text, created_at, expires_at,
			max_uses, use_count, revoked_at, consumed_at`,
		instanceID, creatorID, codeHash, expiresAt.UTC(), now.UTC(),
	).Scan(
		&item.ID, &item.CreatorID, &item.CreatedAt, &item.ExpiresAt,
		&item.MaxUses, &item.UseCount, &revokedAt, &consumedAt,
	)
	if isInvitationUniqueViolation(err) {
		return invitation.Invitation{}, invitation.ErrConflict
	}
	if err != nil {
		return invitation.Invitation{}, err
	}
	assignInvitationTimes(&item, revokedAt, consumedAt)
	if err = tx.Commit(ctx); err != nil {
		return invitation.Invitation{}, err
	}
	return item, nil
}

func (s Store) ListInvitations(ctx context.Context, creatorID string, limit int) ([]invitation.Invitation, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, creator_user_id::text, created_at, expires_at,
		       max_uses, use_count, revoked_at, consumed_at
		FROM registration_invitations
		WHERE creator_user_id=$1::uuid
		ORDER BY created_at DESC, id DESC
		LIMIT $2`, creatorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]invitation.Invitation, 0, limit)
	for rows.Next() {
		var item invitation.Invitation
		var revokedAt, consumedAt pgtype.Timestamptz
		if err = rows.Scan(
			&item.ID, &item.CreatorID, &item.CreatedAt, &item.ExpiresAt,
			&item.MaxUses, &item.UseCount, &revokedAt, &consumedAt,
		); err != nil {
			return nil, err
		}
		assignInvitationTimes(&item, revokedAt, consumedAt)
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) RevokeInvitation(ctx context.Context, creatorID, id string, now time.Time) error {
	tag, err := s.Pool.Exec(ctx, `
		UPDATE registration_invitations
		SET revoked_at=$3, updated_at=$3
		WHERE id=$1::uuid AND creator_user_id=$2::uuid
		  AND revoked_at IS NULL AND use_count < max_uses`,
		id, creatorID, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return invitation.ErrNotFound
	}
	return nil
}

func (s Store) SetInvitePermission(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID string,
	enabled bool,
	reason, requestID string,
	now time.Time,
) error {
	if !validAdminPrincipal(principal) || now.IsZero() {
		return auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = authorizeAdminCapabilityActor(
		ctx, tx, principal, now.UTC(), auth.CapabilityAdminInvitationsManage, true,
	); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET can_invite_users=$2, updated_at=$3
		WHERE id=$1::uuid AND status <> 'deleted'`,
		targetID, enabled, now.UTC(),
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return auth.ErrNotFound
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_audit_events (
			actor_user_id, action, target_type, target_id, result,
			reason, request_id, occurred_at
		) VALUES ($1::uuid, 'admin.user.invitation_permission_changed',
		          'user', $2::uuid, 'success', $3, $4, $5)`,
		principal.UserID, targetID, reason, requestID, now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) CreateUserWithInvitation(
	ctx context.Context,
	username, passwordHash, displayName string,
	codeHash []byte,
	now time.Time,
) (auth.User, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)
	var instanceID, invitationID string
	err = tx.QueryRow(ctx, `
		SELECT instance_id::text FROM server_instance WHERE singleton=true`,
	).Scan(&instanceID)
	if err != nil {
		return auth.User{}, err
	}
	err = tx.QueryRow(ctx, `
		SELECT id::text
		FROM registration_invitations
		WHERE instance_id=$1::uuid AND code_hash=$2::bytea
		  AND revoked_at IS NULL AND expires_at > $3
		  AND use_count < max_uses
		FOR UPDATE`, instanceID, codeHash, now.UTC()).Scan(&invitationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrRegistrationDenied
	}
	if err != nil {
		return auth.User{}, err
	}

	if err = reserveUsername(ctx, tx, username, ""); err != nil {
		return auth.User{}, err
	}
	var user auth.User
	err = tx.QueryRow(ctx, `
		INSERT INTO users (username, username_confirmed, password_hash, display_name, role, status, created_at, updated_at)
		VALUES ($1::citext, true, $2, $3, 'user', 'active', $4, $4)
		RETURNING id::text, username::text, display_name, status, role, created_at`,
		username, passwordHash, displayName, now.UTC(),
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Status, &user.Role, &user.CreatedAt)
	if usernameConflict(err) {
		return auth.User{}, auth.ErrUsernameUnavailable
	}
	if err != nil {
		return auth.User{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE registration_invitations
		SET use_count=use_count+1,
		    consumed_at=CASE WHEN use_count+1 >= max_uses THEN $2 ELSE consumed_at END,
		    updated_at=$2
		WHERE id=$1::uuid`, invitationID, now.UTC()); err != nil {
		return auth.User{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}

// InvitationAvailable is the advisory pre-check auth.Register runs before
// hashing a password; CreateUserWithInvitation remains authoritative.
func (s Store) InvitationAvailable(ctx context.Context, codeHash []byte, now time.Time) (bool, error) {
	var available bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM registration_invitations ri
			JOIN server_instance si ON si.instance_id = ri.instance_id AND si.singleton = true
			WHERE ri.code_hash=$1::bytea
			  AND ri.revoked_at IS NULL AND ri.expires_at > $2
			  AND ri.use_count < ri.max_uses
		)`, codeHash, now.UTC()).Scan(&available)
	if err != nil {
		return false, err
	}
	return available, nil
}

func assignInvitationTimes(item *invitation.Invitation, revokedAt, consumedAt pgtype.Timestamptz) {
	if revokedAt.Valid {
		value := revokedAt.Time.UTC()
		item.RevokedAt = &value
	}
	if consumedAt.Valid {
		value := consumedAt.Time.UTC()
		item.ConsumedAt = &value
	}
}

func isInvitationUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

var _ invitation.Repository = Store{}
var _ auth.InvitationRegistrationRepository = Store{}
