package postgres

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/device"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/social"
	"github.com/jackc/pgx/v5"
)

func TestLocationIngestOwnershipDedupOrderingAndPostGISCoordinatesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-owner")
	other, _ := testAccount(t, authService, ctx, "location-other")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	now := time.Now().UTC().Truncate(time.Second)
	service := location.NewService(store, func() time.Time { return now })
	input := validLocationInput(now.Add(-time.Second), deviceID, "44444444-4444-4444-8444-444444444444")
	input.Latitude = 25.033
	input.Longitude = 121.5654
	if _, err := service.Ingest(ctx, other.ID, input); !errors.Is(err, location.ErrDeviceNotAvailable) {
		t.Fatalf("foreign owner upload error = %v, want device unavailable", err)
	}

	first, err := service.Ingest(ctx, owner.ID, input)
	if err != nil || first.Duplicate || first.Superseded {
		t.Fatalf("first ingest = %+v, %v", first, err)
	}
	var storedLon, storedLat float64
	if err = pool.QueryRow(ctx, `
		SELECT ST_X(location::geometry), ST_Y(location::geometry)
		FROM latest_locations WHERE device_id=$1::uuid`, deviceID,
	).Scan(&storedLon, &storedLat); err != nil {
		t.Fatal(err)
	}
	if math.Abs(storedLon-input.Longitude) > 0.000001 || math.Abs(storedLat-input.Latitude) > 0.000001 {
		t.Fatalf("PostGIS point has incorrect lon/lat order: lon=%f lat=%f", storedLon, storedLat)
	}

	now = now.Add(100 * time.Millisecond)
	replayedInput := input
	replayedInput.Latitude = -33.8688
	replayed, err := service.Ingest(ctx, owner.ID, replayedInput)
	if err != nil || !replayed.Duplicate || !replayed.ReceivedAt.Equal(first.ReceivedAt) {
		t.Fatalf("event replay = %+v, %v", replayed, err)
	}

	now = now.Add(time.Second)
	newerInput := input
	newerInput.ClientEventID = "55555555-5555-4555-8555-555555555555"
	newerInput.RecordedAt = input.RecordedAt.Add(2 * time.Second)
	newerInput.Latitude += 0.0001
	newer, err := service.Ingest(ctx, owner.ID, newerInput)
	if err != nil || newer.Duplicate || newer.Superseded {
		t.Fatalf("newer ingest = %+v, %v", newer, err)
	}

	now = now.Add(time.Second)
	oldInput := input
	oldInput.ClientEventID = "66666666-6666-4666-8666-666666666666"
	oldInput.RecordedAt = input.RecordedAt.Add(-time.Second)
	oldInput.Longitude = 0
	superseded, err := service.Ingest(ctx, owner.ID, oldInput)
	if err != nil || !superseded.Superseded {
		t.Fatalf("older event = %+v, %v", superseded, err)
	}
	var latestEventID string
	if err = pool.QueryRow(ctx, `
		SELECT client_event_id::text FROM latest_locations WHERE device_id=$1::uuid`,
		deviceID,
	).Scan(&latestEventID); err != nil {
		t.Fatal(err)
	}
	if latestEventID != newerInput.ClientEventID {
		t.Fatalf("old event overwrote latest: got %s, want %s", latestEventID, newerInput.ClientEventID)
	}
}

