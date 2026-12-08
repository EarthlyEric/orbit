package location

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultHistoryRetentionMaxDays = 30
	MinHistoryRetentionDays        = 1
	MaxHistoryRetentionDays        = 90
	MaxHistoryQueryRange           = 7 * 24 * time.Hour
	MaxHistoryAge                  = 90 * 24 * time.Hour
	DefaultHistoryTripPageSize     = 20
	MaxHistoryTripPageSize         = 50
	DefaultHistoryRoutePageSize    = 250
	MaxHistoryRoutePageSize        = 500
	HistoryRouteGapThreshold       = 2 * time.Minute
	HistoryTripBreakThreshold      = 30 * time.Minute
	HistoryMinTripDistanceMeters   = 50.0
)

var (
	ErrHistoryInvalidInput = errors.New("invalid history input")
	ErrHistoryForbidden    = errors.New("history access denied")
	ErrHistoryNotFound     = errors.New("history not found")
)

type HistoryPreferences struct {
	Enabled          bool `json:"enabled"`
	RetentionDays    int  `json:"retention_days"`
	MaxRetentionDays int  `json:"max_retention_days"`
}

type HistoryPreferenceUpdate struct {
	Enabled       bool
	RetentionDays int
}

type HistoryTrip struct {
	ID          string    `json:"id"`
	StartAt     time.Time `json:"start_at"`
	EndAt       time.Time `json:"end_at"`
	DistanceM   float64   `json:"estimated_distance_m"`
	SampleCount int       `json:"sample_count"`
	GapCount    int       `json:"gap_count"`
}

type HistoryTripPage struct {
	Items          []HistoryTrip `json:"items"`
	NextCursor     string        `json:"next_cursor,omitempty"`
	HistoryEnabled bool          `json:"history_enabled"`
	HasMore        bool          `json:"-"`
}

type HistoryPoint struct {
	RecordedAt time.Time `json:"recorded_at"`
	Latitude   float64   `json:"lat"`
	Longitude  float64   `json:"lon"`
	AccuracyM  float64   `json:"accuracy_m"`
	GapBefore  bool      `json:"gap_before"`
	CursorID   string    `json:"-"`
}

type HistoryRoutePage struct {
	TripID     string         `json:"trip_id"`
	Points     []HistoryPoint `json:"points"`
	NextCursor string         `json:"next_cursor,omitempty"`
	HasMore    bool           `json:"-"`
}

type HistoryTripQuery struct {
	From   time.Time
	To     time.Time
	Limit  int
	Cursor string
}

type HistoryRouteQuery struct {
	TripID string
	Limit  int
	Cursor string
}

type HistoryTripCursor struct {
	StartAt time.Time
	ID      string
}

type HistoryPointCursor struct {
	RecordedAt time.Time
	ID         string
}

type HistoryRepository interface {
	HistoryPreferences(context.Context, string, int) (HistoryPreferences, error)
	SetHistoryPreferences(context.Context, string, HistoryPreferenceUpdate, int, time.Time) (HistoryPreferences, error)
	ClearHistory(context.Context, string) error
	ListHistoryTrips(context.Context, string, string, HistoryTripQuery, *HistoryTripCursor, time.Time, int) (HistoryTripPage, error)
	ListHistoryRoute(context.Context, string, string, HistoryRouteQuery, *HistoryPointCursor, time.Time, int) (HistoryRoutePage, error)
	CleanupExpiredHistory(context.Context, time.Time, int) error
}

func (s *Service) HistoryPreferences(ctx context.Context, ownerID string) (HistoryPreferences, error) {
	if !validUUID(strings.ToLower(ownerID)) {
		return HistoryPreferences{}, ErrHistoryInvalidInput
	}
	repository, err := s.historyRepository()
	if err != nil {
		return HistoryPreferences{}, err
	}
	return repository.HistoryPreferences(ctx, strings.ToLower(ownerID), s.historyMaxDays)
}

func (s *Service) SetHistoryPreferences(ctx context.Context, ownerID string, update HistoryPreferenceUpdate) (HistoryPreferences, error) {
	if !validUUID(strings.ToLower(ownerID)) ||
		update.RetentionDays < MinHistoryRetentionDays ||
		update.RetentionDays > s.historyMaxDays {
		return HistoryPreferences{}, ErrHistoryInvalidInput
	}
	repository, err := s.historyRepository()
	if err != nil {
		return HistoryPreferences{}, err
	}
	return repository.SetHistoryPreferences(ctx, strings.ToLower(ownerID), update, s.historyMaxDays, s.now().UTC())
}

func (s *Service) ClearHistory(ctx context.Context, ownerID string) error {
	if !validUUID(strings.ToLower(ownerID)) {
		return ErrHistoryInvalidInput
	}
	repository, err := s.historyRepository()
	if err != nil {
		return err
	}
	return repository.ClearHistory(ctx, strings.ToLower(ownerID))
}

