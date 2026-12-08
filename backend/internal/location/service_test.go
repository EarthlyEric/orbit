package location

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

const (
	testOwnerID  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	testDeviceID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	testEventID  = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

type testRepository struct {
	calls                   int
	ownerID                 string
	input                   IngestInput
	received                time.Time
	historyMaxDays          int
	geofenceCooldownSeconds int
	result                  IngestReceipt
	err                     error
	latestOwner             *LatestRecord
	latestFriends           []LatestRecord
	latestErr               error
}

func (r *testRepository) IngestLocation(_ context.Context, ownerID string, input IngestInput, receivedAt time.Time, historyMaxDays, geofenceCooldownSeconds int) (IngestReceipt, error) {
	r.calls++
	r.ownerID = ownerID
	r.input = input
	r.received = receivedAt
	r.historyMaxDays = historyMaxDays
	r.geofenceCooldownSeconds = geofenceCooldownSeconds
	if r.result.EventID == "" {
		r.result = IngestReceipt{EventID: input.ClientEventID, ReceivedAt: receivedAt}
	}
	return r.result, r.err
}

func (*testRepository) CleanupExpiredLocations(context.Context, time.Time) error {
	return nil
}

func (r *testRepository) LatestForOwner(_ context.Context, _ string, _ time.Time) (*LatestRecord, error) {
	return r.latestOwner, r.latestErr
}

func (r *testRepository) LatestForFriends(_ context.Context, _ string, _ time.Time) ([]LatestRecord, error) {
	return r.latestFriends, r.latestErr
}

func (*testRepository) CanViewOwner(context.Context, string, string) (bool, error) {
	return true, nil
}

func TestIngestValidatesAndCanonicalizesBeforeRepository(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.FixedZone("test", 3600))
	repository := &testRepository{}
	service := NewService(repository, func() time.Time { return now })
	input := validTestInput(now.UTC())
	input.ClientEventID = "CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC"
	input.DeviceID = "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB"

	receipt, err := service.Ingest(context.Background(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", input)
	if err != nil {
		t.Fatal(err)
	}
	if repository.calls != 1 ||
		repository.ownerID != testOwnerID ||
		repository.input.DeviceID != testDeviceID ||
		repository.input.ClientEventID != testEventID ||
		!repository.received.Equal(now.UTC()) {
		t.Fatalf("repository received noncanonical ingest: calls=%d owner=%q input=%+v received=%s",
			repository.calls, repository.ownerID, repository.input, repository.received)
	}
	if !receipt.ReceivedAt.Equal(now.UTC()) {
		t.Fatalf("receipt used a client timestamp instead of server time: %s", receipt.ReceivedAt)
	}
	if repository.historyMaxDays != DefaultHistoryRetentionMaxDays {
		t.Fatalf("repository received wrong history cap: got %d", repository.historyMaxDays)
	}
	if repository.geofenceCooldownSeconds != DefaultGeofenceCooldown {
		t.Fatalf("repository received wrong geofence cooldown: got %d", repository.geofenceCooldownSeconds)
	}
}

func TestIngestRejectsInvalidCoordinatesTimeAndSpeed(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		mutate func(*IngestInput)
	}{
		{name: "invalid owner", mutate: func(input *IngestInput) { input.DeviceID = "not-a-uuid" }},
		{name: "latitude out of range", mutate: func(input *IngestInput) { input.Latitude = 90.01 }},
		{name: "longitude out of range", mutate: func(input *IngestInput) { input.Longitude = -180.01 }},
		{name: "nonfinite latitude", mutate: func(input *IngestInput) { input.Latitude = math.NaN() }},
		{name: "zero accuracy", mutate: func(input *IngestInput) { input.AccuracyM = 0 }},
		{name: "accuracy too high", mutate: func(input *IngestInput) { input.AccuracyM = MaxAccuracyMeters + 1 }},
		{name: "too far future", mutate: func(input *IngestInput) { input.RecordedAt = now.Add(MaxClockSkew + time.Second) }},
		{name: "older than retention", mutate: func(input *IngestInput) { input.RecordedAt = now.Add(-MaxIngestAge - time.Second) }},
		{name: "speed pair incomplete", mutate: func(input *IngestInput) { input.SpeedMPS = floatPointer(2) }},
		{name: "speed negative", mutate: func(input *IngestInput) {
			input.SpeedMPS, input.SpeedAccuracyMPS = floatPointer(-0.1), floatPointer(0.1)
		}},
		{name: "speed exceeds physical bound", mutate: func(input *IngestInput) {
			input.SpeedMPS, input.SpeedAccuracyMPS = floatPointer(MaxSpeedMetersPerSecond+1), floatPointer(0.1)
		}},
		{name: "speed accuracy out of range", mutate: func(input *IngestInput) {
			input.SpeedMPS, input.SpeedAccuracyMPS = floatPointer(1), floatPointer(MaxSpeedAccuracyMPS+1)
		}},
		{name: "invalid battery", mutate: func(input *IngestInput) { input.BatteryPct = intPointer(101) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := &testRepository{}
			service := NewService(repository, func() time.Time { return now })
			input := validTestInput(now)
			tt.mutate(&input)
			_, err := service.Ingest(context.Background(), testOwnerID, input)
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("Ingest() error = %v, want ErrInvalidInput", err)
			}
			if repository.calls != 0 {
				t.Fatalf("invalid request reached repository: calls=%d", repository.calls)
			}
		})
	}
}

