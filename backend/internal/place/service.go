package place

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidInput = errors.New("invalid Place input")
	ErrNotFound     = errors.New("Place not found")
	ErrForbidden    = errors.New("Place access forbidden")
	ErrLimitReached = errors.New("Place limit reached")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const MaxPlacesPerOwner = 100

type IconKey string

const (
	IconHome   IconKey = "home"
	IconWork   IconKey = "work"
	IconSchool IconKey = "school"
	IconCustom IconKey = "custom"
)

type Place struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	IconKey   IconKey   `json:"icon_key"`
	Latitude  float64   `json:"lat"`
	Longitude float64   `json:"lon"`
	RadiusM   int       `json:"radius_m"`
	Priority  int       `json:"priority"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateInput struct {
	Name      string  `json:"name"`
	IconKey   IconKey `json:"icon_key"`
	Latitude  float64 `json:"lat"`
	Longitude float64 `json:"lon"`
	RadiusM   int     `json:"radius_m"`
	Priority  int     `json:"priority"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

type UpdateInput struct {
	Name      *string  `json:"name,omitempty"`
	IconKey   *IconKey `json:"icon_key,omitempty"`
	Latitude  *float64 `json:"lat,omitempty"`
	Longitude *float64 `json:"lon,omitempty"`
	RadiusM   *int     `json:"radius_m,omitempty"`
	Priority  *int     `json:"priority,omitempty"`
	Enabled   *bool    `json:"enabled,omitempty"`
}

type GeofenceOption struct {
	PlaceID string `json:"place_id"`
}

