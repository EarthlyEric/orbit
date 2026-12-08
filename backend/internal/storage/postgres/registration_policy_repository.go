package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// LoadRegistrationPolicy reads the Console-managed registration policy.
func (s Store) LoadRegistrationPolicy(ctx context.Context) (auth.RegistrationPolicy, error) {
	var policy auth.RegistrationPolicy
	err := s.Pool.QueryRow(ctx, `
		SELECT registration_mode, invitation_creators
		FROM server_settings
		WHERE singleton=true`,
	).Scan(&policy.RegistrationMode, &policy.InvitationCreators)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.RegistrationPolicy{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.RegistrationPolicy{}, err
	}
	if !policy.Valid() {
		return auth.RegistrationPolicy{}, auth.ErrInvalidInput
	}
	return policy, nil
}

// UpdateRegistrationPolicy changes the policy in one audited transaction.
// Owner/Admin need admin.invitations.manage plus recent MFA; changing the
// registration mode additionally needs admin.settings.write (Owner only).
func (s Store) UpdateRegistrationPolicy(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	next auth.RegistrationPolicy,
	reason, requestID string,
	now time.Time,
) (auth.RegistrationPolicy, error) {
	if !validAdminPrincipal(principal) || now.IsZero() || !next.Valid() {
		return auth.RegistrationPolicy{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.RegistrationPolicy{}, err
	}
	defer tx.Rollback(ctx)
	role, err := authorizeAdminCapabilityActor(
		ctx, tx, principal, now.UTC(), auth.CapabilityAdminInvitationsManage, true,
	)
	if err != nil {
		return auth.RegistrationPolicy{}, err
	}
	var current auth.RegistrationPolicy
	var instanceID string
	if err = tx.QueryRow(ctx, `
		SELECT registration_mode, invitation_creators, instance_id::text
		FROM server_settings
		WHERE singleton=true
		FOR UPDATE`,
	).Scan(&current.RegistrationMode, &current.InvitationCreators, &instanceID); err != nil {
		return auth.RegistrationPolicy{}, err
	}
	if next.RegistrationMode != current.RegistrationMode &&
		!auth.HasCapability(role, auth.CapabilityAdminSettingsWrite) {
		return auth.RegistrationPolicy{}, auth.ErrForbidden
	}
	if next == current {
		if err = tx.Commit(ctx); err != nil {
			return auth.RegistrationPolicy{}, err
		}
		return current, nil
	}
	if _, err = tx.Exec(ctx, `
		UPDATE server_settings
		SET registration_mode=$1, invitation_creators=$2, updated_at=$3
		WHERE singleton=true`,
		next.RegistrationMode, next.InvitationCreators, now.UTC(),
	); err != nil {
		return auth.RegistrationPolicy{}, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_audit_events (
			actor_user_id, action, target_type, target_id, result,
			reason, request_id, occurred_at
		) VALUES ($1::uuid, 'admin.registration_policy.changed',
		          'server_settings', $2::uuid, 'success', $3, $4, $5)`,
		principal.UserID, instanceID, reason, requestID, now.UTC(),
	); err != nil {
		return auth.RegistrationPolicy{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.RegistrationPolicy{}, err
	}
	return next, nil
}

var _ auth.RegistrationPolicyRepository = Store{}