func TestLocationIngestRateLimitAndImpossibleJumpIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-rate")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	now := time.Now().UTC().Truncate(time.Second)
	service := location.NewService(store, func() time.Time { return now })
	firstInput := validLocationInput(now, deviceID, "77777777-7777-4777-8777-777777777777")
	if _, err := service.Ingest(ctx, owner.ID, firstInput); err != nil {
		t.Fatal(err)
	}
	now = now.Add(500 * time.Millisecond)
	tooSoon := validLocationInput(now, deviceID, "88888888-8888-4888-8888-888888888888")
	if _, err := service.Ingest(ctx, owner.ID, tooSoon); !errors.Is(err, location.ErrRateLimited) {
		t.Fatalf("sub-second upload error = %v, want rate limit", err)
	}

	now = now.Add(time.Second)
	jump := validLocationInput(now, deviceID, "99999999-9999-4999-8999-999999999999")
	jump.RecordedAt = firstInput.RecordedAt.Add(2 * time.Second)
	jump.Latitude = -33.8688
	jump.Longitude = 151.2093
	if _, err := service.Ingest(ctx, owner.ID, jump); !errors.Is(err, location.ErrUnreasonableJump) {
		t.Fatalf("impossible jump error = %v, want rejection", err)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM latest_locations WHERE device_id=$1::uuid`, deviceID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("impossible jump changed latest-location rows: %d", rows)
	}
}

func TestLocationIngestMotionStateRequiresTrustedWindowIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-motion")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	base := time.Now().UTC().Truncate(time.Second)
	now := base
	service := location.NewService(store, func() time.Time { return now })
	for index, offset := range []time.Duration{0, 8 * time.Second, 16 * time.Second} {
		now = base.Add(offset)
		input := validLocationInput(now, deviceID, []string{
			"aaaaaaaa-1111-4111-8111-111111111111",
			"bbbbbbbb-2222-4222-8222-222222222222",
			"cccccccc-3333-4333-8333-333333333333",
		}[index])
		speed, speedAccuracy := 4.0, 0.2
		input.SpeedMPS = &speed
		input.SpeedAccuracyMPS = &speedAccuracy
		if _, err := service.Ingest(ctx, owner.ID, input); err != nil {
			t.Fatalf("sample %d ingest: %v", index+1, err)
		}
	}
	var state string
	var sampleCount int16
	if err := pool.QueryRow(ctx, `
		SELECT motion_state, moving_sample_count
		FROM latest_locations WHERE device_id=$1::uuid`, deviceID,
	).Scan(&state, &sampleCount); err != nil {
		t.Fatal(err)
	}
	if state != string(location.MotionMoving) || sampleCount != 3 {
		t.Fatalf("motion state = %q samples=%d, want moving/3", state, sampleCount)
	}
}

func TestLatestLocationReadsRequireCurrentFriendGrantAndBatteryOptInsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-read-owner")
	viewer, _ := testAccount(t, authService, ctx, "location-read-viewer")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)
	if _, err := pool.Exec(ctx,
		`UPDATE devices SET battery_shared=true WHERE id=$1::uuid`, deviceID,
	); err != nil {
		t.Fatal(err)
	}

	base := time.Now().UTC().Truncate(time.Second)
	now := base
	locationService := location.NewService(store, func() time.Time { return now })
	var receipt location.IngestReceipt
	for index, offset := range []time.Duration{0, 8 * time.Second, 16 * time.Second} {
		now = base.Add(offset)
		input := validLocationInput(now, deviceID, []string{
			"11111111-aaaa-4111-8111-aaaaaaaaaaaa",
			"22222222-bbbb-4222-8222-bbbbbbbbbbbb",
			"33333333-cccc-4333-8333-cccccccccccc",
		}[index])
		speed, speedAccuracy := 4.04, 0.2
		battery := 64
		charging := true
		input.SpeedMPS = &speed
		input.SpeedAccuracyMPS = &speedAccuracy
		input.BatteryPct = &battery
		input.IsCharging = &charging
		var err error
		receipt, err = locationService.Ingest(ctx, owner.ID, input)
		if err != nil {
			t.Fatalf("location sample %d: %v", index+1, err)
		}
	}

	own, err := locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || own == nil {
		t.Fatalf("owner latest = %+v, %v", own, err)
	}
	if own.MotionState != location.MotionMoving || own.Freshness != location.Fresh ||
		own.SpeedKPH == nil || *own.SpeedKPH != 14.5 || own.BatteryPct == nil ||
		*own.BatteryPct != 64 || own.IsCharging == nil || !*own.IsCharging ||
		!own.LastReportedAt.Equal(receipt.ReceivedAt) || own.CurrentPlace != nil {
		t.Fatalf("owner view differs from latest derived state: %+v", own)
	}
	if rows, err := locationService.LatestForFriends(ctx, viewer.ID); err != nil || len(rows) != 0 {
		t.Fatalf("unrelated viewer saw location before friendship/grant: %+v, %v", rows, err)
	}

	socialService := social.NewService(store, nil)
	invitation, err := socialService.Invite(ctx, viewer.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, owner.ID, invitation.ID); err != nil {
		t.Fatal(err)
	}
	authorized, err := locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(authorized) != 0 {
		t.Fatalf("accepted friendship implicitly exposed location: %+v, %v", authorized, err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	authorized, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(authorized) != 1 {
		t.Fatalf("explicit latest grant was not visible: %+v, %v", authorized, err)
	}
	if authorized[0].BatteryPct != nil || authorized[0].IsCharging != nil ||
		authorized[0].MotionState != location.MotionMoving || authorized[0].SpeedKPH == nil {
		t.Fatalf("latest view exposed ungranted battery or lost motion: %+v", authorized[0])
	}
	if _, err = pool.Exec(ctx, `UPDATE devices SET battery_shared=true WHERE id=$1::uuid`, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID,
		social.GrantInput{CanViewLatest: true, CanViewBattery: true}); err != nil {
		t.Fatal(err)
	}
	authorized, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(authorized) != 1 || authorized[0].BatteryPct == nil ||
		*authorized[0].BatteryPct != 64 || authorized[0].IsCharging == nil || !*authorized[0].IsCharging {
		t.Fatalf("battery was not visible after both opt-ins: %+v, %v", authorized, err)
	}

	if err = socialService.RevokeGrant(ctx, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	authorized, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(authorized) != 0 {
		t.Fatalf("revoked grant still returned coordinates: %+v, %v", authorized, err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.BlockFriend(ctx, viewer.ID, invitation.ID); err != nil {
		t.Fatal(err)
	}
	authorized, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(authorized) != 0 {
		t.Fatalf("blocked friendship still returned coordinates: %+v, %v", authorized, err)
	}
}

func TestCleanupExpiredLocationsRemovesPreciseRowsAndDedupMetadataIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-retention")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	base := time.Now().UTC().Truncate(time.Second)
	now := base
	service := location.NewService(store, func() time.Time { return now })
	input := validLocationInput(base, deviceID, "dddddddd-dddd-4ddd-8ddd-dddddddddddd")
	if _, err := service.Ingest(ctx, owner.ID, input); err != nil {
		t.Fatal(err)
	}
	now = base.Add(25 * time.Hour)
	if err := service.CleanupExpired(ctx); err != nil {
		t.Fatal(err)
	}
	var latestCount, dedupCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM latest_locations WHERE device_id=$1::uuid`, deviceID).Scan(&latestCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM location_ingest_dedup WHERE device_id=$1::uuid`, deviceID).Scan(&dedupCount); err != nil {
		t.Fatal(err)
	}
	if latestCount != 0 || dedupCount != 0 {
		t.Fatalf("expired data survived cleanup: latest=%d dedup=%d", latestCount, dedupCount)
	}
}

func TestLocationIngestRejectsRevokedDeviceIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-revoked")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)
	if _, err := pool.Exec(ctx, `UPDATE devices SET status='revoked' WHERE id=$1::uuid`, deviceID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service := location.NewService(store, func() time.Time { return now })
	input := validLocationInput(now, deviceID, "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee")
	if _, err := service.Ingest(ctx, owner.ID, input); !errors.Is(err, location.ErrDeviceNotAvailable) {
		t.Fatalf("revoked device upload error = %v, want device unavailable", err)
	}
}

func TestLocationIngestRejectsNonPrimaryDeviceIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-non-primary")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)
	if _, err := pool.Exec(ctx, `UPDATE devices SET is_primary=false WHERE id=$1::uuid`, deviceID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service := location.NewService(store, func() time.Time { return now })
	input := validLocationInput(now, deviceID, "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeef")
	if _, err := service.Ingest(ctx, owner.ID, input); !errors.Is(err, location.ErrDeviceNotAvailable) {
		t.Fatalf("non-primary device upload error = %v, want device unavailable", err)
	}
	var latestCount, dedupCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM latest_locations WHERE device_id=$1::uuid`, deviceID,
	).Scan(&latestCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM location_ingest_dedup WHERE device_id=$1::uuid`, deviceID,
	).Scan(&dedupCount); err != nil {
		t.Fatal(err)
	}
	if latestCount != 0 || dedupCount != 0 {
		t.Fatalf("non-primary device location data persisted: latest=%d dedup=%d", latestCount, dedupCount)
	}
}

func TestBatteryOptOutClearsAndRejectsStoredBatteryValuesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	owner, _ := testAccount(t, authService, ctx, "location-battery-optout")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)
	if _, err := pool.Exec(ctx,
		`UPDATE devices SET battery_shared=true WHERE id=$1::uuid`, deviceID,
	); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	service := location.NewService(store, func() time.Time { return now })
	input := validLocationInput(now, deviceID, "abababab-abab-4aba-8aba-abababababab")
	batteryPct, isCharging := 73, true
	input.BatteryPct = &batteryPct
	input.IsCharging = &isCharging
	if _, err := service.Ingest(ctx, owner.ID, input); err != nil {
		t.Fatal(err)
	}

	deviceService := device.NewService(store, func() time.Time { return now.Add(time.Second) })
	batteryShared := false
	if _, err := deviceService.Update(ctx, auth.Principal{
		SessionID: "11111111-1111-4111-8111-111111111111",
		UserID:    owner.ID,
	}, deviceID, device.UpdateInput{BatteryShared: &batteryShared}); err != nil {
		t.Fatal(err)
	}
	assertBatteryFieldsCleared := func() {
		t.Helper()
		var latestCleared, deviceCleared bool
		if err := pool.QueryRow(ctx, `
			SELECT battery_pct IS NULL AND is_charging IS NULL
			FROM latest_locations WHERE device_id=$1::uuid`, deviceID,
		).Scan(&latestCleared); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `
			SELECT battery_pct IS NULL FROM devices WHERE id=$1::uuid`, deviceID,
		).Scan(&deviceCleared); err != nil {
			t.Fatal(err)
		}
		if !latestCleared || !deviceCleared {
			t.Fatalf("battery data survived opt-out: latestCleared=%t deviceCleared=%t",
				latestCleared, deviceCleared)
		}
	}
	assertBatteryFieldsCleared()

	now = now.Add(2 * time.Second)
	input.ClientEventID = "acacacac-acac-4aca-8aca-acacacacacac"
	input.RecordedAt = now
	if _, err := service.Ingest(ctx, owner.ID, input); err != nil {
		t.Fatal(err)
	}
	assertBatteryFieldsCleared()
}

func createTestLocationDevice(t *testing.T, pool interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, ctx context.Context, ownerID string) string {
	t.Helper()
	var deviceID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO devices (user_id, name, platform, app_version, is_primary)
		VALUES ($1::uuid, 'Synthetic location device', 'android', 'test', true)
		RETURNING id::text`, ownerID,
	).Scan(&deviceID); err != nil {
		t.Fatal(err)
	}
	return deviceID
}

func validLocationInput(recordedAt time.Time, deviceID, eventID string) location.IngestInput {
	return location.IngestInput{
		ClientEventID: eventID,
		DeviceID:      deviceID,
		RecordedAt:    recordedAt,
		Latitude:      25.033,
		Longitude:     121.5654,
		AccuracyM:     8,
	}
}
