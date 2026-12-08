package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrRecoveryFailed is the single error for every failed recovery attempt:
// unknown username, wrong or used code, suspended or deleted account
// (ADR 0030 §2). Callers must not distinguish the causes.
var ErrRecoveryFailed = errors.New("recovery failed")

const (
	// RecoveryCodeCount is the size of one recovery-code batch.
	RecoveryCodeCount = 10
	recoveryCodeBytes = 10 // 80 bits
	recoveryCodeChars = 16 // Crockford base32 characters
	crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

	// Fixed audit reasons: self-service actions have no operator-entered reason.
	RecoveryCodesRegeneratedReason = "self-service recovery code regeneration"
	PasswordRecoveredReason        = "self-service password recovery (recovery_code)"
)

// RecoveryCodeRepository is optional: Repository implementations opt in when
// they store recovery codes (migration 019). Only SHA-256 digests are passed.
type RecoveryCodeRepository interface {
	// ReplaceRecoveryCodes deletes the user's unused codes and stores a new
	// batch in one transaction. A non-empty requestID writes the
	// auth.recovery_codes.regenerated audit event in the same transaction.
	ReplaceRecoveryCodes(ctx context.Context, userID string, hashes [][]byte, requestID string, now time.Time) error
	CountRecoveryCodes(ctx context.Context, userID string) (int, error)
	// FindRecoveryCode returns the user ID owning an unused code of an active
	// account with that username, or ErrNotFound. It does not consume it.
	FindRecoveryCode(ctx context.Context, username string, codeHash []byte) (string, error)
	// RedeemRecoveryCode locks and consumes the code, sets the new password
	// hash, bumps auth_revision, revokes every session of the user and writes
	// auth.password_recovered, all in one transaction. ErrNotFound when the
	// code was consumed, or the account changed, after FindRecoveryCode.
	RedeemRecoveryCode(ctx context.Context, userID string, codeHash []byte, passwordHash, requestID string, now time.Time) error
}

// NewRecoveryCodes returns a batch of display-form codes and their digests.
func NewRecoveryCodes() ([]string, [][]byte, error) {
	codes := make([]string, 0, RecoveryCodeCount)
	hashes := make([][]byte, 0, RecoveryCodeCount)
	for range RecoveryCodeCount {
		code, hash, err := newOneTimeCode()
		if err != nil {
			return nil, nil, err
		}
		codes = append(codes, code)
		hashes = append(hashes, hash)
	}
	return codes, hashes, nil
}

// newOneTimeCode returns one 80-bit code in display form
// (XXXX-XXXX-XXXX-XXXX) and the SHA-256 digest of its normalized form.
func newOneTimeCode() (string, []byte, error) {
	raw := make([]byte, recoveryCodeBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	normalized := encodeCrockford(raw)
	digest := sha256.Sum256([]byte(normalized))
	return normalized[0:4] + "-" + normalized[4:8] + "-" + normalized[8:12] + "-" + normalized[12:16], digest[:], nil
}

func encodeCrockford(raw []byte) string {
	// 80 bits are exactly 16 groups of 5 bits.
	var builder strings.Builder
	var buffer uint32
	bits := 0
	for _, value := range raw {
		buffer = buffer<<8 | uint32(value)
		bits += 8
		for bits >= 5 {
			bits -= 5
			builder.WriteByte(crockfordAlphabet[(buffer>>uint(bits))&31])
		}
	}
	return builder.String()
}

// NormalizeRecoveryCode accepts user input in any case, with '-' or spaces,
// and maps the Crockford look-alikes O→0 and I/L→1.
func NormalizeRecoveryCode(raw string) (string, bool) {
	if utf8.RuneCountInString(raw) > 64 {
		return "", false
	}
	var builder strings.Builder
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r == '-' || r == ' ':
			continue
		case r == 'O':
			r = '0'
		case r == 'I' || r == 'L':
			r = '1'
		}
		if r > 127 || !strings.ContainsRune(crockfordAlphabet, r) {
			return "", false
		}
		builder.WriteRune(r)
	}
	normalized := builder.String()
	return normalized, len(normalized) == recoveryCodeChars
}

