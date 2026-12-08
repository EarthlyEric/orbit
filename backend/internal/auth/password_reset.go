package auth

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	// PasswordResetCodeTTL is the lifetime of an administrator-issued reset
	// code (ADR 0030 §3).
	PasswordResetCodeTTL = 30 * time.Minute

	// Fixed audit reasons for actions without an operator-entered reason.
	PasswordResetRevokedReason     = "administrator revoked an unused password reset code"
	PasswordRecoveredByAdminReason = "password recovery (admin_code)"
	// PausedByAdminRecovery is sharing_grants.pause_reason after an
	// administrator-assisted reset of the viewer (ADR 0030 §5).
	PausedByAdminRecovery = "viewer_recovered_by_admin"
	// The admin-code path shares the recovery-code limiter bucket, so the
	// two unauthenticated paths together allow one budget per username.
	passwordResetLimiterKeyPrefix = "recover:"
)

// PasswordResetCode is the one-time view of an issued reset code. Code is the
// display form; it is never stored or logged.
type PasswordResetCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PasswordResetRepository is optional: Repository implementations opt in when
// they store administrator-issued reset codes (migration 020).
type PasswordResetRepository interface {
	// IssuePasswordResetCode authorizes the actor (capability, recent MFA,
	// role-to-role rule, not self), locks the active target, revokes any
	// outstanding code, stores the digest and writes
	// admin.user.password_reset_issued, in one transaction.
	IssuePasswordResetCode(
		ctx context.Context, principal AdminMutationPrincipal, targetID string,
		codeHash []byte, reason, requestID string, now, expiresAt time.Time,
	) error
	// RevokePasswordResetCode revokes the outstanding code of the target under
	// the same authorization. ErrNotFound when there is none.
	RevokePasswordResetCode(
		ctx context.Context, principal AdminMutationPrincipal, targetID, requestID string, now time.Time,
	) error
	// FindPasswordResetCode returns the owner of an outstanding, unexpired
	// code of an active account with that username, or ErrNotFound. It does
	// not consume it.
	FindPasswordResetCode(ctx context.Context, username string, codeHash []byte, now time.Time) (string, error)
	// RedeemPasswordResetCode re-checks and consumes the code, replaces the
	// password, revokes every session, pauses inbound sharing grants and
	// writes auth.password_recovered, in one transaction. ErrNotFound when
	// the code is no longer redeemable.
	RedeemPasswordResetCode(
		ctx context.Context, userID string, codeHash []byte, passwordHash, requestID string, now time.Time,
	) error
}

// IssuePasswordResetCode creates a one-time reset code for another account.
// Authorization is re-checked inside the repository transaction.
func (s *Service) IssuePasswordResetCode(
	ctx context.Context,
	principal AdminMutationPrincipal,
	targetUserID, reason, requestID string,
) (PasswordResetCode, error) {
	repository, ok := s.repository.(PasswordResetRepository)
	if !ok {
		return PasswordResetCode{}, ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) || !validUUID(targetUserID) ||
		!validAdminReason(reason) || !validRequestID(requestID) {
		return PasswordResetCode{}, ErrInvalidInput
	}
	if targetUserID == principal.UserID {
		return PasswordResetCode{}, ErrForbidden
	}
	code, codeHash, err := newOneTimeCode()
	if err != nil {
		return PasswordResetCode{}, err
	}
	now := s.now().UTC()
	expiresAt := now.Add(PasswordResetCodeTTL)
	if err = repository.IssuePasswordResetCode(
		ctx, principal, targetUserID, codeHash, strings.TrimSpace(reason), requestID, now, expiresAt,
	); err != nil {
		return PasswordResetCode{}, err
	}
	return PasswordResetCode{Code: code, ExpiresAt: expiresAt}, nil
}

// RevokePasswordResetCode revokes the outstanding reset code of an account.
func (s *Service) RevokePasswordResetCode(
	ctx context.Context,
	principal AdminMutationPrincipal,
	targetUserID, requestID string,
) error {
	repository, ok := s.repository.(PasswordResetRepository)
	if !ok {
		return ErrForbidden
	}
	if !validAdminMutationPrincipal(principal) || !validUUID(targetUserID) || !validRequestID(requestID) {
		return ErrInvalidInput
	}
	if targetUserID == principal.UserID {
		return ErrForbidden
	}
	return repository.RevokePasswordResetCode(ctx, principal, targetUserID, requestID, s.now().UTC())
}

// ResetPasswordWithAdminCode redeems an administrator-issued code. It shares
// the recovery limiter and Argon2 budget, checks the code before hashing, and
// every failure is ErrRecoveryFailed.
func (s *Service) ResetPasswordWithAdminCode(ctx context.Context, username, code, newPassword, requestID string) error {
	repository, ok := s.repository.(PasswordResetRepository)
	if !ok {
		return ErrRecoveryFailed
	}
	if !validPassword(newPassword) || !validRequestID(requestID) {
		return ErrInvalidInput
	}
	normalizedUsername, err := normalizeUsername(username)
	if err != nil {
		return ErrRecoveryFailed
	}
	limiterKey := passwordResetLimiterKeyPrefix + normalizedUsername
	if !s.limiter.allow(limiterKey) {
		return ErrRateLimited
	}
	normalizedCode, ok := NormalizeRecoveryCode(code)
	if !ok {
		return ErrRecoveryFailed
	}
	codeHash := recoveryCodeHash(normalizedCode)
	userID, err := repository.FindPasswordResetCode(ctx, normalizedUsername, codeHash, s.now().UTC())
	if errors.Is(err, ErrNotFound) {
		return ErrRecoveryFailed
	}
	if err != nil {
		return err
	}
	select {
	case s.registrationSlots <- struct{}{}:
	default:
		return ErrRateLimited
	}
	passwordHash, err := s.hashPassword(ctx, newPassword)
	<-s.registrationSlots
	if err != nil {
		return err
	}
	err = repository.RedeemPasswordResetCode(ctx, userID, codeHash, passwordHash, requestID, s.now().UTC())
	if errors.Is(err, ErrNotFound) {
		return ErrRecoveryFailed
	}
	if err != nil {
		return err
	}
	s.limiter.clear(limiterKey)
	return nil
}
