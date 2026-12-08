package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/social"
)

func TestLocationHistoryRequiresOptInAndRechecksSharingForTripsAndRoutesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "history-owner")
	viewer, _ := testAccount(t, authService, ctx, "history-viewer")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	base := time.Now().UTC().Truncate(time.Second)
	now := base
	service := location.NewServiceWithHistoryRetention(store, func() time.Time { return now }, 30)
	defaults, err := service.HistoryPreferences(ctx, owner.ID)
	if err != nil || defaults.Enabled || defaults.RetentionDays != 30 {
		t.Fatalf("history default = %+v, %v; want disabled/30 days", defaults, err)
	}
	first := validLocationInput(base, deviceID, "01010101-0101-4101-8101-010101010101")
	if _, err = service.Ingest(ctx, owner.ID, first); err != nil {
		t.Fatal(err)
	}
	var sampleCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM location_samples WHERE owner_id=$1::uuid`, owner.ID).Scan(&sampleCount); err != nil {
		t.Fatal(err)
	}
	if sampleCount != 0 {
		t.Fatalf("default-off ingest stored %d history samples", sampleCount)
	}

	preferences, err := service.SetHistoryPreferences(ctx, owner.ID, location.HistoryPreferenceUpdate{
		Enabled: true, RetentionDays: 1,
	})
	if err != nil || !preferences.Enabled || preferences.RetentionDays != 1 || preferences.MaxRetentionDays != 30 {
		t.Fatalf("opt-in settings = %+v, %v", preferences, err)
	}
	for index, offset := range []time.Duration{8 * time.Second, 16 * time.Second, 24 * time.Second, 32 * time.Second} {
		now = base.Add(offset)
		input := validLocationInput(now, deviceID, []string{
			"02020202-0202-4202-8202-020202020202",
			"03030303-0303-4303-8303-030303030303",
			"04040404-0404-4404-8404-040404040404",
			"06060606-0606-4606-8606-060606060606",
		}[index])
		speed, accuracy := 4.0, 0.2
		input.SpeedMPS, input.SpeedAccuracyMPS = &speed, &accuracy
		input.Latitude = 25.033 + float64(index+1)*0.0001
		if index == 2 {
			input.Latitude = 25.0342
		}
		if index == 3 {
			input.Latitude = 25.0352
		}
		if _, err = service.Ingest(ctx, owner.ID, input); err != nil {
			t.Fatalf("opted-in sample %d: %v", index+1, err)
		}
	}

	query := location.HistoryTripQuery{From: base.Add(-time.Second), To: now.Add(time.Second)}
	ownTrips, err := service.ListHistoryTrips(ctx, owner.ID, owner.ID, query)
	if err != nil || !ownTrips.HistoryEnabled || len(ownTrips.Items) != 1 {
		t.Fatalf("owner trip page = %+v, %v", ownTrips, err)
	}
	trip := ownTrips.Items[0]
	if trip.SampleCount < 2 || trip.DistanceM < location.HistoryMinTripDistanceMeters {
		t.Fatalf("trip aggregation failed to apply sample/distance thresholds: %+v", trip)
	}
	routeQuery := location.HistoryRouteQuery{TripID: trip.ID}
	deniedPage, err := service.ListHistoryRoute(ctx, viewer.ID, owner.ID, routeQuery)
	if !errors.Is(err, location.ErrHistoryForbidden) || len(deniedPage.Points) != 0 {
		t.Fatalf("unshared route read = %+v, %v; want denial with no points", deniedPage, err)
	}

	socialService := social.NewService(store, nil)
	invitation, err := socialService.Invite(ctx, viewer.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, owner.ID, invitation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	deniedPage, err = service.ListHistoryRoute(ctx, viewer.ID, owner.ID, routeQuery)
	if !errors.Is(err, location.ErrHistoryForbidden) || len(deniedPage.Points) != 0 {
		t.Fatalf("latest-only grant exposed history route: %+v, %v", deniedPage, err)
	}
	if _, err = service.ListHistoryTrips(ctx, viewer.ID, owner.ID, query); !errors.Is(err, location.ErrHistoryForbidden) {
		t.Fatalf("latest-only grant exposed trip summaries: %v", err)
	}

	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanViewHistory: true,
	}); err != nil {
		t.Fatal(err)
	}
	sharedTrips, err := service.ListHistoryTrips(ctx, viewer.ID, owner.ID, query)
	if err != nil || len(sharedTrips.Items) != 1 {
		t.Fatalf("explicit history grant did not expose authorized trip: %+v, %v", sharedTrips, err)
	}
	sharedRoute, err := service.ListHistoryRoute(ctx, viewer.ID, owner.ID, routeQuery)
	if err != nil || len(sharedRoute.Points) < 2 {
		t.Fatalf("explicit history grant did not expose authorized route: %+v, %v", sharedRoute, err)
	}
	encoded, err := json.Marshal(sharedRoute)
	if err != nil || strings.Contains(strings.ToLower(string(encoded)), "place") {
		t.Fatalf("history response included place data: %s, %v", encoded, err)
	}

	if err = socialService.RevokeGrant(ctx, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	deniedPage, err = service.ListHistoryRoute(ctx, viewer.ID, owner.ID, routeQuery)
	if !errors.Is(err, location.ErrHistoryForbidden) || len(deniedPage.Points) != 0 {
		t.Fatalf("revoked grant still exposed route: %+v, %v", deniedPage, err)
	}
	if _, err = service.ListHistoryTrips(ctx, viewer.ID, owner.ID, query); !errors.Is(err, location.ErrHistoryForbidden) {
		t.Fatalf("revoked grant still exposed trip summaries: %v", err)
	}

	if err = service.ClearHistory(ctx, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM location_samples WHERE owner_id=$1::uuid)
		     + (SELECT count(*) FROM trips WHERE owner_id=$1::uuid)`, owner.ID,
	).Scan(&sampleCount); err != nil {
		t.Fatal(err)
	}
	if sampleCount != 0 {
		t.Fatalf("clear left history rows behind: %d", sampleCount)
	}
}

