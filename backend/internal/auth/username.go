package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrUsernameUnavailable covers both taken and reserved usernames so callers
// cannot tell the two apart (ADR 0030 §1).
var ErrUsernameUnavailable = errors.New("username unavailable")

// ErrUsernameChangeTooSoon is returned when a confirmed account changes its
// username again within 30 days.
var ErrUsernameChangeTooSoon = errors.New("username change too soon")

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$`)
var usernameRepeatedSeparator = regexp.MustCompile(`[._-]{2}`)

// reservedUsernames must stay in sync with migration 018's backfill list.
var reservedUsernames = map[string]struct{}{
	"admin": {}, "administrator": {}, "owner": {}, "root": {}, "system": {},
	"orbit": {}, "support": {}, "help": {}, "security": {}, "api": {},
	"console": {}, "server": {}, "null": {}, "undefined": {}, "me": {},
	"self": {}, "everyone": {}, "anonymous": {},
}

// normalizeUsername trims and lower-cases raw input and validates the ASCII
// username format: 3–32 characters, letters/digits at both ends, and no two
// separators in a row. It does not check reservation or availability.
func normalizeUsername(raw string) (string, error) {
	username := strings.ToLower(strings.TrimSpace(raw))
	if !usernamePattern.MatchString(username) || usernameRepeatedSeparator.MatchString(username) {
		return "", ErrInvalidInput
	}
	return username, nil
}

// NormalizeUsername is the exported form for CLI and bootstrap callers.
func NormalizeUsername(raw string) (string, error) {
	return normalizeUsername(raw)
}

// IsReservedUsername reports whether a normalized username may never be claimed.
func IsReservedUsername(username string) bool {
	_, reserved := reservedUsernames[username]
	return reserved
}

// normalizeNewUsername validates a username a caller wants to claim.
func normalizeNewUsername(raw string) (string, error) {
	username, err := normalizeUsername(raw)
	if err != nil {
		return "", err
	}
	if IsReservedUsername(username) {
		return "", ErrUsernameUnavailable
	}
	return username, nil
}

// NormalizeNewUsername is the exported form for CLI and bootstrap callers.
func NormalizeNewUsername(raw string) (string, error) {
	return normalizeNewUsername(raw)
}

// normalizeLoginIdentifier accepts a username, or — for the one-release
// transition in ADR 0030 — a legacy email address. Usernames never contain
// '@', so the two forms cannot collide.
func normalizeLoginIdentifier(raw string) (string, error) {
	if strings.Contains(raw, "@") {
		return normalizeEmail(raw)
	}
	return normalizeUsername(raw)
}

// NormalizeLoginIdentifier is the exported form for CLI callers.
func NormalizeLoginIdentifier(raw string) (string, error) {
	return normalizeLoginIdentifier(raw)
}

// UsernameRepository is optional: Repository implementations opt in when they
// support username confirmation and changes.
type UsernameRepository interface {
	GetCredentialsByID(context.Context, string) (Credentials, error)
	ChangeUsername(context.Context, string, string, time.Time) (User, error)
}

// ChangeUsername confirms or changes the caller's username after re-checking
// the current password. Availability, retirement and the 30-day interval are
// enforced transactionally by the repository.
func (s *Service) ChangeUsername(ctx context.Context, principal Principal, currentPassword, username string) (UserProfile, error) {
	if principal.SessionID == "" || principal.UserID == "" {
		return UserProfile{}, ErrUnauthenticated
	}
	repository, ok := s.repository.(UsernameRepository)
	if !ok {
		return UserProfile{}, ErrNotFound
	}
	normalized, err := normalizeNewUsername(username)
	if err != nil {
		return UserProfile{}, err
	}
	if currentPassword == "" || utf8.RuneCountInString(currentPassword) > 128 {
		return UserProfile{}, ErrInvalidCredentials
	}
	if err = s.checkRecoveryCooldown(ctx, principal.UserID); err != nil {
		return UserProfile{}, err
	}
	limiterKey := "username-change:" + principal.UserID
	if !s.limiter.allow(limiterKey) {
		return UserProfile{}, ErrRateLimited
	}
	credentials, err := repository.GetCredentialsByID(ctx, principal.UserID)
	if errors.Is(err, ErrNotFound) {
		return UserProfile{}, ErrUnauthenticated
	}
	if err != nil {
		return UserProfile{}, err
	}
	if credentials.Status != "active" {
		return UserProfile{}, ErrUnauthenticated
	}
	matches, err := s.verifyPassword(ctx, credentials.PasswordHash, currentPassword)
	if err != nil || !matches {
		return UserProfile{}, ErrInvalidCredentials
	}
	s.limiter.clear(limiterKey)
	if _, err = repository.ChangeUsername(ctx, principal.UserID, normalized, s.now().UTC()); err != nil {
		return UserProfile{}, err
	}
	return s.Profile(ctx, principal)
}
