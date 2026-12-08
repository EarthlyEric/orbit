package realtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"time"

	"example.com/orbit/backend/internal/auth"
)

const TicketTTL = 30 * time.Second

var (
	ErrInvalidTicket = errors.New("invalid realtime ticket")
	ErrUnavailable   = errors.New("realtime service unavailable")
	uuidPattern      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	ticketPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

type TicketIdentity struct {
	SessionID    string
	UserID       string
	InstanceID   string
	AuthRevision int64
}

type Ticket struct {
	Token     string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

type TicketRepository interface {
	CreateRealtimeTicket(context.Context, string, string, string, string, time.Time, time.Time) (time.Time, error)
	ConsumeRealtimeTicket(context.Context, string, string, time.Time) (TicketIdentity, error)
	RealtimeSessionActive(context.Context, TicketIdentity, time.Time) (bool, error)
}

type Service struct {
	repository TicketRepository
	instanceID string
	now        func() time.Time
}

func NewService(repository TicketRepository, instanceID string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repository: repository, instanceID: instanceID, now: now}
}

func (s *Service) CreateTicket(ctx context.Context, principal auth.Principal) (Ticket, error) {
	if s == nil || s.repository == nil || !validUUID(s.instanceID) ||
		!validUUID(principal.SessionID) || !validUUID(principal.UserID) || principal.DeviceID == nil {
		return Ticket{}, ErrUnavailable
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Ticket{}, ErrUnavailable
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	now := s.now().UTC()
	expiresAt := now.Add(TicketTTL)
	expiresAt, err := s.repository.CreateRealtimeTicket(
		ctx, principal.SessionID, principal.UserID, s.instanceID, hex.EncodeToString(digest[:]), now, expiresAt,
	)
	if err != nil {
		return Ticket{}, err
	}
	return Ticket{Token: token, ExpiresAt: expiresAt.UTC()}, nil
}

func (s *Service) ConsumeTicket(ctx context.Context, token string) (TicketIdentity, error) {
	if s == nil || s.repository == nil || !validUUID(s.instanceID) || !ticketPattern.MatchString(token) {
		return TicketIdentity{}, ErrInvalidTicket
	}
	digest := sha256.Sum256([]byte(token))
	identity, err := s.repository.ConsumeRealtimeTicket(
		ctx, hex.EncodeToString(digest[:]), s.instanceID, s.now().UTC(),
	)
	if err != nil {
		return TicketIdentity{}, ErrInvalidTicket
	}
	if identity.InstanceID != s.instanceID {
		return TicketIdentity{}, ErrInvalidTicket
	}
	return identity, nil
}

func (s *Service) SessionActive(ctx context.Context, identity TicketIdentity) (bool, error) {
	if s == nil || s.repository == nil || identity.InstanceID != s.instanceID {
		return false, ErrUnavailable
	}
	return s.repository.RealtimeSessionActive(ctx, identity, s.now().UTC())
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(value)
}

func TokenHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
