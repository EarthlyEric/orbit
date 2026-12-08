package location

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"example.com/orbit/backend/internal/recoveryguard"
)

const (
	MaxAccuracyMeters       = 10_000.0
	MaxSpeedMetersPerSecond = 120.0
	MaxSpeedAccuracyMPS     = 50.0

	TrustedSpeedAccuracyMPS = 5.0
	MovingThresholdMPS      = 1.0
	StationaryThresholdMPS  = 0.7
	MaxClockSkew            = 2 * time.Minute
	MaxIngestAge            = 24 * time.Hour
	MaxFreshAge             = 120 * time.Second
	MaxDelayedAge           = 15 * time.Minute
	MaxMotionSampleGap      = 120 * time.Second
	MinMovingWindow         = 15 * time.Second
	MinStationaryWindow     = 30 * time.Second
	MaxMotionAccuracyMeters = 100.0
	DefaultGeofenceCooldown = 300
)

var (
	ErrInvalidInput       = errors.New("invalid location input")
	ErrDeviceNotAvailable = errors.New("device not available")
	ErrRateLimited        = errors.New("location rate limited")
	ErrUnreasonableJump   = errors.New("location jump rejected")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type IngestInput struct {
	ClientEventID    string
	DeviceID         string
	RecordedAt       time.Time
	Latitude         float64
	Longitude        float64
	AccuracyM        float64
	SpeedMPS         *float64
	SpeedAccuracyMPS *float64
	BatteryPct       *int
	IsCharging       *bool
}

type IngestReceipt struct {
	EventID    string    `json:"event_id"`
	ReceivedAt time.Time `json:"received_at"`
	Duplicate  bool      `json:"-"`
	Superseded bool      `json:"-"`
}

type IngestRepository interface {
	IngestLocation(context.Context, string, IngestInput, time.Time, int, int) (IngestReceipt, error)
	CleanupExpiredLocations(context.Context, time.Time) error
}

type LatestRecord struct {
	OwnerID          string
	Latitude         float64
	Longitude        float64
	AccuracyM        float64
	RecordedAt       time.Time
	ReceivedAt       time.Time
	MotionState      MotionState
	SpeedMPS         *float64
	SpeedAccuracyMPS *float64
	BatteryPct       *int
	IsCharging       *bool
	CanViewBattery   bool
	CurrentPlace     *PlaceSummary
	CanViewPlace     bool
}

type PlaceSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IconKey string `json:"icon_key"`
}

type VisibleLocation struct {
	OwnerID        string        `json:"owner_id"`
	Latitude       float64       `json:"lat"`
	Longitude      float64       `json:"lon"`
	AccuracyM      float64       `json:"accuracy_m"`
	RecordedAt     time.Time     `json:"recorded_at"`
	Freshness      Freshness     `json:"freshness"`
	BatteryPct     *int          `json:"battery_pct"`
	IsCharging     *bool         `json:"is_charging"`
	MotionState    MotionState   `json:"motion_state"`
	LastReportedAt time.Time     `json:"last_reported_at"`
	SpeedKPH       *float64      `json:"speed_kph"`
	CurrentPlace   *PlaceSummary `json:"current_place"`
}

type LatestRepository interface {
	LatestForOwner(context.Context, string, time.Time) (*LatestRecord, error)
	LatestForFriends(context.Context, string, time.Time) ([]LatestRecord, error)
	CanViewOwner(context.Context, string, string) (bool, error)
}

type Service struct {
	repository              IngestRepository
	now                     func() time.Time
	historyMaxDays          int
	geofenceCooldownSeconds int
	// recoveryGuard blocks reading one's own history during the 24 h
	// post-recovery cooldown (ADR 0030 §5).
	recoveryGuard *recoveryguard.Guard
}

func NewService(repository IngestRepository, now func() time.Time) *Service {
	return NewServiceWithPolicy(repository, now, DefaultHistoryRetentionMaxDays, DefaultGeofenceCooldown)
}

func NewServiceWithHistoryRetention(repository IngestRepository, now func() time.Time, maxDays int) *Service {
	return NewServiceWithPolicy(repository, now, maxDays, DefaultGeofenceCooldown)
}

func NewServiceWithPolicy(repository IngestRepository, now func() time.Time, maxDays, geofenceCooldownSeconds int) *Service {
	if now == nil {
		now = time.Now
	}
	if maxDays < MinHistoryRetentionDays || maxDays > MaxHistoryRetentionDays {
		maxDays = DefaultHistoryRetentionMaxDays
	}
	if geofenceCooldownSeconds < 30 || geofenceCooldownSeconds > 3600 {
		geofenceCooldownSeconds = DefaultGeofenceCooldown
	}
	service := &Service{
		repository: repository, now: now, historyMaxDays: maxDays,
		geofenceCooldownSeconds: geofenceCooldownSeconds,
	}
	if source, ok := repository.(recoveryguard.Source); ok {
		service.recoveryGuard = recoveryguard.New(source, now)
	}
	return service
}