func TestFreshnessBoundaries(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		age  time.Duration
		want Freshness
	}{
		{name: "future clock skew", age: -MaxClockSkew, want: Fresh},
		{name: "fresh edge", age: MaxFreshAge, want: Fresh},
		{name: "delayed edge", age: MaxFreshAge + time.Nanosecond, want: Delayed},
		{name: "delayed upper edge", age: MaxDelayedAge, want: Delayed},
		{name: "offline", age: MaxDelayedAge + time.Nanosecond, want: Offline},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FreshnessAt(now.Add(-tt.age), now); got != tt.want {
				t.Fatalf("FreshnessAt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLatestViewsDowngradeStaleMotionAndGateBatteryFields(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	battery := 64
	charging := true
	speed := 4.04
	speedAccuracy := 0.2
	record := LatestRecord{
		OwnerID:          testOwnerID,
		Latitude:         25.033,
		Longitude:        121.5654,
		AccuracyM:        8,
		RecordedAt:       now.Add(-time.Minute),
		ReceivedAt:       now.Add(-50 * time.Second),
		MotionState:      MotionMoving,
		SpeedMPS:         &speed,
		SpeedAccuracyMPS: &speedAccuracy,
		BatteryPct:       &battery,
		IsCharging:       &charging,
	}
	repository := &testRepository{
		latestOwner:   &record,
		latestFriends: []LatestRecord{record},
	}
	service := NewService(repository, func() time.Time { return now })

	own, err := service.LatestForOwner(context.Background(), testOwnerID)
	if err != nil {
		t.Fatal(err)
	}
	if own == nil || own.Freshness != Fresh || own.MotionState != MotionMoving ||
		own.SpeedKPH == nil || *own.SpeedKPH != 14.5 || own.BatteryPct == nil ||
		*own.BatteryPct != battery || own.IsCharging == nil || !*own.IsCharging ||
		!own.LastReportedAt.Equal(record.ReceivedAt) || own.CurrentPlace != nil {
		t.Fatalf("owner latest view did not preserve trusted current data: %+v", own)
	}

	friends, err := service.LatestForFriends(context.Background(), testOwnerID)
	if err != nil || len(friends) != 1 {
		t.Fatalf("friend latest = %+v, %v", friends, err)
	}
	if friends[0].BatteryPct != nil || friends[0].IsCharging != nil {
		t.Fatalf("battery data escaped without explicit battery grant and device opt-in: %+v", friends[0])
	}

	record.RecordedAt = now.Add(-16 * time.Minute)
	repository.latestFriends[0] = record
	friends, err = service.LatestForFriends(context.Background(), testOwnerID)
	if err != nil || len(friends) != 1 {
		t.Fatalf("stale friend latest = %+v, %v", friends, err)
	}
	if friends[0].Freshness != Offline || friends[0].MotionState != MotionUnknown ||
		friends[0].SpeedKPH != nil || friends[0].CurrentPlace != nil {
		t.Fatalf("stale location retained current motion/speed/Place: %+v", friends[0])
	}
}

func TestLatestPlaceIsVisibleOnlyWhenFreshAndExplicitlyAuthorized(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	place := PlaceSummary{ID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", Name: "Home", IconKey: "home"}
	record := LatestRecord{
		OwnerID: testOwnerID, RecordedAt: now.Add(-time.Minute), ReceivedAt: now.Add(-time.Minute),
		CurrentPlace: &place, CanViewPlace: true,
	}
	repository := &testRepository{latestOwner: &record}
	service := NewService(repository, func() time.Time { return now })

	visible, err := service.LatestForOwner(context.Background(), testOwnerID)
	if err != nil || visible == nil || visible.CurrentPlace == nil || visible.CurrentPlace.Name != "Home" {
		t.Fatalf("fresh authorized Place was not visible: %+v, %v", visible, err)
	}

	record.CanViewPlace = false
	repository.latestOwner = &record
	visible, err = service.LatestForOwner(context.Background(), testOwnerID)
	if err != nil || visible == nil || visible.CurrentPlace != nil {
		t.Fatalf("Place escaped without independent permission: %+v, %v", visible, err)
	}

	record.CanViewPlace = true
	record.RecordedAt = now.Add(-MaxFreshAge - time.Nanosecond)
	repository.latestOwner = &record
	visible, err = service.LatestForOwner(context.Background(), testOwnerID)
	if err != nil || visible == nil || visible.CurrentPlace != nil {
		t.Fatalf("stale Place was shown as current: %+v, %v", visible, err)
	}
}

func TestLatestFriendsReturnsNonNilEmptyList(t *testing.T) {
	now := time.Now().UTC()
	service := NewService(&testRepository{}, func() time.Time { return now })
	items, err := service.LatestForFriends(context.Background(), testOwnerID)
	if err != nil {
		t.Fatal(err)
	}
	if items == nil || len(items) != 0 {
		t.Fatalf("empty friend latest should serialize as []: %#v", items)
	}
}

func TestMotionMovingNeedsThreeTrustedSamplesAcrossFifteenSeconds(t *testing.T) {
	start := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	input := validTestInput(start)
	input.SpeedMPS = floatPointer(4)
	input.SpeedAccuracyMPS = floatPointer(0.2)

	first := DeriveMotion(input, nil, 0)
	if first.State != MotionUnknown || first.MovingSampleCount != 1 {
		t.Fatalf("first moving sample = %+v", first)
	}
	secondInput := input
	secondInput.RecordedAt = start.Add(7 * time.Second)
	second := DeriveMotion(secondInput, &PreviousMotion{
		RecordedAt: start, AccuracyM: input.AccuracyM,
		MovingSampleCount: first.MovingSampleCount, MovingWindowStartedAt: first.MovingWindowStartedAt,
	}, 20)
	if second.State != MotionUnknown || second.MovingSampleCount != 2 {
		t.Fatalf("second moving sample = %+v", second)
	}
	thirdInput := input
	thirdInput.RecordedAt = start.Add(MinMovingWindow)
	third := DeriveMotion(thirdInput, &PreviousMotion{
		RecordedAt: secondInput.RecordedAt, AccuracyM: input.AccuracyM,
		MovingSampleCount: second.MovingSampleCount, MovingWindowStartedAt: second.MovingWindowStartedAt,
	}, 25)
	if third.State != MotionMoving || third.MovingSampleCount != 3 {
		t.Fatalf("third qualified moving sample = %+v", third)
	}

	gapInput := input
	gapInput.RecordedAt = start.Add(3 * time.Minute)
	gap := DeriveMotion(gapInput, &PreviousMotion{
		RecordedAt: start, AccuracyM: input.AccuracyM,
		MovingSampleCount: 2, MovingWindowStartedAt: timePointer(start.Add(-time.Minute)),
	}, 20)
	if gap.State != MotionUnknown || gap.MovingSampleCount != 1 {
		t.Fatalf("large gap did not reset moving window: %+v", gap)
	}
}

func TestMotionStationaryNeedsDurationAndGPSDriftDoesNotInventMotion(t *testing.T) {
	start := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	input := validTestInput(start)
	input.SpeedMPS, input.SpeedAccuracyMPS = floatPointer(0.2), floatPointer(0.1)
	first := DeriveMotion(input, nil, 0)
	if first.State != MotionUnknown || first.StationarySampleCount != 1 {
		t.Fatalf("first stationary sample = %+v", first)
	}
	secondInput := input
	secondInput.RecordedAt = start.Add(MinStationaryWindow)
	second := DeriveMotion(secondInput, &PreviousMotion{
		RecordedAt: start, AccuracyM: input.AccuracyM,
		StationarySampleCount: first.StationarySampleCount, StationaryWindowStartedAt: first.StationaryWindowStartedAt,
	}, 5)
	if second.State != MotionStationary {
		t.Fatalf("qualified stationary samples = %+v", second)
	}

	noSpeed := validTestInput(start.Add(MinStationaryWindow))
	positionOnly := DeriveMotion(noSpeed, &PreviousMotion{RecordedAt: start, AccuracyM: 5}, 8)
	if positionOnly.State != MotionStationary {
		t.Fatalf("low displacement inside accuracy bounds should be stationary: %+v", positionOnly)
	}
	drift := DeriveMotion(noSpeed, &PreviousMotion{RecordedAt: start, AccuracyM: 5}, 20)
	if drift.State != MotionUnknown {
		t.Fatalf("GPS drift outside accuracy bounds invented motion state: %+v", drift)
	}
	coarse := noSpeed
	coarse.AccuracyM = MaxMotionAccuracyMeters + 1
	if got := DeriveMotion(coarse, &PreviousMotion{RecordedAt: start, AccuracyM: 5}, 0); got.State != MotionUnknown {
		t.Fatalf("coarse GPS sample inferred stationary state: %+v", got)
	}
}

func TestUntrustedSpeedDoesNotProduceMovingState(t *testing.T) {
	input := validTestInput(time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC))
	input.SpeedMPS = floatPointer(20)
	input.SpeedAccuracyMPS = floatPointer(TrustedSpeedAccuracyMPS + 1)
	state := DeriveMotion(input, &PreviousMotion{
		RecordedAt: input.RecordedAt.Add(-time.Minute), AccuracyM: input.AccuracyM,
		MovingSampleCount: 3, MovingWindowStartedAt: timePointer(input.RecordedAt.Add(-time.Minute)),
	}, 500)
	if state.State != MotionUnknown || state.MovingSampleCount != 0 {
		t.Fatalf("untrusted speed preserved moving state: %+v", state)
	}
}

func validTestInput(recordedAt time.Time) IngestInput {
	return IngestInput{
		ClientEventID: testEventID,
		DeviceID:      testDeviceID,
		RecordedAt:    recordedAt,
		Latitude:      25.0330,
		Longitude:     121.5654,
		AccuracyM:     8,
	}
}

func floatPointer(value float64) *float64 {
	return &value
}

func intPointer(value int) *int {
	return &value
}
