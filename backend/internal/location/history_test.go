package location

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type historyTestRepository struct {
	preferences HistoryPreferences
	setInput    HistoryPreferenceUpdate
	setCap      int
	listPage    HistoryTripPage
	routePage   HistoryRoutePage
	listCursor  *HistoryTripCursor
	routeCursor *HistoryPointCursor
	err         error
}

func (*historyTestRepository) IngestLocation(context.Context, string, IngestInput, time.Time, int, int) (IngestReceipt, error) {
	return IngestReceipt{}, nil
}

func (*historyTestRepository) CleanupExpiredLocations(context.Context, time.Time) error {
	return nil
}

func (r *historyTestRepository) HistoryPreferences(context.Context, string, int) (HistoryPreferences, error) {
	return r.preferences, r.err
}

func (r *historyTestRepository) SetHistoryPreferences(_ context.Context, _ string, input HistoryPreferenceUpdate, cap int, _ time.Time) (HistoryPreferences, error) {
	r.setInput, r.setCap = input, cap
	return HistoryPreferences{Enabled: input.Enabled, RetentionDays: input.RetentionDays, MaxRetentionDays: cap}, r.err
}

func (r *historyTestRepository) ClearHistory(context.Context, string) error {
	return r.err
}

func (r *historyTestRepository) ListHistoryTrips(_ context.Context, _, _ string, _ HistoryTripQuery, cursor *HistoryTripCursor, _ time.Time, _ int) (HistoryTripPage, error) {
	r.listCursor = cursor
	return r.listPage, r.err
}

func (r *historyTestRepository) ListHistoryRoute(_ context.Context, _, _ string, _ HistoryRouteQuery, cursor *HistoryPointCursor, _ time.Time, _ int) (HistoryRoutePage, error) {
	r.routeCursor = cursor
	return r.routePage, r.err
}

func (*historyTestRepository) CleanupExpiredHistory(context.Context, time.Time, int) error {
	return nil
}

func TestHistoryPreferencesRespectServerRetentionCap(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	repository := &historyTestRepository{}
	service := NewServiceWithHistoryRetention(repository, func() time.Time { return now }, 14)

	if _, err := service.SetHistoryPreferences(context.Background(), testOwnerID, HistoryPreferenceUpdate{
		Enabled: true, RetentionDays: 15,
	}); !errors.Is(err, ErrHistoryInvalidInput) {
		t.Fatalf("retention above server cap error = %v", err)
	}
	if repository.setInput.RetentionDays != 0 {
		t.Fatal("invalid retention setting reached repository")
	}
	result, err := service.SetHistoryPreferences(context.Background(), testOwnerID, HistoryPreferenceUpdate{
		Enabled: true, RetentionDays: 14,
	})
	if err != nil || !result.Enabled || result.RetentionDays != 14 || repository.setCap != 14 {
		t.Fatalf("valid capped setting = %+v, repo=%+v, err=%v", result, repository, err)
	}
}

func TestHistoryQueriesBoundRangeAndPageSizes(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	repository := &historyTestRepository{}
	service := NewService(repository, func() time.Time { return now })
	query := HistoryTripQuery{From: now.Add(-8 * 24 * time.Hour), To: now}
	if _, err := service.ListHistoryTrips(context.Background(), testOwnerID, testOwnerID, query); !errors.Is(err, ErrHistoryInvalidInput) {
		t.Fatalf("oversized history range error = %v", err)
	}
	query = HistoryTripQuery{From: now.Add(-time.Hour), To: now, Limit: MaxHistoryTripPageSize + 1}
	if _, err := service.ListHistoryTrips(context.Background(), testOwnerID, testOwnerID, query); !errors.Is(err, ErrHistoryInvalidInput) {
		t.Fatalf("oversized trip page error = %v", err)
	}
	if _, err := service.ListHistoryTrips(context.Background(), testOwnerID, testOwnerID, HistoryTripQuery{
		From: now.Add(-time.Hour), To: now, Cursor: "not-base64",
	}); !errors.Is(err, ErrHistoryInvalidInput) {
		t.Fatalf("malformed cursor error = %v", err)
	}
}

func TestHistoryTripAndRoutePaginationKeepsSampleIDsOutOfJSON(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	tripID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	sampleID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	startAt := now.Add(-30 * time.Minute)
	repository := &historyTestRepository{
		listPage: HistoryTripPage{
			Items: []HistoryTrip{
				{ID: tripID, StartAt: startAt, EndAt: startAt.Add(time.Minute)},
				{ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", StartAt: startAt.Add(-time.Hour)},
			},
			HasMore: true,
		},
		routePage: HistoryRoutePage{
			TripID: tripID,
			Points: []HistoryPoint{
				{RecordedAt: startAt, Latitude: 25.0, Longitude: 121.0, CursorID: sampleID},
				{RecordedAt: startAt.Add(time.Minute), Latitude: 25.001, Longitude: 121.001},
			},
			HasMore: true,
		},
	}
	service := NewService(repository, func() time.Time { return now })
	query := HistoryTripQuery{From: now.Add(-time.Hour), To: now, Limit: 1}
	tripPage, err := service.ListHistoryTrips(context.Background(), testOwnerID, testOwnerID, query)
	if err != nil || len(tripPage.Items) != 1 || tripPage.NextCursor == "" {
		t.Fatalf("trip page = %+v, %v", tripPage, err)
	}
	tripCursor, err := parseHistoryTripCursor(tripPage.NextCursor)
	if err != nil || tripCursor.ID != tripID || !tripCursor.StartAt.Equal(startAt) {
		t.Fatalf("next trip cursor = %+v, %v", tripCursor, err)
	}

	routePage, err := service.ListHistoryRoute(context.Background(), testOwnerID, testOwnerID, HistoryRouteQuery{
		TripID: tripID, Limit: 1,
	})
	if err != nil || len(routePage.Points) != 1 || routePage.NextCursor == "" {
		t.Fatalf("route page = %+v, %v", routePage, err)
	}
	pointCursor, err := parseHistoryPointCursor(routePage.NextCursor)
	if err != nil || pointCursor.ID != sampleID || !pointCursor.RecordedAt.Equal(startAt) {
		t.Fatalf("next point cursor = %+v, %v", pointCursor, err)
	}
	encoded, err := json.Marshal(routePage)
	if err != nil || strings.Contains(string(encoded), sampleID) || strings.Contains(strings.ToLower(string(encoded)), "place") {
		t.Fatalf("serialized route leaked an internal ID or Place: %s, %v", encoded, err)
	}
}
