package admin

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestNotificationsSnapshotReportsMissingProviderWithoutMessageData(t *testing.T) {
	const generatedAt = "2026-11-25T00:00:00Z"
	clock, err := time.Parse(time.RFC3339, generatedAt)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := NewNotificationsService(func() time.Time { return clock }).Snapshot(context.Background())
	if snapshot.Provider != "not_configured" || snapshot.QueueDepth != 0 || snapshot.Failed5m != 0 ||
		!snapshot.GeneratedAt.Equal(clock) {
		t.Fatalf("unexpected push health snapshot: %+v", snapshot)
	}

	body, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 {
		t.Fatalf("push health must stay aggregate-only, got %s", body)
	}
}
