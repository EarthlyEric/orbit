package invitation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"

	"example.com/orbit/backend/internal/recoveryguard"
)

var (
	ErrInvalidInput = errors.New("invalid invitation input")
	ErrForbidden    = errors.New("invitation operation forbidden")
	ErrNotFound     = errors.New("invitation not found")
	ErrConflict     = errors.New("invitation conflict")
	// ErrNotInviteOnly means the server is not in invite_only mode, so
	// invitations cannot be created.
	ErrNotInviteOnly = errors.New("registration is not invite only")
)

const (
	DefaultLifetime = 7 * 24 * time.Hour
	MaxLifetime     = 30 * 24 * time.Hour
	MinLifetime     = time.Hour
)

type Invitation struct {
	ID         string     `json:"id"`
	CreatorID  string     `json:"creator_id"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	MaxUses    int        `json:"max_uses"`
	UseCount   int        `json:"use_count"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
}

type CreateInput struct {
	Lifetime time.Duration
}

type Created struct {
	Invitation
	Code string `json:"code"`
}

type Repository interface {
	CreateInvitation(context.Context, string, []byte, time.Time, time.Time) (Invitation, error)
	ListInvitations(context.Context, string, int) ([]Invitation, error)
	RevokeInvitation(context.Context, string, string, time.Time) error
	SetInvitePermission(context.Context, auth.AdminMutationPrincipal, string, bool, string, string, time.Time) error
	LoadRegistrationPolicy(context.Context) (auth.RegistrationPolicy, error)
	UpdateRegistrationPolicy(context.Context, auth.AdminMutationPrincipal, auth.RegistrationPolicy, string, string, time.Time) (auth.RegistrationPolicy, error)
}

type Service struct {
	repository Repository
	now        func() time.Time
	// recoveryGuard blocks creating registration invitations during the 24 h
	// post-recovery cooldown (ADR 0030 §5).
	recoveryGuard *recoveryguard.Guard
}

func NewService(repository Repository, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	service := &Service{repository: repository, now: now}
	if source, ok := repository.(recoveryguard.Source); ok {
		service.recoveryGuard = recoveryguard.New(source, now)
	}
	return service
}

func (s *Service) Create(ctx context.Context, principal auth.Principal, input CreateInput) (Created, error) {
	if s.repository == nil || !validPrincipal(principal) {
		return Created{}, auth.ErrUnauthenticated
	}
	lifetime := input.Lifetime
	if lifetime == 0 {
		lifetime = DefaultLifetime
	}
	if lifetime < MinLifetime || lifetime > MaxLifetime {
		return Created{}, ErrInvalidInput
	}
	if err := s.recoveryGuard.Check(ctx, principal.UserID); err != nil {
		return Created{}, err
	}
	rawCode := make([]byte, 16)
	if _, err := rand.Read(rawCode); err != nil {
		return Created{}, err
	}
	code := base64.RawURLEncoding.EncodeToString(rawCode)
	codeHash := sha256Bytes([]byte(code))
	now := s.now().UTC()
	item, err := s.repository.CreateInvitation(ctx, principal.UserID, codeHash, now.Add(lifetime), now)
	if err != nil {
		return Created{}, err
	}
	return Created{Invitation: item, Code: code}, nil
}

func (s *Service) List(ctx context.Context, principal auth.Principal, limit int) ([]Invitation, error) {
	if s.repository == nil || !validPrincipal(principal) {
		return nil, auth.ErrUnauthenticated
	}
	if limit == 0 {
		limit = 50
	}
	if limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	return s.repository.ListInvitations(ctx, principal.UserID, limit)
}

func (s *Service) Revoke(ctx context.Context, principal auth.Principal, id string) error {
	if s.repository == nil || !validPrincipal(principal) {
		return auth.ErrUnauthenticated
	}
	if !auth.IsCanonicalUUID(id) {
		return ErrInvalidInput
	}
	return s.repository.RevokeInvitation(ctx, principal.UserID, id, s.now().UTC())
}

func (s *Service) SetPermission(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	targetID string,
	enabled bool,
	reason string,
	requestID string,
) error {
	if s.repository == nil || !auth.IsCanonicalUUID(targetID) {
		return ErrInvalidInput
	}
	trimmedReason := strings.TrimSpace(reason)
	if len([]rune(trimmedReason)) < 5 || len([]rune(trimmedReason)) > 250 {
		return ErrInvalidInput
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = "invitation-permission"
	}
	return s.repository.SetInvitePermission(
		ctx, principal, targetID, enabled, trimmedReason, requestID, s.now().UTC(),
	)
}

// Policy returns the current registration policy; callers must already hold
// a capability-checked admin session.
func (s *Service) Policy(ctx context.Context) (auth.RegistrationPolicy, error) {
	if s.repository == nil {
		return auth.RegistrationPolicy{}, ErrInvalidInput
	}
	return s.repository.LoadRegistrationPolicy(ctx)
}

// SetPolicy validates and stores an audited registration policy change.
func (s *Service) SetPolicy(
	ctx context.Context,
	principal auth.AdminMutationPrincipal,
	next auth.RegistrationPolicy,
	reason string,
	requestID string,
) (auth.RegistrationPolicy, error) {
	if s.repository == nil || !next.Valid() {
		return auth.RegistrationPolicy{}, ErrInvalidInput
	}
	trimmedReason := strings.TrimSpace(reason)
	if len([]rune(trimmedReason)) < 5 || len([]rune(trimmedReason)) > 250 {
		return auth.RegistrationPolicy{}, ErrInvalidInput
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = "registration-policy"
	}
	return s.repository.UpdateRegistrationPolicy(
		ctx, principal, next, trimmedReason, requestID, s.now().UTC(),
	)
}

func validPrincipal(principal auth.Principal) bool {
	return auth.IsCanonicalUUID(principal.SessionID) && auth.IsCanonicalUUID(principal.UserID)
}

func sha256Bytes(value []byte) []byte {
	// Kept local to avoid exposing invitation code hashing as a general API.
	sum := sha256.Sum256(value)
	return sum[:]
}
