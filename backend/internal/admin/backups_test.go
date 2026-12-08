package admin

import (
	"context"
	"encoding/json"
	"testing"
)

func TestBackupsSnapshotDoesNotInventBackupEvidence(t *testing.T) {
	snapshot := NewBackupsService().Snapshot(context.Background())
	if snapshot.Status != "not_configured" || snapshot.LastSuccessAt != nil || snapshot.ExpiresAt != nil {
		t.Fatalf("unexpected backup snapshot: %+v", snapshot)
	}

	body, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 3 {
		t.Fatalf("backup status must stay metadata-only, got %s", body)
	}
}
