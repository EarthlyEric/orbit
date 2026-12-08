package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/orbit/backend/internal/location"
	"github.com/coder/websocket"
)

const testOwnerID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"

type fakeLocationReader struct {
	mu      sync.Mutex
	items   []location.VisibleLocation
	canView bool
	readErr error
	reads   int
}

func (f *fakeLocationReader) LatestForFriends(context.Context, string) ([]location.VisibleLocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return append([]location.VisibleLocation(nil), f.items...), f.readErr
}

func (f *fakeLocationReader) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

func (f *fakeLocationReader) CanViewOwner(context.Context, string, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.canView, f.readErr
}

func TestWebSocketOnlySendsCurrentAuthorizedFriendEvents(t *testing.T) {
	repository := &ticketRepositoryFake{
		identity:   TicketIdentity{SessionID: testSessionID, UserID: testUserID, InstanceID: testInstanceID, AuthRevision: 2},
		instanceID: testInstanceID,
		active:     true,
	}
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	locationReader := &fakeLocationReader{
		items: []location.VisibleLocation{{
			OwnerID: testOwnerID, Latitude: 12.5, Longitude: 13.5,
			AccuracyM: 4, RecordedAt: now, Freshness: location.Fresh,
			MotionState: location.MotionMoving, LastReportedAt: now,
		}},
		canView: true,
	}
	hub := NewHub(NewService(repository, testInstanceID, func() time.Time { return now }), locationReader, testInstanceID, func() time.Time { return now })
	defer hub.Close()
	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	connection := dialRealtime(t, server.URL)
	defer connection.Close(websocket.StatusNormalClosure, "test complete")
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "auth", Ticket: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	if got := readServerEvent(t, connection)["type"]; got != "session.ready" {
		t.Fatalf("first authorized event = %v, want session.ready", got)
	}
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "subscribe", Channel: "friends.latest"})
	if got := readServerEvent(t, connection)["type"]; got != "subscription.ready" {
		t.Fatalf("subscription ack = %v", got)
	}

	hub.Dispatch(OutboxEvent{
		EventID: "ffffffff-ffff-4fff-8fff-ffffffffffff", EventType: "location.changed",
		OwnerID: testOwnerID, InstanceID: testInstanceID, CreatedAt: now,
	})
	updated := readServerEvent(t, connection)
	if updated["type"] != "location.updated" {
		t.Fatalf("event = %v, want location.updated", updated["type"])
	}
	payload, ok := updated["payload"].(map[string]any)
	if !ok || payload["owner_id"] != testOwnerID || payload["current_place"] != nil {
		t.Fatalf("location payload was malformed or Place was inferred: %#v", updated["payload"])
	}

	hub.Dispatch(OutboxEvent{
		EventID: "11111111-1111-4111-8111-111111111111", EventType: "sharing.revoked",
		OwnerID: testOwnerID, ViewerID: stringPointer(testUserID), GrantRevision: int64Pointer(4),
		InstanceID: testInstanceID, CreatedAt: now,
	})
	revoked := readServerEvent(t, connection)
	if revoked["type"] != "sharing.revoked" {
		t.Fatalf("event = %v, want sharing.revoked", revoked["type"])
	}
	revokedPayload, _ := revoked["payload"].(map[string]any)
	if revokedPayload["owner_id"] != testOwnerID || revokedPayload["grant_revision"] != float64(4) {
		t.Fatalf("unexpected revoke payload: %#v", revoked["payload"])
	}
	if _, exists := revokedPayload["lat"]; exists {
		t.Fatal("revocation event contained coordinates")
	}
	if locationReader.readCount() < 2 {
		t.Fatal("location event was not reauthorized through current REST query")
	}
}

func TestNotificationEventIsTargetedWithoutSubscriptionAndContainsOnlyOpaqueID(t *testing.T) {
	repository := &ticketRepositoryFake{
		identity:   TicketIdentity{SessionID: testSessionID, UserID: testUserID, InstanceID: testInstanceID, AuthRevision: 2},
		instanceID: testInstanceID,
		active:     true,
	}
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	hub := NewHub(NewService(repository, testInstanceID, func() time.Time { return now }), &fakeLocationReader{}, testInstanceID, func() time.Time { return now })
	defer hub.Close()
	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	connection := dialRealtime(t, server.URL)
	defer connection.Close(websocket.StatusNormalClosure, "test complete")
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "auth", Ticket: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	if got := readServerEvent(t, connection)["type"]; got != "session.ready" {
		t.Fatalf("ready event = %v, want session.ready", got)
	}

	const notificationID = "33333333-3333-4333-8333-333333333333"
	hub.Dispatch(OutboxEvent{
		EventID:   "44444444-4444-4444-8444-444444444444",
		EventType: "notification.created", OwnerID: testOwnerID,
		ViewerID: stringPointer(testUserID), NotificationID: notificationID,
		InstanceID: testInstanceID, CreatedAt: now,
	})
	event := readServerEvent(t, connection)
	if event["type"] != "notification.created" {
		t.Fatalf("event = %v, want notification.created", event["type"])
	}
	payload, ok := event["payload"].(map[string]any)
	if !ok || len(payload) != 1 || payload["notification_id"] != notificationID {
		t.Fatalf("notification WS payload contains more than opaque ID: %#v", event["payload"])
	}
}

