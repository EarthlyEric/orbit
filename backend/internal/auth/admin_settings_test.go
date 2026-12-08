package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAdminSettingsSnapshotExposesOnlyNonSecretDeploymentValues(t *testing.T) {
	const inviteCode = "synthetic-invite-secret"
	service := NewService(nil, ServiceConfig{
		RegistrationMode:       RegistrationInviteOnly,
		RegistrationInviteCode: inviteCode,
		MapStyleURL:            "https://tiles.example.invalid/style.json",
	})
	defer service.Close()

	snapshot := service.AdminSettingsSnapshot()
	if snapshot.RegistrationMode != RegistrationInviteOnly ||
		!snapshot.RegistrationInviteCodeConfigured ||
		snapshot.HistoryRetentionMaxDays != 30 ||
		snapshot.HistoryRetentionEnabled ||
		snapshot.MapStyleURL == nil || *snapshot.MapStyleURL != "https://tiles.example.invalid/style.json" ||
		snapshot.PushProviderConfigured || !snapshot.RequiresRedeploy {
		t.Fatalf("unexpected settings snapshot: %+v", snapshot)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), inviteCode) {
		t.Fatal("admin settings response exposed the registration invite code")
	}
}
