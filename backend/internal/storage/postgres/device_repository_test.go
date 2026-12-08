package postgres

import (
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/device"
	"example.com/orbit/backend/internal/location"
)

func TestDeviceRegistrationBindsSessionAndProtectsOwnershipIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	alice, alicePair := testAccount(t, authService, ctx, "device-alice")
	bob, bobPair := testAccount(t, authService, ctx, "device-bob")
	alicePrincipal, err := authService.Authenticate(ctx, alicePair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	bobPrincipal, err := authService.Authenticate(ctx, bobPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if alicePrincipal.UserID != alice.ID || bobPrincipal.UserID != bob.ID {
		t.Fatalf("authenticated principals mismatch synthetic accounts: alice=%+v bob=%+v", alicePrincipal, bobPrincipal)
	}

	now := time.Now().UTC()
	service := device.NewService(store, func() time.Time { return now })
	input := device.RegisterInput{
		ID:       "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		Name:     "Synthetic Android",
		Platform: "android",
	}
	registered, err := service.Register(ctx, alicePrincipal, input)
	if err != nil {
		t.Fatal(err)
	}
	if registered.ID != input.ID || registered.Status != "active" || !registered.IsPrimary {
		t.Fatalf("first registration = %+v", registered)
	}
	repeated, err := service.Register(ctx, alicePrincipal, input)
	if err != nil || repeated.ID != registered.ID {
		t.Fatalf("same-session registration = %+v, %v", repeated, err)
	}

	boundPrincipal, err := authService.Authenticate(ctx, alicePair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if boundPrincipal.DeviceID == nil || *boundPrincipal.DeviceID != input.ID {
		t.Fatalf("session device binding = %+v", boundPrincipal.DeviceID)
	}
	if _, err = service.Register(ctx, boundPrincipal, device.RegisterInput{
		ID:       "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		Name:     "Other install",
		Platform: "android",
	}); !errors.Is(err, device.ErrConflict) {
		t.Fatalf("bound session rebind error = %v, want conflict", err)
	}
	if _, err = service.Register(ctx, bobPrincipal, input); !errors.Is(err, device.ErrForbidden) {
		t.Fatalf("foreign account claiming device error = %v, want forbidden", err)
	}

	aliceDevices, err := service.List(ctx, boundPrincipal)
	if err != nil || len(aliceDevices) != 1 || aliceDevices[0].ID != input.ID {
		t.Fatalf("owner device list = %+v, %v", aliceDevices, err)
	}
	bobDevices, err := service.List(ctx, bobPrincipal)
	if err != nil || len(bobDevices) != 0 {
		t.Fatalf("other user device list leaked rows: %+v, %v", bobDevices, err)
	}
}

func TestDeviceRevocationInvalidatesSessionAndDeletesLatestLocationIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	email := "device-revoke"
	password := "synthetic device integration password"
	owner, err := authService.Register(ctx, email, password, "Synthetic Device Owner", "")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := authService.Login(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := authService.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	deviceService := device.NewService(store, func() time.Time { return now })
	const deviceID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	registered, err := deviceService.Register(ctx, principal, device.RegisterInput{
		ID:       deviceID,
		Name:     "Synthetic revocable device",
		Platform: "android",
	})
	if err != nil {
		t.Fatal(err)
	}
	share := true
	registered, err = deviceService.Update(ctx, principal, deviceID, device.UpdateInput{
		BatteryShared: &share,
	})
	if err != nil || !registered.BatteryShared {
		t.Fatalf("battery preference update = %+v, %v", registered, err)
	}
	var visibilityEvents int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM realtime_outbox
		WHERE owner_id=$1::uuid AND event_type='location.changed'`, owner.ID,
	).Scan(&visibilityEvents); err != nil {
		t.Fatal(err)
	}
	if visibilityEvents != 1 {
		t.Fatalf("battery visibility update outbox count = %d, want 1", visibilityEvents)
	}

	locationService := location.NewService(store, func() time.Time { return now })
	locationInput := location.IngestInput{
		ClientEventID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
		DeviceID:      deviceID,
		RecordedAt:    now,
		Latitude:      25.033,
		Longitude:     121.5654,
		AccuracyM:     8,
	}
	if _, err = locationService.Ingest(ctx, owner.ID, locationInput); err != nil {
		t.Fatal(err)
	}
	if err = deviceService.Revoke(ctx, principal, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err = authService.Authenticate(ctx, pair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked device session auth error = %v", err)
	}
	var latestCount, dedupCount int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM latest_locations WHERE device_id=$1::uuid`, deviceID).Scan(&latestCount); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM location_ingest_dedup WHERE device_id=$1::uuid`, deviceID).Scan(&dedupCount); err != nil {
		t.Fatal(err)
	}
	if latestCount != 0 || dedupCount != 0 {
		t.Fatalf("revocation retained location data: latest=%d dedup=%d", latestCount, dedupCount)
	}
	devices, err := deviceService.List(ctx, principal)
	if err != nil || len(devices) != 1 || devices[0].Status != "revoked" ||
		devices[0].BatteryPct != nil || devices[0].BatteryShared {
		t.Fatalf("revoked device response = %+v, %v", devices, err)
	}

	relogin, err := authService.Login(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}
	newPrincipal, err := authService.Authenticate(ctx, relogin.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = deviceService.Register(ctx, newPrincipal, device.RegisterInput{
		ID:       deviceID,
		Name:     "Synthetic revocable device",
		Platform: "android",
	}); !errors.Is(err, device.ErrConflict) {
		t.Fatalf("revoked device re-registration error = %v, want conflict", err)
	}
}
