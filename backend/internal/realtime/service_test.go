package realtime

import (
	"context"
	"regexp"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

const (
	testInstanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	testSessionID  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	testUserID     = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	testDeviceID   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

type ticketRepositoryFake struct {
	hash         string
	instanceID   string
	identity     TicketIdentity
	expiresAt    time.Time
	createCalls  int
	consumeCalls int
	active       bool
}

func (f *ticketRepositoryFake) CreateRealtimeTicket(_ context.Context, _, _, instanceID, tokenHash string, _, expiresAt time.Time) (time.Time, error) {
	f.createCalls++
	f.hash = tokenHash
	f.instanceID = instanceID
	f.expiresAt = expiresAt
	return expiresAt, nil
}

func (f *ticketRepositoryFake) ConsumeRealtimeTicket(_ context.Context, tokenHash, instanceID string, _ time.Time) (TicketIdentity, error) {
	f.consumeCalls++
	f.hash = tokenHash
	f.instanceID = instanceID
	if f.identity.InstanceID == "" {
		f.identity = TicketIdentity{SessionID: testSessionID, UserID: testUserID, InstanceID: instanceID, AuthRevision: 2}
	}
	return f.identity, nil
}

func (f *ticketRepositoryFake) RealtimeSessionActive(_ context.Context, identity TicketIdentity, _ time.Time) (bool, error) {
	return f.active && identity.InstanceID == f.instanceID, nil
}

func TestCreateTicketStoresOnlyHashAndExpiresWithinThirtySeconds(t *testing.T) {
	now := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	repository := &ticketRepositoryFake{}
	service := NewService(repository, testInstanceID, func() time.Time { return now })
	ticket, err := service.CreateTicket(context.Background(), auth.Principal{
		SessionID: testSessionID,
		UserID:    testUserID,
		DeviceID:  stringPointer(testDeviceID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ticketPattern.MatchString(ticket.Token) {
		t.Fatalf("ticket is not a 256-bit opaque base64url token")
	}
	if repository.createCalls != 1 || repository.hash != TokenHash(ticket.Token) ||
		repository.hash == ticket.Token || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(repository.hash) {
		t.Fatalf("repository did not receive only the SHA-256 ticket hash")
	}
	if !ticket.ExpiresAt.Equal(now.Add(TicketTTL)) || ticket.ExpiresAt.Sub(now) > 30*time.Second {
		t.Fatalf("unexpected expiry: %s", ticket.ExpiresAt)
	}
}

func TestTicketRequiresSessionDeviceAndValidInstance(t *testing.T) {
	repository := &ticketRepositoryFake{}
	service := NewService(repository, testInstanceID, nil)
	if _, err := service.CreateTicket(context.Background(), auth.Principal{
		SessionID: testSessionID, UserID: testUserID,
	}); err == nil {
		t.Fatal("device-less session got a realtime ticket")
	}
	if repository.createCalls != 0 {
		t.Fatal("invalid principal reached repository")
	}
}

func TestConsumeTicketHashesOpaqueValueAndRejectsMalformedTickets(t *testing.T) {
	repository := &ticketRepositoryFake{active: true}
	service := NewService(repository, testInstanceID, nil)
	if _, err := service.ConsumeTicket(context.Background(), "not-a-ticket"); err == nil {
		t.Fatal("malformed ticket accepted")
	}
	if repository.consumeCalls != 0 {
		t.Fatal("malformed ticket reached repository")
	}
	raw := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	identity, err := service.ConsumeTicket(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if repository.hash != TokenHash(raw) || repository.hash == raw || identity.InstanceID != testInstanceID {
		t.Fatal("ticket was not hashed or Instance-bound")
	}
	active, err := service.SessionActive(context.Background(), identity)
	if err != nil || !active {
		t.Fatalf("active session check failed: active=%v err=%v", active, err)
	}
	identity.InstanceID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	if active, err = service.SessionActive(context.Background(), identity); err == nil || active {
		t.Fatal("cross-Instance session validation accepted")
	}
}

func stringPointer(value string) *string { return &value }
