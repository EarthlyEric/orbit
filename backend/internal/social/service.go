// Package social implements the explicit friend lifecycle and per-viewer
// sharing grants. Friendship never implies location sharing.
package social

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"example.com/orbit/backend/internal/recoveryguard"
)

var (
	ErrInvalidInput = errors.New("invalid input")
	ErrNotFound     = errors.New("not found")
	ErrForbidden    = errors.New("forbidden")
	ErrConflict     = errors.New("conflict")
)

const (
	FriendshipPending  = "pending"
	FriendshipAccepted = "accepted"
	FriendshipDeclined = "declined"
	FriendshipBlocked  = "blocked"
	FriendshipRemoved  = "removed"

	GrantActive  = "active"
	GrantRevoked = "revoked"
	// GrantPaused is set by an administrator-assisted password reset of the
	// viewer (ADR 0030 §5). It is denied exactly like a revoked grant; the
	// owner resumes it by saving the grant again.
	GrantPaused = "paused"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Friendship struct {
	ID          string `json:"id"`
	RequesterID string `json:"requester_id"`
	AddresseeID string `json:"addressee_id"`
	Status      string `json:"status"`
	// DisplayName is the other participant's name for presentation only.
	DisplayName string `json:"display_name,omitempty"`
}

type Grant struct {
	OwnerID            string `json:"owner_id"`
	ViewerID           string `json:"viewer_id"`
	Status             string `json:"status"`
	Revision           int64  `json:"revision"`
	CanViewLatest      bool   `json:"can_view_latest"`
	CanViewBattery     bool   `json:"can_view_battery"`
	CanViewHistory     bool   `json:"can_view_history"`
	CanReceiveGeofence bool   `json:"can_receive_geofence"`
	CanViewPlace       bool   `json:"can_view_place"`
	// PauseReason is set only while Status is "paused".
	PauseReason *string `json:"pause_reason,omitempty"`
	// ViewerDisplayName is presentation metadata, never an authorization input.
	ViewerDisplayName string `json:"viewer_display_name,omitempty"`
}

type GrantInput struct {
	CanViewLatest      bool
	CanViewBattery     bool
	CanViewHistory     bool
	CanReceiveGeofence bool
	CanViewPlace       bool
}

// Repository is the persistence boundary. Every authorization decision is
// rechecked transactionally; callers must not trust a previously loaded state.
type Repository interface {
	ListFriendships(context.Context, string) ([]Friendship, error)
	Invite(context.Context, string, string, time.Time) (Friendship, error)
	AcceptInvitation(context.Context, string, string, time.Time) (Friendship, error)
	DeclineInvitation(context.Context, string, string, time.Time) (Friendship, error)
	BlockFriendship(context.Context, string, string, time.Time) (Friendship, error)
	RemoveFriendship(context.Context, string, string, time.Time) error
	ListGrants(context.Context, string) ([]Grant, error)
	PutGrant(context.Context, string, string, GrantInput, time.Time) (Grant, error)
	RevokeGrant(context.Context, string, string, time.Time) (bool, error)
	CanViewLatest(context.Context, string, string) (bool, error)
}

// GrantResumer is optional: it re-activates a paused grant with its stored
// scopes (ADR 0030 §5). ErrNotFound when no grant exists, ErrConflict when
// the grant is not paused.
type GrantResumer interface {
	ResumeGrant(context.Context, string, string, time.Time) (Grant, error)
}

type Service struct {
	repository Repository
	now        func() time.Time
	// recoveryGuard blocks new invitations and grants during the 24 h
	// post-recovery cooldown; nil when the repository has no recovered_at.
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

func (s *Service) ListFriends(ctx context.Context, userID string) ([]Friendship, error) {
	if !validID(userID) {
		return nil, ErrInvalidInput
	}
	return s.repository.ListFriendships(ctx, userID)
}

func (s *Service) Invite(ctx context.Context, requesterID, addresseeID string) (Friendship, error) {
	if !validID(requesterID) || !validID(addresseeID) || requesterID == addresseeID {
		return Friendship{}, ErrInvalidInput
	}
	if err := s.recoveryGuard.Check(ctx, requesterID); err != nil {
		return Friendship{}, err
	}
	return s.repository.Invite(ctx, requesterID, addresseeID, s.now().UTC())
}

func (s *Service) AcceptInvitation(ctx context.Context, userID, friendshipID string) (Friendship, error) {
	if !validID(userID) || !validID(friendshipID) {
		return Friendship{}, ErrInvalidInput
	}
	return s.repository.AcceptInvitation(ctx, userID, friendshipID, s.now().UTC())
}

func (s *Service) DeclineInvitation(ctx context.Context, userID, friendshipID string) (Friendship, error) {
	if !validID(userID) || !validID(friendshipID) {
		return Friendship{}, ErrInvalidInput
	}
	return s.repository.DeclineInvitation(ctx, userID, friendshipID, s.now().UTC())
}

func (s *Service) BlockFriend(ctx context.Context, userID, friendshipID string) (Friendship, error) {
	if !validID(userID) || !validID(friendshipID) {
		return Friendship{}, ErrInvalidInput
	}
	return s.repository.BlockFriendship(ctx, userID, friendshipID, s.now().UTC())
}

func (s *Service) RemoveFriend(ctx context.Context, userID, friendshipID string) error {
	if !validID(userID) || !validID(friendshipID) {
		return ErrInvalidInput
	}
	return s.repository.RemoveFriendship(ctx, userID, friendshipID, s.now().UTC())
}

func (s *Service) ListGrants(ctx context.Context, ownerID string) ([]Grant, error) {
	if !validID(ownerID) {
		return nil, ErrInvalidInput
	}
	return s.repository.ListGrants(ctx, ownerID)
}

func (s *Service) PutGrant(ctx context.Context, ownerID, viewerID string, input GrantInput) (Grant, error) {
	if !validID(ownerID) || !validID(viewerID) || ownerID == viewerID || !validGrant(input) {
		return Grant{}, ErrInvalidInput
	}
	// During the cooldown every PUT is refused, including scope changes of an
	// active grant: a taken-over account must not widen what it shares.
	// Stopping (DELETE) stays available.
	if err := s.recoveryGuard.Check(ctx, ownerID); err != nil {
		return Grant{}, err
	}
	return s.repository.PutGrant(ctx, ownerID, viewerID, input, s.now().UTC())
}

// ResumeGrant re-activates a grant that an administrator-assisted reset of
// the viewer paused. Only the location owner may call it.
func (s *Service) ResumeGrant(ctx context.Context, ownerID, viewerID string) (Grant, error) {
	if !validID(ownerID) || !validID(viewerID) || ownerID == viewerID {
		return Grant{}, ErrInvalidInput
	}
	resumer, ok := s.repository.(GrantResumer)
	if !ok {
		return Grant{}, ErrNotFound
	}
	if err := s.recoveryGuard.Check(ctx, ownerID); err != nil {
		return Grant{}, err
	}
	return resumer.ResumeGrant(ctx, ownerID, viewerID, s.now().UTC())
}

func (s *Service) RevokeGrant(ctx context.Context, ownerID, viewerID string) error {
	if !validID(ownerID) || !validID(viewerID) || ownerID == viewerID {
		return ErrInvalidInput
	}
	_, err := s.repository.RevokeGrant(ctx, ownerID, viewerID, s.now().UTC())
	return err
}

// CanViewLatest is the single policy gate future location endpoints must call
// for every viewer/owner pair. It is evaluated against current database state.
func (s *Service) CanViewLatest(ctx context.Context, viewerID, ownerID string) (bool, error) {
	if !validID(viewerID) || !validID(ownerID) || viewerID == ownerID {
		return false, nil
	}
	return s.repository.CanViewLatest(ctx, viewerID, ownerID)
}

func validGrant(input GrantInput) bool {
	if !input.CanViewLatest {
		return false
	}
	return true
}

func validID(value string) bool {
	return uuidPattern.MatchString(strings.ToLower(value))
}
