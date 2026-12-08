package device

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"example.com/orbit/backend/internal/auth"
)

var (
	ErrInvalidInput = errors.New("invalid device input")
	ErrForbidden    = errors.New("device operation forbidden")
	ErrNotFound     = errors.New("device not found")
	ErrConflict     = errors.New("device registration conflict")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Device struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Platform      string     `json:"platform"`
	AppVersion    *string    `json:"app_version"`
	IsPrimary     bool       `json:"is_primary"`
	Status        string     `json:"status"`
	LastSeenAt    *time.Time `json:"last_seen_at"`
	BatteryPct    *int       `json:"battery_pct"`
	BatteryShared bool       `json:"battery_shared"`
}

type RegisterInput struct {
	ID         string
	Name       string
	Platform   string
	AppVersion string
}

type UpdateInput struct {
	IsPrimary     *bool
	BatteryShared *bool
}

type Repository interface {
	ListDevices(context.Context, string) ([]Device, error)
	RegisterDevice(context.Context, auth.Principal, RegisterInput, time.Time) (Device, error)
	UpdateDevice(context.Context, string, string, UpdateInput, time.Time) (Device, error)
	RevokeDevice(context.Context, string, string, time.Time) error
}

type Service struct {
	repository Repository
	now        func() time.Time
}

func NewService(repository Repository, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repository: repository, now: now}
}

func (s *Service) List(ctx context.Context, principal auth.Principal) ([]Device, error) {
	if s.repository == nil || !validPrincipal(principal) {
		return nil, auth.ErrUnauthenticated
	}
	return s.repository.ListDevices(ctx, principal.UserID)
}

func (s *Service) Register(ctx context.Context, principal auth.Principal, input RegisterInput) (Device, error) {
	if s.repository == nil || !validPrincipal(principal) {
		return Device{}, auth.ErrUnauthenticated
	}
	input.ID = strings.ToLower(strings.TrimSpace(input.ID))
	input.Name = strings.TrimSpace(input.Name)
	input.Platform = strings.ToLower(strings.TrimSpace(input.Platform))
	input.AppVersion = strings.TrimSpace(input.AppVersion)
	if !uuidPattern.MatchString(input.ID) || !validName(input.Name) ||
		input.Platform != "android" || !validOptionalText(input.AppVersion, 80) {
		return Device{}, ErrInvalidInput
	}
	return s.repository.RegisterDevice(ctx, principal, input, s.now().UTC())
}

func (s *Service) Update(ctx context.Context, principal auth.Principal, id string, input UpdateInput) (Device, error) {
	if s.repository == nil || !validPrincipal(principal) {
		return Device{}, auth.ErrUnauthenticated
	}
	id = strings.ToLower(strings.TrimSpace(id))
	if !uuidPattern.MatchString(id) || (input.IsPrimary == nil && input.BatteryShared == nil) {
		return Device{}, ErrInvalidInput
	}
	return s.repository.UpdateDevice(ctx, principal.UserID, id, input, s.now().UTC())
}

func (s *Service) Revoke(ctx context.Context, principal auth.Principal, id string) error {
	if s.repository == nil || !validPrincipal(principal) {
		return auth.ErrUnauthenticated
	}
	id = strings.ToLower(strings.TrimSpace(id))
	if !uuidPattern.MatchString(id) {
		return ErrInvalidInput
	}
	return s.repository.RevokeDevice(ctx, principal.UserID, id, s.now().UTC())
}

func validPrincipal(principal auth.Principal) bool {
	return uuidPattern.MatchString(strings.ToLower(principal.SessionID)) &&
		uuidPattern.MatchString(strings.ToLower(principal.UserID))
}

func validName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

func validOptionalText(value string, maxRunes int) bool {
	if utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}