func TestNotificationOutboxEventRequiresViewerAndOpaqueID(t *testing.T) {
	base := OutboxEvent{
		EventID:   "44444444-4444-4444-8444-444444444444",
		EventType: "notification.created", OwnerID: testOwnerID,
		ViewerID: stringPointer(testUserID), NotificationID: "33333333-3333-4333-8333-333333333333",
		InstanceID: testInstanceID,
	}
	if !validOutboxEvent(base) {
		t.Fatal("valid targeted notification outbox event was rejected")
	}
	invalid := base
	invalid.NotificationID = ""
	if validOutboxEvent(invalid) {
		t.Fatal("notification outbox event without opaque ID was accepted")
	}
	invalid = base
	invalid.ViewerID = nil
	if validOutboxEvent(invalid) {
		t.Fatal("broadcast notification outbox event was accepted")
	}
	invalid = base
	invalid.NotificationID = "raw-home-location"
	if validOutboxEvent(invalid) {
		t.Fatal("notification outbox event with non-UUID identifier was accepted")
	}
}

func TestWebSocketRejectsQueryOriginAndNonFriendsChannels(t *testing.T) {
	repository := &ticketRepositoryFake{instanceID: testInstanceID, active: true}
	hub := NewHub(NewService(repository, testInstanceID, nil), &fakeLocationReader{}, testInstanceID, nil)
	defer hub.Close()
	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()

	response, err := http.Get(server.URL + "/?ticket=secret")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("query-string ticket status=%d", response.StatusCode)
	}

	request, err := http.NewRequest(http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "https://console.example.invalid")
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("browser Origin status=%d", response.StatusCode)
	}

	connection := dialRealtime(t, server.URL)
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "auth", Ticket: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	if got := readServerEvent(t, connection)["type"]; got != "session.ready" {
		t.Fatalf("ready event = %v", got)
	}
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "subscribe", Channel: "friends.latest"})
	_ = readServerEvent(t, connection)
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "subscribe", Channel: "user:" + testOwnerID})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, err = connection.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("arbitrary channel close status=%v err=%v", websocket.CloseStatus(err), err)
	}
}

func TestWebSocketDoesNotSendLocationAfterShareRevocation(t *testing.T) {
	repository := &ticketRepositoryFake{
		identity:   TicketIdentity{SessionID: testSessionID, UserID: testUserID, InstanceID: testInstanceID, AuthRevision: 2},
		instanceID: testInstanceID,
		active:     true,
	}
	locationReader := &fakeLocationReader{canView: false}
	hub := NewHub(NewService(repository, testInstanceID, nil), locationReader, testInstanceID, nil)
	defer hub.Close()
	server := httptest.NewServer(http.HandlerFunc(hub.ServeHTTP))
	defer server.Close()
	connection := dialRealtime(t, server.URL)
	defer connection.Close(websocket.StatusNormalClosure, "test complete")
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "auth", Ticket: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	_ = readServerEvent(t, connection)
	writeClientFrame(t, connection, clientMessage{Version: 1, Type: "subscribe", Channel: "friends.latest"})
	_ = readServerEvent(t, connection)
	hub.Dispatch(OutboxEvent{
		EventID: "22222222-2222-4222-8222-222222222222", EventType: "location.changed",
		OwnerID: testOwnerID, InstanceID: testInstanceID,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, _, err := connection.Read(ctx)
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("expected no location event after revocation, got err=%v", err)
	}
	if locationReader.readCount() == 0 {
		t.Fatal("location authorization was not checked")
	}
}

func dialRealtime(t *testing.T, serverURL string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(serverURL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	connection, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return connection
}

func writeClientFrame(t *testing.T, connection *websocket.Conn, message clientMessage) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	encoded, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if err = connection.Write(ctx, websocket.MessageText, encoded); err != nil {
		t.Fatal(err)
	}
}

func readServerEvent(t *testing.T, connection *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	messageType, encoded, err := connection.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if messageType != websocket.MessageText {
		t.Fatalf("server message type=%v", messageType)
	}
	var result map[string]any
	if err = json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func int64Pointer(value int64) *int64 { return &value }