type GeofenceSubscription struct {
	PlaceID   string    `json:"place_id"`
	Alias     string    `json:"alias"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SubscriptionInput struct {
	Alias   string `json:"alias"`
	Enabled bool   `json:"enabled"`
}

type Repository interface {
	ListOwnedPlaces(context.Context, string) ([]Place, error)
	CreateOwnedPlace(context.Context, string, CreateInput, time.Time) (Place, error)
	UpdateOwnedPlace(context.Context, string, string, UpdateInput, time.Time) (Place, error)
	DeleteOwnedPlace(context.Context, string, string, time.Time) error
	ListGeofenceOptions(context.Context, string, string) ([]GeofenceOption, error)
	ListGeofenceSubscriptions(context.Context, string, string) ([]GeofenceSubscription, error)
	PutGeofenceSubscription(context.Context, string, string, string, SubscriptionInput, time.Time) (GeofenceSubscription, error)
	DeleteGeofenceSubscription(context.Context, string, string, string, time.Time) error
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

func (s *Service) ListOwned(ctx context.Context, ownerID string) ([]Place, error) {
	if s.repository == nil || !validUUID(ownerID) {
		return nil, ErrInvalidInput
	}
	return s.repository.ListOwnedPlaces(ctx, ownerID)
}

func (s *Service) Create(ctx context.Context, ownerID string, input CreateInput) (Place, error) {
	if s.repository == nil || !validUUID(ownerID) {
		return Place{}, ErrInvalidInput
	}
	normalized, ok := normalizeCreateInput(input)
	if !ok {
		return Place{}, ErrInvalidInput
	}
	return s.repository.CreateOwnedPlace(ctx, ownerID, normalized, s.now().UTC())
}

func (s *Service) Update(ctx context.Context, ownerID, placeID string, input UpdateInput) (Place, error) {
	if s.repository == nil || !validUUID(ownerID) || !validUUID(placeID) || !validUpdateInput(input) {
		return Place{}, ErrInvalidInput
	}
	if input.Name != nil {
		value := strings.TrimSpace(*input.Name)
		input.Name = &value
	}
	return s.repository.UpdateOwnedPlace(ctx, ownerID, placeID, input, s.now().UTC())
}

func (s *Service) Delete(ctx context.Context, ownerID, placeID string) error {
	if s.repository == nil || !validUUID(ownerID) || !validUUID(placeID) {
		return ErrInvalidInput
	}
	return s.repository.DeleteOwnedPlace(ctx, ownerID, placeID, s.now().UTC())
}

func (s *Service) GeofenceOptions(ctx context.Context, viewerID, ownerID string) ([]GeofenceOption, error) {
	if s.repository == nil || !validUUID(viewerID) || !validUUID(ownerID) || viewerID == ownerID {
		return nil, ErrInvalidInput
	}
	return s.repository.ListGeofenceOptions(ctx, viewerID, ownerID)
}

func (s *Service) GeofenceSubscriptions(ctx context.Context, viewerID, ownerID string) ([]GeofenceSubscription, error) {
	if s.repository == nil || !validUUID(viewerID) || !validUUID(ownerID) || viewerID == ownerID {
		return nil, ErrInvalidInput
	}
	return s.repository.ListGeofenceSubscriptions(ctx, viewerID, ownerID)
}

func (s *Service) SubscribeGeofence(
	ctx context.Context, viewerID, ownerID, placeID string, input SubscriptionInput,
) (GeofenceSubscription, error) {
	if s.repository == nil || !validUUID(viewerID) || !validUUID(ownerID) || !validUUID(placeID) ||
		viewerID == ownerID {
		return GeofenceSubscription{}, ErrInvalidInput
	}
	alias := strings.TrimSpace(input.Alias)
	if alias == "" || utf8.RuneCountInString(alias) > 80 || containsControl(alias) {
		return GeofenceSubscription{}, ErrInvalidInput
	}
	input.Alias = alias
	return s.repository.PutGeofenceSubscription(ctx, viewerID, ownerID, placeID, input, s.now().UTC())
}

func (s *Service) UnsubscribeGeofence(ctx context.Context, viewerID, ownerID, placeID string) error {
	if s.repository == nil || !validUUID(viewerID) || !validUUID(ownerID) || !validUUID(placeID) ||
		viewerID == ownerID {
		return ErrInvalidInput
	}
	return s.repository.DeleteGeofenceSubscription(ctx, viewerID, ownerID, placeID, s.now().UTC())
}

func normalizeCreateInput(input CreateInput) (CreateInput, bool) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || containsControl(input.Name) ||
		!validIcon(input.IconKey) || !validCoordinates(input.Latitude, input.Longitude) ||
		input.RadiusM < MinRadiusMeters || input.RadiusM > MaxRadiusMeters ||
		input.Priority < -100 || input.Priority > 100 {
		return CreateInput{}, false
	}
	if input.Enabled == nil {
		enabled := true
		input.Enabled = &enabled
	}
	return input, true
}

func validUpdateInput(input UpdateInput) bool {
	if input.Name == nil && input.IconKey == nil && input.Latitude == nil &&
		input.Longitude == nil && input.RadiusM == nil && input.Priority == nil && input.Enabled == nil {
		return false
	}
	if (input.Latitude == nil) != (input.Longitude == nil) {
		return false
	}
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" || utf8.RuneCountInString(name) > 80 || containsControl(name) {
			return false
		}
	}
	if input.IconKey != nil && !validIcon(*input.IconKey) {
		return false
	}
	if input.Latitude != nil && !validCoordinates(*input.Latitude, *input.Longitude) {
		return false
	}
	if input.RadiusM != nil && (*input.RadiusM < MinRadiusMeters || *input.RadiusM > MaxRadiusMeters) {
		return false
	}
	if input.Priority != nil && (*input.Priority < -100 || *input.Priority > 100) {
		return false
	}
	return true
}

func validCoordinates(latitude, longitude float64) bool {
	return !math.IsNaN(latitude) && !math.IsInf(latitude, 0) &&
		!math.IsNaN(longitude) && !math.IsInf(longitude, 0) &&
		latitude >= -90 && latitude <= 90 && longitude >= -180 && longitude <= 180
}

func validIcon(icon IconKey) bool {
	switch icon {
	case IconHome, IconWork, IconSchool, IconCustom:
		return true
	default:
		return false
	}
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(strings.ToLower(value))
}

func containsControl(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}