func (s *Service) Ingest(ctx context.Context, ownerID string, input IngestInput) (IngestReceipt, error) {
	now := s.now().UTC()
	if s.repository == nil || !validUUID(strings.ToLower(ownerID)) || !validInput(input, now) {
		return IngestReceipt{}, ErrInvalidInput
	}
	input.DeviceID = strings.ToLower(input.DeviceID)
	input.ClientEventID = strings.ToLower(input.ClientEventID)
	input.RecordedAt = input.RecordedAt.UTC()
	return s.repository.IngestLocation(
		ctx, strings.ToLower(ownerID), input, now, s.historyMaxDays, s.geofenceCooldownSeconds,
	)
}

func (s *Service) CleanupExpired(ctx context.Context) error {
	if s.repository == nil {
		return errors.New("location repository unavailable")
	}
	return s.repository.CleanupExpiredLocations(ctx, s.now().UTC())
}

func (s *Service) LatestForOwner(ctx context.Context, ownerID string) (*VisibleLocation, error) {
	if !validUUID(strings.ToLower(ownerID)) {
		return nil, ErrInvalidInput
	}
	repository, ok := s.repository.(LatestRepository)
	if !ok || repository == nil {
		return nil, errors.New("location query repository unavailable")
	}
	now := s.now().UTC()
	record, err := repository.LatestForOwner(ctx, strings.ToLower(ownerID), now)
	if err != nil || record == nil {
		return nil, err
	}
	visible := visibleLocation(*record, now, true)
	return &visible, nil
}

func (s *Service) LatestForFriends(ctx context.Context, viewerID string) ([]VisibleLocation, error) {
	if !validUUID(strings.ToLower(viewerID)) {
		return nil, ErrInvalidInput
	}
	repository, ok := s.repository.(LatestRepository)
	if !ok || repository == nil {
		return nil, errors.New("location query repository unavailable")
	}
	now := s.now().UTC()
	records, err := repository.LatestForFriends(ctx, strings.ToLower(viewerID), now)
	if err != nil {
		return nil, err
	}
	items := make([]VisibleLocation, 0, len(records))
	for _, record := range records {
		items = append(items, visibleLocation(record, now, record.CanViewBattery))
	}
	return items, nil
}

func (s *Service) CanViewOwner(ctx context.Context, viewerID, ownerID string) (bool, error) {
	if !validUUID(strings.ToLower(viewerID)) || !validUUID(strings.ToLower(ownerID)) {
		return false, ErrInvalidInput
	}
	repository, ok := s.repository.(LatestRepository)
	if !ok || repository == nil {
		return false, errors.New("location query repository unavailable")
	}
	return repository.CanViewOwner(ctx, strings.ToLower(viewerID), strings.ToLower(ownerID))
}

func visibleLocation(record LatestRecord, now time.Time, canViewBattery bool) VisibleLocation {
	freshness := FreshnessAt(record.RecordedAt, now)
	motion := record.MotionState
	if freshness != Fresh {
		motion = MotionUnknown
	}
	var speedKPH *float64
	if freshness == Fresh && record.SpeedMPS != nil && record.SpeedAccuracyMPS != nil &&
		finite(*record.SpeedMPS) && finite(*record.SpeedAccuracyMPS) &&
		*record.SpeedAccuracyMPS <= TrustedSpeedAccuracyMPS {
		rounded := math.Round(*record.SpeedMPS*36) / 10
		speedKPH = &rounded
	}
	batteryPct := cloneInt(record.BatteryPct)
	isCharging := cloneBool(record.IsCharging)
	var currentPlace *PlaceSummary
	if freshness == Fresh && record.CanViewPlace && record.CurrentPlace != nil {
		place := *record.CurrentPlace
		currentPlace = &place
	}
	if !canViewBattery {
		batteryPct = nil
		isCharging = nil
	}
	return VisibleLocation{
		OwnerID:        record.OwnerID,
		Latitude:       record.Latitude,
		Longitude:      record.Longitude,
		AccuracyM:      record.AccuracyM,
		RecordedAt:     record.RecordedAt.UTC(),
		Freshness:      freshness,
		BatteryPct:     batteryPct,
		IsCharging:     isCharging,
		MotionState:    motion,
		LastReportedAt: record.ReceivedAt.UTC(),
		SpeedKPH:       speedKPH,
		CurrentPlace:   currentPlace,
	}
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	result := *value
	return &result
}

