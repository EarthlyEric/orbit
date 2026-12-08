package postgres

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/notification"
	"example.com/orbit/backend/internal/place"
	"example.com/orbit/backend/internal/social"
)

const (
	m5PlaceA = "55555555-5555-4555-8555-555555555555"
	m5PlaceB = "66666666-6666-4666-8666-666666666666"
	m5PlaceC = "77777777-7777-4777-8777-777777777777"
	m5PlaceD = "88888888-8888-4888-8888-888888888888"
	m5PlaceE = "99999999-9999-4999-8999-999999999999"
	m5PlaceF = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func TestPlacePrivacyGeofenceHysteresisAndRecipientNotificationsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "place-owner")
	viewer, _ := testAccount(t, authService, ctx, "place-viewer")
	stranger, _ := testAccount(t, authService, ctx, "place-stranger")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)

	socialService := social.NewService(store, nil)
	friendship, err := socialService.Invite(ctx, owner.ID, viewer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, viewer.ID, friendship.ID); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	locationService := location.NewServiceWithPolicy(store, func() time.Time { return now }, 30, 300)
	placeService := place.NewService(store, func() time.Time { return now })
	notificationService := notification.NewService(store, func() time.Time { return now }, nil)
	enabled := true
	created, err := placeService.Create(ctx, owner.ID, place.CreateInput{
		Name: "Synthetic home", IconKey: place.IconHome,
		Latitude: 25.033, Longitude: 121.5654, RadiusM: 100, Enabled: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.IconKey != place.IconHome || created.RadiusM != 100 {
		t.Fatalf("created Place = %+v", created)
	}
	if own, err := placeService.ListOwned(ctx, viewer.ID); err != nil || len(own) != 0 {
		t.Fatalf("viewer listed owner Places: %+v, %v", own, err)
	}
	foreignName := "not mine"
	if _, err := placeService.Update(ctx, viewer.ID, created.ID, place.UpdateInput{Name: &foreignName}); !errors.Is(err, place.ErrNotFound) {
		t.Fatalf("foreign Place update error=%v, want not found", err)
	}
	if options, err := placeService.GeofenceOptions(ctx, viewer.ID, owner.ID); !errors.Is(err, place.ErrNotFound) || len(options) != 0 {
		t.Fatalf("friendship alone exposed geofence options: %+v, %v; want no options and not found", options, err)
	}

	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	if options, err := placeService.GeofenceOptions(ctx, viewer.ID, owner.ID); !errors.Is(err, place.ErrNotFound) || len(options) != 0 {
		t.Fatalf("latest permission alone exposed geofence options: %+v, %v; want no options and not found", options, err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanReceiveGeofence: true,
	}); err != nil {
		t.Fatal(err)
	}
	options, err := placeService.GeofenceOptions(ctx, viewer.ID, owner.ID)
	if err != nil || len(options) != 1 || options[0].PlaceID != created.ID {
		t.Fatalf("geofence permission did not expose only Place ID: %+v, %v", options, err)
	}
	subscription, err := placeService.SubscribeGeofence(ctx, viewer.ID, owner.ID, created.ID,
		place.SubscriptionInput{Alias: "Home", Enabled: true})
	if err != nil || !subscription.Enabled {
		t.Fatalf("subscribe = %+v, %v", subscription, err)
	}

	// Subscription creation starts the cooldown clock. Advance past it before
	// the synthetic baseline so the later confirmed exit can notify.
	now = now.Add(301 * time.Second)
	ingest := func(eventID string, seconds int, distanceMeters float64) location.IngestReceipt {
		t.Helper()
		now = now.Add(time.Duration(seconds) * time.Second)
		input := validLocationInput(now, deviceID, eventID)
		input.Latitude = 25.033 + distanceMeters/111_000
		input.AccuracyM = 5
		receipt, ingestErr := locationService.Ingest(ctx, owner.ID, input)
		if ingestErr != nil {
			t.Fatalf("ingest at %.1fm: %v", distanceMeters, ingestErr)
		}
		if receipt.Duplicate || receipt.Superseded {
			t.Fatalf("accepted sample at %.1fm was not current: %+v", distanceMeters, receipt)
		}
		return receipt
	}
	ingest(m5PlaceA, 0, 0)
	ingest(m5PlaceB, 8, 0)

	var storedSamples int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM location_samples WHERE owner_id=$1::uuid`, owner.ID).Scan(&storedSamples); err != nil {
		t.Fatal(err)
	}
	if storedSamples != 0 {
		t.Fatalf("current Place processing bypassed history opt-in: samples=%d", storedSamples)
	}
	current, err := locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || current == nil || current.CurrentPlace == nil ||
		current.CurrentPlace.Name != "Synthetic home" || current.CurrentPlace.IconKey != "home" {
		t.Fatalf("owner did not receive confirmed current Place: %+v, %v", current, err)
	}
	friendRows, err := locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(friendRows) != 1 || friendRows[0].CurrentPlace != nil {
		t.Fatalf("can_view_latest leaked Place without can_view_place: %+v, %v", friendRows, err)
	}

	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanViewPlace: true, CanReceiveGeofence: true,
	}); err != nil {
		t.Fatal(err)
	}
	friendRows, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(friendRows) != 1 || friendRows[0].CurrentPlace == nil ||
		friendRows[0].CurrentPlace.Name != "Synthetic home" {
		t.Fatalf("explicit Place permission did not expose current summary: %+v, %v", friendRows, err)
	}
	serialized, err := json.Marshal(friendRows[0])
	if err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err = json.Unmarshal(serialized, &response); err != nil {
		t.Fatal(err)
	}
	placeSummary := response["current_place"].(map[string]any)
	if len(placeSummary) != 3 || placeSummary["id"] != created.ID ||
		placeSummary["name"] != "Synthetic home" || placeSummary["icon_key"] != "home" {
		t.Fatalf("Place summary returned extra precision: %#v", response["current_place"])
	}

	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanReceiveGeofence: true,
	}); err != nil {
		t.Fatal(err)
	}
	friendRows, err = locationService.LatestForFriends(ctx, viewer.ID)
	if err != nil || len(friendRows) != 1 || friendRows[0].CurrentPlace != nil {
		t.Fatalf("revoking only can_view_place did not hide Place: %+v, %v", friendRows, err)
	}

	// A 109m GPS drift is inside the 10m hysteresis band, so stable inside remains.
	ingest(m5PlaceC, 8, 109)
	current, err = locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || current == nil || current.CurrentPlace == nil {
		t.Fatalf("109m drift caused premature Place exit: %+v, %v", current, err)
	}
	// One sample beyond the exit boundary is only a candidate; the second confirms exit.
	ingest(m5PlaceD, 8, 112)
	current, err = locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || current == nil || current.CurrentPlace == nil {
		t.Fatalf("single boundary sample prematurely exited Place: %+v, %v", current, err)
	}
	ingest(m5PlaceE, 8, 114)
	current, err = locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || current == nil || current.CurrentPlace != nil {
		t.Fatalf("confirmed exit still exposed current Place: %+v, %v", current, err)
	}
	items, err := notificationService.List(ctx, viewer.ID, 20)
	if err != nil || len(items.Items) != 1 ||
		items.Items[0].Kind != "geofence_exited" || items.Items[0].PlaceAlias != "Home" {
		t.Fatalf("initial baseline/drift or exit notifications incorrect: %+v, %v", items, err)
	}
	if items.Items[0].MessageKey != "" {
		t.Fatalf("geofence inbox contained unexpected message content: %+v", items.Items[0])
	}

	// Revoking geofence consent disables the subscription and hides its state.
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanViewPlace: true,
	}); err != nil {
		t.Fatal(err)
	}
	subscriptions, err := placeService.GeofenceSubscriptions(ctx, viewer.ID, owner.ID)
	if !errors.Is(err, place.ErrNotFound) || len(subscriptions) != 0 {
		t.Fatalf("revoked geofence consent exposed subscriptions: %+v, %v", subscriptions, err)
	}
	// Regranting consent allows reads but must not silently re-enable the old subscription.
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{
		CanViewLatest: true, CanViewPlace: true, CanReceiveGeofence: true,
	}); err != nil {
		t.Fatal(err)
	}
	subscriptions, err = placeService.GeofenceSubscriptions(ctx, viewer.ID, owner.ID)
	if err != nil || len(subscriptions) != 1 || subscriptions[0].Enabled {
		t.Fatalf("revoked geofence consent was re-enabled by a new grant: %+v, %v", subscriptions, err)
	}

	sos, err := notificationService.SendSOS(ctx, owner.ID, notification.SOSInput{
		RecipientIDs: []string{viewer.ID}, MessageKey: notification.MessageNeedHelp, Confirmed: true,
	})
	if err != nil || sos.Status != "server_received" || len(sos.Recipients) != 1 {
		t.Fatalf("explicit SOS = %+v, %v", sos, err)
	}
	if _, err = notificationService.SOSStatus(ctx, stranger.ID, sos.ID); !errors.Is(err, notification.ErrNotFound) {
		t.Fatalf("non-owner read SOS status error=%v, want not found", err)
	}
	items, err = notificationService.List(ctx, viewer.ID, 20)
	if err != nil || len(items.Items) != 2 {
		t.Fatalf("recipient inbox = %+v, %v", items, err)
	}
	var sosNotificationID string
	for _, item := range items.Items {
		if item.Kind == "sos" {
			sosNotificationID = item.ID
		}
	}
	if sosNotificationID == "" {
		t.Fatalf("SOS notification missing from recipient inbox: %+v", items)
	}
	if _, err = notificationService.MarkRead(ctx, stranger.ID, sosNotificationID); !errors.Is(err, notification.ErrNotFound) {
		t.Fatalf("non-recipient marked notification read: %v", err)
	}
	if _, err = notificationService.MarkRead(ctx, viewer.ID, sosNotificationID); err != nil {
		t.Fatal(err)
	}
	sosStatus, err := notificationService.SOSStatus(ctx, owner.ID, sos.ID)
	if err != nil || sosStatus.Recipients[0].Status != "recipient_viewed" {
		t.Fatalf("SOS status did not record recipient view: %+v, %v", sosStatus, err)
	}
}

func TestPlaceFreshnessSuppressesCurrentPlaceAndDisabledPlaceResetsMembershipIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "place-freshness")
	deviceID := createTestLocationDevice(t, pool, ctx, owner.ID)
	now := time.Now().UTC().Truncate(time.Second)
	locationService := location.NewServiceWithPolicy(store, func() time.Time { return now }, 30, 300)
	placeService := place.NewService(store, func() time.Time { return now })
	enabled := true
	item, err := placeService.Create(ctx, owner.ID, place.CreateInput{
		Name: "Synthetic work", IconKey: place.IconWork, Latitude: 25.033,
		Longitude: 121.5654, RadiusM: 200, Enabled: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	first := validLocationInput(now, deviceID, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	first.AccuracyM = 5
	if _, err = locationService.Ingest(ctx, owner.ID, first); err != nil {
		t.Fatal(err)
	}
	now = now.Add(8 * time.Second)
	second := validLocationInput(now, deviceID, "cccccccc-cccc-4ccc-8ccc-cccccccccccc")
	second.AccuracyM = 5
	if _, err = locationService.Ingest(ctx, owner.ID, second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(121 * time.Second)
	current, err := locationService.LatestForOwner(ctx, owner.ID)
	if err != nil || current == nil || current.Freshness != location.Delayed || current.CurrentPlace != nil {
		t.Fatalf("stale current Place was not suppressed: %+v, %v", current, err)
	}
	disabled := false
	if _, err = placeService.Update(ctx, owner.ID, item.ID, place.UpdateInput{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err = pool.QueryRow(ctx, `SELECT state FROM place_memberships WHERE place_id=$1::uuid`, item.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != string(place.MembershipUnknown) {
		t.Fatalf("disabled Place retained membership state %q", state)
	}
}