func TestLocationHistoryRetentionCleanupUsesServerCapIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "history-expiry")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	base := time.Now().UTC().Truncate(time.Second)
	now := base
	service := location.NewServiceWithHistoryRetention(store, func() time.Time { return now }, 1)
	if _, err := service.SetHistoryPreferences(ctx, owner.ID, location.HistoryPreferenceUpdate{
		Enabled: true, RetentionDays: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Ingest(ctx, owner.ID, validLocationInput(base, deviceID, "05050505-0505-4505-8505-050505050505")); err != nil {
		t.Fatal(err)
	}
	now = base.Add(48 * time.Hour)
	if err := service.CleanupExpiredHistory(ctx); err != nil {
		t.Fatal(err)
	}
	var samples, trips int
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM location_samples WHERE owner_id=$1::uuid),
		       (SELECT count(*) FROM trips WHERE owner_id=$1::uuid)`, owner.ID,
	).Scan(&samples, &trips); err != nil {
		t.Fatal(err)
	}
	if samples != 0 || trips != 0 {
		t.Fatalf("retention cleanup left history rows: samples=%d trips=%d", samples, trips)
	}
}

func TestLocationHistoryReadsApplyCurrentPerUserRetentionBeforeCleanupIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "history-retention-read")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	base := time.Now().UTC().Truncate(time.Second)
	service := location.NewServiceWithHistoryRetention(store, func() time.Time { return base }, 30)
	if _, err := service.SetHistoryPreferences(ctx, owner.ID, location.HistoryPreferenceUpdate{
		Enabled: true, RetentionDays: 1,
	}); err != nil {
		t.Fatal(err)
	}

	recordedAt := base.Add(-48 * time.Hour)
	expiresAt := base.Add(10 * 24 * time.Hour)
	var tripID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO trips (owner_id, created_at)
		VALUES ($1::uuid, $2::timestamptz)
		RETURNING id::text`, owner.ID, recordedAt,
	).Scan(&tripID); err != nil {
		t.Fatal(err)
	}
	for index, longitude := range []float64{121.5654, 121.5665} {
		eventID := []string{
			"07070707-0707-4707-8707-070707070707",
			"08080808-0808-4808-8808-080808080808",
		}[index]
		if _, err := pool.Exec(ctx, `
			INSERT INTO location_samples (
				owner_id, device_id, trip_id, location, accuracy_m,
				recorded_at, received_at, expires_at, motion_state, client_event_id
			) VALUES (
				$1::uuid, $2::uuid, $3::uuid,
				ST_SetSRID(ST_MakePoint($4::double precision, 25.033), 4326)::geography,
				5, $5::timestamptz, $5::timestamptz, $6::timestamptz, 'moving', $7::uuid
			)`,
			owner.ID, deviceID, tripID, longitude, recordedAt, expiresAt, eventID,
		); err != nil {
			t.Fatal(err)
		}
	}

	query := location.HistoryTripQuery{
		From: base.Add(-72 * time.Hour),
		To:   base,
	}
	trips, err := service.ListHistoryTrips(ctx, owner.ID, owner.ID, query)
	if err != nil || !trips.HistoryEnabled || len(trips.Items) != 0 {
		t.Fatalf("trip read exceeded current one-day retention before cleanup: %+v, %v", trips, err)
	}
	route, err := service.ListHistoryRoute(ctx, owner.ID, owner.ID, location.HistoryRouteQuery{
		TripID: tripID,
	})
	if !errors.Is(err, location.ErrHistoryNotFound) || len(route.Points) != 0 {
		t.Fatalf("route read exceeded current one-day retention before cleanup: %+v, %v", route, err)
	}

	if err = service.CleanupExpiredHistory(ctx); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM location_samples WHERE owner_id=$1::uuid)
		     + (SELECT count(*) FROM trips WHERE owner_id=$1::uuid)`, owner.ID,
	).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("retention cleanup left rows beyond current per-user retention: %d", remaining)
	}
}