func validInput(input IngestInput, now time.Time) bool {
	if !validUUID(strings.ToLower(input.DeviceID)) ||
		!validUUID(strings.ToLower(input.ClientEventID)) ||
		input.RecordedAt.IsZero() ||
		input.RecordedAt.Before(now.Add(-MaxIngestAge)) ||
		input.RecordedAt.After(now.Add(MaxClockSkew)) ||
		!finite(input.Latitude) || input.Latitude < -90 || input.Latitude > 90 ||
		!finite(input.Longitude) || input.Longitude < -180 || input.Longitude > 180 ||
		!finite(input.AccuracyM) || input.AccuracyM <= 0 || input.AccuracyM > MaxAccuracyMeters {
		return false
	}
	if (input.SpeedMPS == nil) != (input.SpeedAccuracyMPS == nil) {
		return false
	}
	if input.SpeedMPS != nil &&
		(!finite(*input.SpeedMPS) || *input.SpeedMPS < 0 || *input.SpeedMPS > MaxSpeedMetersPerSecond ||
			!finite(*input.SpeedAccuracyMPS) || *input.SpeedAccuracyMPS < 0 || *input.SpeedAccuracyMPS > MaxSpeedAccuracyMPS) {
		return false
	}
	return input.BatteryPct == nil || (*input.BatteryPct >= 0 && *input.BatteryPct <= 100)
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(value)
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

type Freshness string

const (
	Fresh   Freshness = "fresh"
	Delayed Freshness = "delayed"
	Offline Freshness = "offline"
)

type MotionState string

const (
	MotionMoving     MotionState = "moving"
	MotionStationary MotionState = "stationary"
	MotionUnknown    MotionState = "unknown"
)

func FreshnessAt(recordedAt, now time.Time) Freshness {
	age := now.Sub(recordedAt)
	switch {
	case age <= MaxFreshAge:
		return Fresh
	case age <= MaxDelayedAge:
		return Delayed
	default:
		return Offline
	}
}

type MotionWindow struct {
	State                     MotionState
	MovingSampleCount         int16
	MovingWindowStartedAt     *time.Time
	StationarySampleCount     int16
	StationaryWindowStartedAt *time.Time
}

type PreviousMotion struct {
	RecordedAt                time.Time
	AccuracyM                 float64
	MovingSampleCount         int16
	MovingWindowStartedAt     *time.Time
	StationarySampleCount     int16
	StationaryWindowStartedAt *time.Time
}

// DeriveMotion accepts only trusted speed evidence. Coordinate displacement is
// used only for a conservative stationary classification, never to invent speed.
func DeriveMotion(input IngestInput, previous *PreviousMotion, displacementM float64) MotionWindow {
	result := MotionWindow{State: MotionUnknown}
	if input.SpeedMPS != nil && input.SpeedAccuracyMPS != nil {
		if *input.SpeedAccuracyMPS <= TrustedSpeedAccuracyMPS {
			return deriveTrustedSpeedMotion(input, previous)
		}
		// Contradictory, low-confidence speed must not be replaced by a
		// position-only stationary guess.
		return result
	}
	if input.SpeedMPS == nil {
		if previous != nil && finite(displacementM) && input.AccuracyM <= MaxMotionAccuracyMeters &&
			previous.AccuracyM <= MaxMotionAccuracyMeters &&
			input.RecordedAt.Sub(previous.RecordedAt) >= MinStationaryWindow &&
			displacementM <= input.AccuracyM+previous.AccuracyM {
			result.State = MotionStationary
		}
		return result
	}
	return result
}

func deriveTrustedSpeedMotion(input IngestInput, previous *PreviousMotion) MotionWindow {
	result := MotionWindow{State: MotionUnknown}
	gap := time.Duration(0)
	if previous != nil {
		gap = input.RecordedAt.Sub(previous.RecordedAt)
	}
	if *input.SpeedMPS-*input.SpeedAccuracyMPS >= MovingThresholdMPS {
		result.MovingSampleCount = 1
		result.MovingWindowStartedAt = timePointer(input.RecordedAt)
		if previous != nil && gap > 0 && gap <= MaxMotionSampleGap &&
			previous.MovingSampleCount > 0 && previous.MovingWindowStartedAt != nil {
			result.MovingSampleCount = previous.MovingSampleCount + 1
			if result.MovingSampleCount > 3 {
				result.MovingSampleCount = 3
			}
			result.MovingWindowStartedAt = cloneTime(previous.MovingWindowStartedAt)
		}
		if result.MovingSampleCount >= 3 &&
			input.RecordedAt.Sub(*result.MovingWindowStartedAt) >= MinMovingWindow {
			result.State = MotionMoving
		}
		return result
	}

	if *input.SpeedMPS+*input.SpeedAccuracyMPS < StationaryThresholdMPS {
		result.StationarySampleCount = 1
		result.StationaryWindowStartedAt = timePointer(input.RecordedAt)
		if previous != nil && gap > 0 && gap <= MaxMotionSampleGap &&
			previous.StationarySampleCount > 0 && previous.StationaryWindowStartedAt != nil {
			result.StationarySampleCount = previous.StationarySampleCount + 1
			if result.StationarySampleCount > 2 {
				result.StationarySampleCount = 2
			}
			result.StationaryWindowStartedAt = cloneTime(previous.StationaryWindowStartedAt)
		}
		if result.StationarySampleCount >= 2 &&
			input.RecordedAt.Sub(*result.StationaryWindowStartedAt) >= MinStationaryWindow {
			result.State = MotionStationary
		}
		return result
	}

	return result
}

func timePointer(value time.Time) *time.Time {
	utc := value.UTC()
	return &utc
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	return timePointer(*value)
}
