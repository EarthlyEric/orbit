package realtime

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisBrokerIsInstanceScopedAndCarriesOnlyOutboxMetadataIntegration(t *testing.T) {
	redisURL := os.Getenv("ORBIT_TEST_REDIS_URL")
	if redisURL == "" {
		t.Skip("ORBIT_TEST_REDIS_URL missing: isolated disposable Redis required")
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal("invalid disposable Redis URL")
	}
	client := redis.NewClient(options)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = client.Ping(ctx).Err(); err != nil {
		t.Fatal("disposable Redis unavailable")
	}

	broker, err := NewRedisBroker(client, testInstanceID)
	if err != nil {
		t.Fatal(err)
	}
	otherBroker, err := NewRedisBroker(client, "ffffffff-ffff-4fff-8fff-ffffffffffff")
	if err != nil {
		t.Fatal(err)
	}
	events, err := broker.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	otherEvents, err := otherBroker.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	event := OutboxEvent{
		EventID:    "11111111-1111-4111-8111-111111111111",
		EventType:  "location.changed",
		OwnerID:    testOwnerID,
		InstanceID: testInstanceID,
		CreatedAt:  time.Now().UTC(),
	}
	if err = broker.Publish(ctx, event); err != nil {
		t.Fatal(err)
	}
	select {
	case received := <-events:
		if received.EventID != event.EventID || received.OwnerID != event.OwnerID || received.InstanceID != testInstanceID {
			t.Fatalf("received wrong event: %+v", received)
		}
	case <-ctx.Done():
		t.Fatal("same-Instance Redis subscriber did not receive event")
	}
	select {
	case received := <-otherEvents:
		t.Fatalf("cross-Instance Redis message leaked: %+v", received)
	case <-time.After(100 * time.Millisecond):
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, sensitive := range []string{"lat", "lon", "coordinates", "battery_pct", "token", "payload"} {
		if _, exists := fields[sensitive]; exists {
			t.Fatalf("Pub/Sub event contains sensitive field %q", sensitive)
		}
	}
}
