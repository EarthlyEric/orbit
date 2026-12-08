package postgres

import (
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/device"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/realtime"
	"example.com/orbit/backend/internal/social"
)

func TestRealtimeTicketIsHashOnlyOneUseAndBoundToDeviceSessionIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, pair := testAccount(t, authService, ctx, "realtime-ticket-owner")
	principal, err := authService.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	deviceService := device.NewService(store, nil)
	const deviceID = "aaaaaaaa-1111-4111-8111-111111111111"
	if _, err = deviceService.Register(ctx, principal, device.RegisterInput{
		ID: deviceID, Name: "Synthetic realtime device", Platform: "android",
	}); err != nil {
		t.Fatal(err)
	}
	principal, err = authService.Authenticate(ctx, pair.AccessToken)
	if err != nil || principal.DeviceID == nil || *principal.DeviceID != deviceID {
		t.Fatalf("session did not bind registered device: principal=%+v err=%v", principal, err)
	}
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	service := realtime.NewService(store, instanceID, func() time.Time { return now })
	ticket, err := service.CreateTicket(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	if ticket.Token == "" || ticket.ExpiresAt.Sub(now) > realtime.TicketTTL {
		t.Fatalf("invalid ticket response: expires=%s", ticket.ExpiresAt)
	}
	var storedHash string
	if err = pool.QueryRow(ctx, `
		SELECT token_hash FROM realtime_tickets WHERE session_id=$1::uuid`, principal.SessionID,
	).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != realtime.TokenHash(ticket.Token) || storedHash == ticket.Token {
		t.Fatal("database did not store only the ticket hash")
	}
	identity, err := service.ConsumeTicket(ctx, ticket.Token)
	if err != nil || identity.UserID != owner.ID || identity.InstanceID != instanceID {
		t.Fatalf("consume returned wrong identity: %+v err=%v", identity, err)
	}
	if _, err = service.ConsumeTicket(ctx, ticket.Token); !errors.Is(err, realtime.ErrInvalidTicket) {
		t.Fatalf("replayed ticket error=%v, want invalid ticket", err)
	}
	if active, err := service.SessionActive(ctx, identity); err != nil || !active {
		t.Fatalf("session inactive before logout: active=%v err=%v", active, err)
	}
	if err = authService.Logout(ctx, principal); err != nil {
		t.Fatal(err)
	}
	if active, err := service.SessionActive(ctx, identity); err != nil || active {
		t.Fatalf("session remained active after logout: active=%v err=%v", active, err)
	}
}

func TestRealtimeOutboxLeaseRetryAndPayloadHasNoCoordinatesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, pair := testAccount(t, authService, ctx, "realtime-outbox-owner")
	principal, err := authService.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	deviceService := device.NewService(store, nil)
	const deviceID = "bbbbbbbb-2222-4222-8222-222222222222"
	if _, err = deviceService.Register(ctx, principal, device.RegisterInput{
		ID: deviceID, Name: "Synthetic outbox device", Platform: "android",
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	locationService := location.NewService(store, func() time.Time { return now })
	input := location.IngestInput{
		ClientEventID: "cccccccc-3333-4333-8333-333333333333",
		DeviceID:      deviceID,
		RecordedAt:    now,
		Latitude:      25,
		Longitude:     121,
		AccuracyM:     10,
	}
	if _, err = locationService.Ingest(ctx, owner.ID, input); err != nil {
		t.Fatal(err)
	}
	var columns string
	if err = pool.QueryRow(ctx, `
		SELECT string_agg(column_name, ',' ORDER BY ordinal_position)
		FROM information_schema.columns
		WHERE table_schema=current_schema() AND table_name='realtime_outbox'`,
	).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"lat", "lon", "location", "payload", "battery_pct", "token"} {
		if containsColumn(columns, forbidden) {
			t.Fatalf("outbox schema contains sensitive field %q: %s", forbidden, columns)
		}
	}
	first, err := store.ClaimRealtimeOutbox(ctx, now.Add(time.Second), now.Add(31*time.Second), 10)
	if err != nil || len(first) != 1 || first[0].EventType != "location.changed" || first[0].OwnerID != owner.ID {
		t.Fatalf("first claim=%+v err=%v", first, err)
	}
	if second, claimErr := store.ClaimRealtimeOutbox(ctx, now.Add(2*time.Second), now.Add(32*time.Second), 10); claimErr != nil || len(second) != 0 {
		t.Fatalf("leased row was claimed twice: %+v err=%v", second, claimErr)
	}
	if err = store.ReleaseRealtimeOutbox(ctx, first[0].EventID, now.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	retry, err := store.ClaimRealtimeOutbox(ctx, now.Add(4*time.Second), now.Add(34*time.Second), 10)
	if err != nil || len(retry) != 1 || retry[0].Attempts != 2 {
		t.Fatalf("retry claim=%+v err=%v", retry, err)
	}
	if err = store.MarkRealtimeOutboxPublished(ctx, retry[0].EventID, now.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if remaining, err := store.ClaimRealtimeOutbox(ctx, now.Add(6*time.Second), now.Add(36*time.Second), 10); err != nil || len(remaining) != 0 {
		t.Fatalf("published row was reclaimed: %+v err=%v", remaining, err)
	}
}

func TestGrantRevocationOutboxTargetsViewerWithoutCoordinatePayloadIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	owner, _ := testAccount(t, authService, ctx, "realtime-revoke-owner")
	viewer, _ := testAccount(t, authService, ctx, "realtime-revoke-viewer")
	socialService := social.NewService(store, nil)
	invitation, err := socialService.Invite(ctx, owner.ID, viewer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, viewer.ID, invitation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, owner.ID, viewer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	if err = socialService.RevokeGrant(ctx, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	events, err := store.ClaimRealtimeOutbox(ctx, time.Now().UTC().Add(time.Second), time.Now().UTC().Add(31*time.Second), 10)
	if err != nil {
		t.Fatal(err)
	}
	var revoked *realtime.OutboxEvent
	for i := range events {
		if events[i].EventType == "sharing.revoked" {
			revoked = &events[i]
			break
		}
	}
	if revoked == nil || revoked.ViewerID == nil || *revoked.ViewerID != viewer.ID ||
		revoked.OwnerID != owner.ID || revoked.GrantRevision == nil {
		t.Fatalf("missing targeted revoke outbox event: %+v", events)
	}
}

func containsColumn(columns, name string) bool {
	for _, column := range strings.Split(columns, ",") {
		if column == name {
			return true
		}
	}
	return false
}
