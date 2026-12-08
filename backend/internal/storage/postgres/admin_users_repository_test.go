package postgres

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestAdminUserListAndStatusMutationEnforceScopeAndRecentMFAIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x2a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x31}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	adminSecret := bytes.Repeat([]byte{0x42}, auth.TOTPSecretSize)
	defer clear(adminSecret)
	const ownerEmail = "owner-admin-users"
	const ownerPassword = "synthetic owner admin-users password"
	const adminEmail = "admin-admin-users"
	const adminPassword = "synthetic admin admin-users password"

	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(
		ctx, ownerEmail, ownerHash, "Synthetic Owner",
		ownerSecret, key, currentStep-1, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	serviceNow := now
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return serviceNow },
		MFAEncryptionKey: key,
	})
	defer service.Close()

	adminUser, err := service.Register(ctx, adminEmail, adminPassword, "Synthetic Admin", "")
	if err != nil {
		t.Fatal(err)
	}
	secondAdmin, err := service.Register(ctx, "second-admin-admin-users", "synthetic second admin password", "Synthetic Second Admin", "")
	if err != nil {
		t.Fatal(err)
	}
	userOne, err := service.Register(ctx, "user-one-admin-users", "synthetic user one password", "Synthetic User One", "")
	if err != nil {
		t.Fatal(err)
	}
	userTwo, err := service.Register(ctx, "user-two-admin-users", "synthetic user two password", "Synthetic User Two", "")
	if err != nil {
		t.Fatal(err)
	}

	ownerChallenge, err := service.BeginAdminLogin(ctx, ownerEmail, ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerLogin, err := service.CompleteAdminLogin(ctx, ownerChallenge.Token, testTOTPCode(ownerSecret, currentStep))
	if err != nil {
		t.Fatal(err)
	}
	ownerSession, err := service.AuthenticateAdminSession(ctx, ownerLogin.Token)
	if err != nil {
		t.Fatal(err)
	}
	ownerMutation := auth.AdminMutationPrincipal{
		SessionID: ownerSession.SessionID, UserID: owner.ID, InstanceID: instanceID,
	}
	for _, targetID := range []string{adminUser.ID, secondAdmin.ID} {
		if _, err = service.ChangeAdminUserRole(
			ctx, ownerMutation, targetID, auth.RoleAdmin,
			"Approved synthetic administrator", "request-promote-"+targetID,
		); err != nil {
			t.Fatalf("Owner could not prepare Admin target: %v", err)
		}
	}

	adminCiphertext, err := auth.EncryptMFASecret(key, adminUser.ID, adminSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(adminCiphertext)
	var ownerRevision int64
	if err = pool.QueryRow(ctx, "SELECT auth_revision FROM users WHERE id=$1::uuid", owner.ID).Scan(&ownerRevision); err != nil {
		t.Fatal(err)
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, ownerRevision, currentStep+1, adminUser.ID, adminCiphertext,
		currentStep+1, serviceNow,
	); err != nil {
		t.Fatalf("Owner could not enroll Admin MFA: %v", err)
	}
	serviceNow = now.Add(2 * auth.TOTPPeriod)
	adminChallenge, err := service.BeginAdminLogin(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	adminLogin, err := service.CompleteAdminLogin(
		ctx, adminChallenge.Token, testTOTPCode(adminSecret, currentStep+2),
	)
	if err != nil {
		t.Fatal(err)
	}
	adminSession, err := service.AuthenticateAdminSession(ctx, adminLogin.Token)
	if err != nil {
		t.Fatal(err)
	}
	adminMutation := auth.AdminMutationPrincipal{
		SessionID: adminSession.SessionID, UserID: adminUser.ID, InstanceID: instanceID,
	}

	deviceSeeds := []struct {
		id            string
		userID        string
		name          string
		version       string
		createdAt     time.Time
		lastSeenAt    time.Time
		batteryPct    int
		batteryShared bool
	}{
		{
			id: "00000000-0000-4000-8000-000000000101", userID: userOne.ID,
			name: "Private Synthetic Phone One", version: "0.4.1",
			createdAt: now.Add(-time.Hour), lastSeenAt: now.Add(-time.Minute),
			batteryPct: 73, batteryShared: true,
		},
		{
			id: "00000000-0000-4000-8000-000000000102", userID: userTwo.ID,
			name: "Private Synthetic Phone Two", version: "0.4.0",
			createdAt: now.Add(-2 * time.Hour), lastSeenAt: now.Add(-2 * time.Hour),
			batteryPct: 41, batteryShared: false,
		},
		{
			id: "00000000-0000-4000-8000-000000000103", userID: adminUser.ID,
			name: "Private Synthetic Admin Phone", version: "0.3.9",
			createdAt: now.Add(-3 * time.Hour), lastSeenAt: now.Add(-3 * time.Hour),
			batteryPct: 12, batteryShared: true,
		},
	}
	for _, seed := range deviceSeeds {
		_, err = pool.Exec(ctx, `
			INSERT INTO devices (
				id, user_id, name, platform, app_version, is_primary, status,
				last_seen_at, battery_pct, battery_shared, created_at
			) VALUES ($1::uuid, $2::uuid, $3, 'android', $4, false, 'active',
			          $5, $6, $7, $8)`,
			seed.id, seed.userID, seed.name, seed.version, seed.lastSeenAt,
			seed.batteryPct, seed.batteryShared, seed.createdAt,
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	firstDevices, err := service.ListAdminDevices(ctx, adminMutation, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(firstDevices.Items) != 2 || firstDevices.NextCursor == nil {
		t.Fatalf("first device page = %+v, want 2 items and cursor", firstDevices)
	}
	secondDevices, err := service.ListAdminDevices(
		ctx, adminMutation, 2, *firstDevices.NextCursor,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondDevices.Items) != 1 || secondDevices.NextCursor != nil {
		t.Fatalf("second device page = %+v, want one item and no cursor", secondDevices)
	}
	allDevices := append(firstDevices.Items, secondDevices.Items...)
	seenRefs := make(map[string]bool)
	for _, summary := range allDevices {
		if len(summary.DeviceRef) != 64 || seenRefs[summary.DeviceRef] {
			t.Fatalf("device ref is malformed or repeated: %q", summary.DeviceRef)
		}
		seenRefs[summary.DeviceRef] = true
		for _, seed := range deviceSeeds {
			if summary.DeviceRef == seed.id {
				t.Fatalf("device ref exposed raw device ID %q", summary.DeviceRef)
			}
		}
		encoded, marshalErr := json.Marshal(summary)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var fields map[string]json.RawMessage
		if marshalErr = json.Unmarshal(encoded, &fields); marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if len(fields) != 6 {
			t.Fatalf("admin device summary exposed unexpected fields: %s", encoded)
		}
		for _, forbidden := range []string{
			"id", "name", "user_id", "email", "battery_shared",
			"lat", "lon", "speed_kph", "current_place",
		} {
			if _, exists := fields[forbidden]; exists {
				t.Fatalf("admin device summary exposed %q: %s", forbidden, encoded)
			}
		}
		if strings.Contains(string(encoded), "Private Synthetic") ||
			strings.Contains(string(encoded), "owner-admin-users") {
			t.Fatalf("admin device summary exposed device name or email: %s", encoded)
		}
	}
	if firstDevices.Items[0].BatteryPct == nil || *firstDevices.Items[0].BatteryPct != 73 {
		t.Fatalf("consented device battery missing: %+v", firstDevices.Items[0])
	}
	if firstDevices.Items[1].BatteryPct != nil {
		t.Fatalf("battery was exposed without device opt-in: %+v", firstDevices.Items[1])
	}
	wrongInstance := adminMutation
	wrongInstance.InstanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af81"
	if _, err = service.ListAdminDevices(ctx, wrongInstance, 10, ""); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("device list accepted a wrong-Instance principal: %v", err)
	}

	firstPage, err := service.ListAdminUsers(ctx, adminMutation, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(firstPage.Items) != 1 || firstPage.NextCursor == nil {
		t.Fatalf("first page = %+v, want one item and next cursor", firstPage)
	}
	secondPage, err := service.ListAdminUsers(ctx, adminMutation, 1, *firstPage.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPage.Items) != 1 || secondPage.NextCursor != nil ||
		firstPage.Items[0].ID == secondPage.Items[0].ID {
		t.Fatalf("second page = %+v, first page = %+v", secondPage, firstPage)
	}
	for _, summary := range append(firstPage.Items, secondPage.Items...) {
		if summary.ID != userOne.ID && summary.ID != userTwo.ID {
			t.Fatalf("Admin list included non-User target %q", summary.ID)
		}
		encoded, marshalErr := json.Marshal(summary)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var fields map[string]json.RawMessage
		if marshalErr = json.Unmarshal(encoded, &fields); marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if len(fields) != 5 {
			t.Fatalf("Admin user summary exposed unexpected fields: %s", encoded)
		}
		for _, forbidden := range []string{"email", "lat", "lon", "speed_kph", "current_place"} {
			if _, exists := fields[forbidden]; exists {
				t.Fatalf("Admin user summary exposed %q", forbidden)
			}
		}
	}

	userTokens, err := service.Login(ctx, "user-one-admin-users", "synthetic user one password")
	if err != nil {
		t.Fatal(err)
	}
	userPrincipal, err := service.Authenticate(ctx, userTokens.AccessToken)
	if err != nil || userPrincipal.UserID != userOne.ID {
		t.Fatalf("User session setup failed: principal=%+v err=%v", userPrincipal, err)
	}
	if err = service.ChangeAdminUserStatus(
		ctx, ownerMutation, userOne.ID, "suspended",
		"Policy review requested", "request-suspend-user-one",
	); err != nil {
		t.Fatalf("Owner status mutation failed: %v", err)
	}
	if _, err = service.Authenticate(ctx, userTokens.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("suspension did not revoke the User session: %v", err)
	}
	var status string
	if err = pool.QueryRow(ctx, "SELECT status FROM users WHERE id=$1::uuid", userOne.ID).Scan(&status); err != nil || status != "suspended" {
		t.Fatalf("suspended target status=%q err=%v", status, err)
	}
	if err = service.ChangeAdminUserStatus(
		ctx, adminMutation, userOne.ID, "active",
		"Policy review completed", "request-reactivate-user-one",
	); err != nil {
		t.Fatalf("Admin reactivation failed: %v", err)
	}
	if err = service.ChangeAdminUserStatus(
		ctx, adminMutation, secondAdmin.ID, "suspended",
		"Must not affect privileged accounts", "request-suspend-admin",
	); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("Admin status mutation accepted a non-User target: %v", err)
	}

	serviceNow = now.Add(6*time.Minute + time.Second)
	if err = service.ChangeAdminUserStatus(
		ctx, adminMutation, userTwo.ID, "suspended",
		"Stale MFA must not authorize mutation", "request-stale-mfa-user",
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("status mutation accepted stale MFA: %v", err)
	}
	if err = pool.QueryRow(ctx, "SELECT status FROM users WHERE id=$1::uuid", userTwo.ID).Scan(&status); err != nil || status != "active" {
		t.Fatalf("stale-MFA request changed target status=%q err=%v", status, err)
	}

	// Ordinary list reads require a current admin credential, but not recent MFA.
	if _, err = service.ListAdminUsers(ctx, adminMutation, 10, ""); err != nil {
		t.Fatalf("valid Admin list read required recent MFA: %v", err)
	}
	serviceNow = now.Add(10*time.Minute + time.Second)
	firstAuditPage, err := service.ListAdminAuditEvents(ctx, adminMutation, 2, "")
	if err != nil {
		t.Fatalf("valid Admin audit read required recent MFA: %v", err)
	}
	if len(firstAuditPage.Items) != 2 || firstAuditPage.NextCursor == nil {
		t.Fatalf("first audit page = %+v, want two items and a cursor", firstAuditPage)
	}
	secondAuditPage, err := service.ListAdminAuditEvents(
		ctx, adminMutation, 2, *firstAuditPage.NextCursor,
	)
	if err != nil {
		t.Fatalf("second Admin audit page failed: %v", err)
	}
	if len(secondAuditPage.Items) == 0 ||
		firstAuditPage.Items[0].ID == secondAuditPage.Items[0].ID {
		t.Fatalf("audit cursor did not advance: first=%+v second=%+v", firstAuditPage, secondAuditPage)
	}
	wrongInstancePrincipal := adminMutation
	wrongInstancePrincipal.InstanceID = "00000000-0000-0000-0000-000000000001"
	if _, err = service.ListAdminAuditEvents(ctx, wrongInstancePrincipal, 10, ""); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("audit read accepted a principal from another Instance: %v", err)
	}
	encodedAuditEvent, err := json.Marshal(firstAuditPage.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var auditFields map[string]json.RawMessage
	if err = json.Unmarshal(encodedAuditEvent, &auditFields); err != nil {
		t.Fatal(err)
	}
	if len(auditFields) != 8 {
		t.Fatalf("audit event exposed unexpected fields: %s", encodedAuditEvent)
	}
	for _, forbidden := range []string{
		"reason", "metadata", "email", "lat", "lon", "speed_kph", "current_place", "token",
	} {
		if _, exists := auditFields[forbidden]; exists {
			t.Fatalf("audit event exposed sensitive field %q: %s", forbidden, encodedAuditEvent)
		}
	}
	if _, err = service.ListAdminAuditEvents(ctx, adminMutation, 10, "01"); !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("non-canonical decimal audit cursor accepted: %v", err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, adminLogin.Token); err != nil {
		t.Fatalf("Admin access check failed before simulated revocation race: %v", err)
	}
	if _, err = pool.Exec(ctx, `
		UPDATE admin_sessions SET revoked_at=$2
		WHERE id=$1::uuid AND revoked_at IS NULL`,
		adminSession.SessionID, serviceNow,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ListAdminUsers(ctx, adminMutation, 10, ""); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked Admin session passed transactional list recheck: %v", err)
	}
	if _, err = service.ListAdminAuditEvents(ctx, adminMutation, 10, ""); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked Admin session passed transactional audit recheck: %v", err)
	}

	var auditCount int
	if err = pool.QueryRow(ctx, `
		SELECT count(*)::integer
		FROM admin_audit_events
		WHERE target_id=$1::uuid
		  AND action IN ('admin.user.suspended','admin.user.reactivated')
		  AND result='success'
		  AND request_id IN ('request-suspend-user-one','request-reactivate-user-one')`,
		userOne.ID,
	).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("status mutation audit count=%d err=%v", auditCount, err)
	}
}
