package auth

import (
	"context"
	"errors"
	"time"
)

// Post-recovery protections (ADR 0030 §5, ACCOUNT-05).
const (
	// SessionRevokedPasswordReset is sessions.revoked_reason for every session
	// revoked by a recovery-code, administrator-code or host CLI reset.
	SessionRevokedPasswordReset = "password_reset"
)

// ErrSessionRevoked matches *SessionRevokedError. Every *SessionRevokedError
// also matches ErrUnauthenticated, so callers that only know the generic
// error keep returning 401.
var ErrSessionRevoked = errors.New("session revoked")

// SessionRevokedError tells a client why its session ended. It is only
// produced for an access or refresh token that once was valid.
type SessionRevokedError struct {
	Reason    string
	RevokedAt time.Time
}

func (e *SessionRevokedError) Error() string { return ErrSessionRevoked.Error() }

func (e *SessionRevokedError) Is(target error) bool {
	return target == ErrSessionRevoked || target == ErrUnauthenticated
}

// SessionRevocationRepository is optional: it reports the stored revocation
// reason of the session a token belonged to. ErrNotFound when the token is
// unknown or the session was revoked for another reason.
type SessionRevocationRepository interface {
	SessionRevocation(ctx context.Context, tokenHash string, refresh bool) (string, time.Time, error)
}

// sessionRevoked upgrades a generic authentication failure to
// *SessionRevokedError when the session was revoked by a password reset.
func (s *Service) sessionRevoked(ctx context.Context, hash string, refresh bool) error {
	repository, ok := s.repository.(SessionRevocationRepository)
	if !ok {
		return ErrUnauthenticated
	}
	reason, revokedAt, err := repository.SessionRevocation(ctx, hash, refresh)
	if err != nil || reason != SessionRevokedPasswordReset {
		return ErrUnauthenticated
	}
	return &SessionRevokedError{Reason: reason, RevokedAt: revokedAt.UTC()}
}

// checkRecoveryCooldown returns a recoveryguard.CooldownError while the
// account is inside the 24 h cooldown after a password reset.
func (s *Service) checkRecoveryCooldown(ctx context.Context, userID string) error {
	return s.recoveryGuard.Check(ctx, userID)
}