func (s *Service) ListHistoryTrips(ctx context.Context, viewerID, ownerID string, query HistoryTripQuery) (HistoryTripPage, error) {
	if !validUUID(strings.ToLower(viewerID)) || !validUUID(strings.ToLower(ownerID)) {
		return HistoryTripPage{}, ErrHistoryInvalidInput
	}
	if strings.EqualFold(viewerID, ownerID) {
		if err := s.recoveryGuard.Check(ctx, strings.ToLower(ownerID)); err != nil {
			return HistoryTripPage{}, err
		}
	}
	now := s.now().UTC()
	if !validHistoryRange(query.From, query.To, now) {
		return HistoryTripPage{}, ErrHistoryInvalidInput
	}
	if query.Limit == 0 {
		query.Limit = DefaultHistoryTripPageSize
	}
	if query.Limit < 1 || query.Limit > MaxHistoryTripPageSize {
		return HistoryTripPage{}, ErrHistoryInvalidInput
	}
	cursor, err := parseHistoryTripCursor(query.Cursor)
	if err != nil {
		return HistoryTripPage{}, err
	}
	query.From = query.From.UTC()
	query.To = query.To.UTC()
	repository, err := s.historyRepository()
	if err != nil {
		return HistoryTripPage{}, err
	}
	page, err := repository.ListHistoryTrips(
		ctx, strings.ToLower(viewerID), strings.ToLower(ownerID), query, cursor, now, s.historyMaxDays,
	)
	if err != nil {
		return HistoryTripPage{}, err
	}
	if page.HasMore && len(page.Items) > 0 {
		page.Items = page.Items[:query.Limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeHistoryTripCursor(HistoryTripCursor{StartAt: last.StartAt, ID: last.ID})
	}
	page.HasMore = false
	return page, nil
}

func (s *Service) ListHistoryRoute(ctx context.Context, viewerID, ownerID string, query HistoryRouteQuery) (HistoryRoutePage, error) {
	if !validUUID(strings.ToLower(viewerID)) || !validUUID(strings.ToLower(ownerID)) ||
		!validUUID(strings.ToLower(query.TripID)) {
		return HistoryRoutePage{}, ErrHistoryInvalidInput
	}
	if strings.EqualFold(viewerID, ownerID) {
		if err := s.recoveryGuard.Check(ctx, strings.ToLower(ownerID)); err != nil {
			return HistoryRoutePage{}, err
		}
	}
	if query.Limit == 0 {
		query.Limit = DefaultHistoryRoutePageSize
	}
	if query.Limit < 1 || query.Limit > MaxHistoryRoutePageSize {
		return HistoryRoutePage{}, ErrHistoryInvalidInput
	}
	cursor, err := parseHistoryPointCursor(query.Cursor)
	if err != nil {
		return HistoryRoutePage{}, err
	}
	query.TripID = strings.ToLower(query.TripID)
	repository, err := s.historyRepository()
	if err != nil {
		return HistoryRoutePage{}, err
	}
	page, err := repository.ListHistoryRoute(
		ctx, strings.ToLower(viewerID), strings.ToLower(ownerID), query, cursor, s.now().UTC(), s.historyMaxDays,
	)
	if err != nil {
		return HistoryRoutePage{}, err
	}
	if page.HasMore && len(page.Points) > 0 {
		page.Points = page.Points[:query.Limit]
		last := page.Points[len(page.Points)-1]
		// The database cursor uses the sample id as a tie-breaker. The API deliberately
		// keeps that identifier opaque and never returns it with route coordinates.
		page.NextCursor = encodeHistoryPointCursor(HistoryPointCursor{
			RecordedAt: last.RecordedAt,
			ID:         last.CursorID,
		})
	}
	page.HasMore = false
	return page, nil
}

func (s *Service) CleanupExpiredHistory(ctx context.Context) error {
	repository, err := s.historyRepository()
	if err != nil {
		return err
	}
	return repository.CleanupExpiredHistory(ctx, s.now().UTC(), s.historyMaxDays)
}

func (s *Service) historyRepository() (HistoryRepository, error) {
	repository, ok := s.repository.(HistoryRepository)
	if !ok || repository == nil {
		return nil, errors.New("location history repository unavailable")
	}
	return repository, nil
}

func validHistoryRange(from, to, now time.Time) bool {
	return !from.IsZero() && !to.IsZero() && to.After(from) &&
		to.Sub(from) <= MaxHistoryQueryRange &&
		!to.After(now.Add(MaxClockSkew)) &&
		!from.Before(now.Add(-MaxHistoryAge))
}

func parseHistoryTripCursor(raw string) (*HistoryTripCursor, error) {
	if raw == "" {
		return nil, nil
	}
	parts, err := decodeHistoryCursor(raw, 2)
	if err != nil {
		return nil, ErrHistoryInvalidInput
	}
	startAt, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || !validUUID(parts[1]) {
		return nil, ErrHistoryInvalidInput
	}
	return &HistoryTripCursor{StartAt: startAt.UTC(), ID: parts[1]}, nil
}

func parseHistoryPointCursor(raw string) (*HistoryPointCursor, error) {
	if raw == "" {
		return nil, nil
	}
	parts, err := decodeHistoryCursor(raw, 2)
	if err != nil {
		return nil, ErrHistoryInvalidInput
	}
	recordedAt, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || !validUUID(parts[1]) {
		return nil, ErrHistoryInvalidInput
	}
	return &HistoryPointCursor{RecordedAt: recordedAt.UTC(), ID: parts[1]}, nil
}

func encodeHistoryTripCursor(cursor HistoryTripCursor) string {
	return encodeHistoryCursor(cursor.StartAt.UTC().Format(time.RFC3339Nano), cursor.ID)
}

func encodeHistoryPointCursor(cursor HistoryPointCursor) string {
	return encodeHistoryCursor(cursor.RecordedAt.UTC().Format(time.RFC3339Nano), cursor.ID)
}

func encodeHistoryCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "|")))
}

func decodeHistoryCursor(raw string, expectedParts int) ([]string, error) {
	if len(raw) > 256 {
		return nil, fmt.Errorf("history cursor too long")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(string(decoded), "|")
	if len(parts) != expectedParts {
		return nil, fmt.Errorf("history cursor malformed")
	}
	return parts, nil
}