func recoveryCodeHash(normalized string) []byte {
	digest := sha256.Sum256([]byte(normalized))
	return digest[:]
}

// IssueInitialRecoveryCodes stores the first batch right after registration.
// The plaintext codes are returned once and never stored.
func (s *Service) IssueInitialRecoveryCodes(ctx context.Context, userID string) ([]string, error) {
	repository, ok := s.repository.(RecoveryCodeRepository)
	if !ok || userID == "" {
		return nil, ErrNotFound
	}
	codes, hashes, err := NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err = repository.ReplaceRecoveryCodes(ctx, userID, hashes, "", s.now().UTC()); err != nil {
		return nil, err
	}
	return codes, nil
}

// RegenerateRecoveryCodes replaces the caller's unused codes after
// re-checking the current password.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, principal Principal, currentPassword, requestID string) ([]string, error) {
	if principal.SessionID == "" || principal.UserID == "" {
		return nil, ErrUnauthenticated
	}
	repository, ok := s.repository.(RecoveryCodeRepository)
	credentialsRepository, hasCredentials := s.repository.(UsernameRepository)
	if !ok || !hasCredentials {
		return nil, ErrNotFound
	}
	if !validRequestID(requestID) {
		return nil, ErrInvalidInput
	}
	if currentPassword == "" || utf8.RuneCountInString(currentPassword) > 128 {
		return nil, ErrInvalidCredentials
	}
	if err := s.checkRecoveryCooldown(ctx, principal.UserID); err != nil {
		return nil, err
	}
	limiterKey := "recovery-codes:" + principal.UserID
	if !s.limiter.allow(limiterKey) {
		return nil, ErrRateLimited
	}
	credentials, err := credentialsRepository.GetCredentialsByID(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if credentials.Status != "active" {
		return nil, ErrUnauthenticated
	}
	matches, err := s.verifyPassword(ctx, credentials.PasswordHash, currentPassword)
	if err != nil || !matches {
		return nil, ErrInvalidCredentials
	}
	s.limiter.clear(limiterKey)
	codes, hashes, err := NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err = repository.ReplaceRecoveryCodes(ctx, principal.UserID, hashes, requestID, s.now().UTC()); err != nil {
		return nil, err
	}
	return codes, nil
}

// RecoverWithCode resets a forgotten password with one recovery code. The
// code is checked before the new password is hashed, every failure is
// ErrRecoveryFailed, and success revokes all sessions of the account.
func (s *Service) RecoverWithCode(ctx context.Context, username, code, newPassword, requestID string) error {
	repository, ok := s.repository.(RecoveryCodeRepository)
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
	limiterKey := "recover:" + normalizedUsername
	if !s.limiter.allow(limiterKey) {
		return ErrRateLimited
	}
	normalizedCode, ok := NormalizeRecoveryCode(code)
	if !ok {
		return ErrRecoveryFailed
	}
	codeHash := recoveryCodeHash(normalizedCode)
	userID, err := repository.FindRecoveryCode(ctx, normalizedUsername, codeHash)
	if errors.Is(err, ErrNotFound) {
		return ErrRecoveryFailed
	}
	if err != nil {
		return err
	}
	// Recovery is unauthenticated: it shares the registration budget of the
	// Argon2 slots so logins keep the rest (ADR 0029).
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
	err = repository.RedeemRecoveryCode(ctx, userID, codeHash, passwordHash, requestID, s.now().UTC())
	if errors.Is(err, ErrNotFound) {
		return ErrRecoveryFailed
	}
	if err != nil {
		return err
	}
	s.limiter.clear(limiterKey)
	return nil
}

// recoveryCodesRemaining is a best-effort /me hint; nil when unsupported.
func (s *Service) recoveryCodesRemaining(ctx context.Context, userID string) (*int, error) {
	repository, ok := s.repository.(RecoveryCodeRepository)
	if !ok {
		return nil, nil
	}
	count, err := repository.CountRecoveryCodes(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &count, nil
}
