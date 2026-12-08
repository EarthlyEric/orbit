package postgres

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/recoveryguard"
)

// ADR 0030 §6 (ACCOUNT-06): QR device link.
func TestDeviceLinkIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	serviceNow := time.Now().UTC()
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return serviceNow },
	})
	defer service.Close()
	user, pair := testAccount(t, service, ctx, "device-link")
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}

	// Happy path: start → pending → approve → claim → own session.
	started, err := service.StartDeviceLink(ctx, "Synthetic Tablet")
	if err != nil {
		t.Fatal(err)
	}
	normalized, _ := auth.NormalizeRecoveryCode(started.Code)
	var leaked bool
	if err = pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM device_link_requests
			WHERE position($1::bytea IN code_hash) > 0 OR position($2::bytea IN claim_hash) > 0
		)`, []byte(normalized), []byte(started.ClaimToken),
	).Scan(&leaked); err != nil || leaked {
		t.Fatalf("plaintext stored: leaked=%v err=%v", leaked, err)
	}
	if _, err = service.ClaimDeviceLink(ctx, started.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkPending) {
		t.Fatalf("claim before approval: %v", err)
	}
	approval, err := service.ApproveDeviceLink(ctx, principal, started.Code, "req-device-link-1")
	if err != nil || approval.DeviceName == nil || *approval.DeviceName != "Synthetic Tablet" {
		t.Fatalf("approve: %+v err=%v", approval, err)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-device-link-2"); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("second approval: %v", err)
	}
	linkedPair, err := service.ClaimDeviceLink(ctx, started.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := service.Authenticate(ctx, linkedPair.AccessToken)
	if err != nil || linked.UserID != user.ID || linked.SessionID == principal.SessionID {
		t.Fatalf("linked session: %+v err=%v", linked, err)
	}
	if _, err = service.ClaimDeviceLink(ctx, started.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("second claim: %v", err)
	}
	var sessionLinked bool
	if err = pool.QueryRow(ctx, `
		SELECT session_id::text=$1 AND claimed_at IS NOT NULL
		FROM device_link_requests WHERE approved_by=$2::uuid`, linked.SessionID, user.ID,
	).Scan(&sessionLinked); err != nil || !sessionLinked {
		t.Fatalf("request not bound to session: %v err=%v", sessionLinked, err)
	}
	var auditReason string
	if err = pool.QueryRow(ctx, `
		SELECT reason FROM admin_audit_events
		WHERE action='auth.device_link.approved' AND actor_user_id=$1::uuid AND target_id=$1::uuid`, user.ID,
	).Scan(&auditReason); err != nil || auditReason != auth.DeviceLinkApprovedReason {
		t.Fatalf("audit: %q err=%v", auditReason, err)
	}
	if strings.Contains(auditReason, normalized) {
		t.Fatal("audit contains the pairing code")
	}

	// Logging out the approving device before the claim kills the link.
	second, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	approverPair, err := service.Refresh(ctx, linkedPair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	approver, err := service.Authenticate(ctx, approverPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ApproveDeviceLink(ctx, approver, second.Code, "req-device-link-3"); err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, approver); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ClaimDeviceLink(ctx, second.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("claim after approver logout: %v", err)
	}
	// A revoked session cannot approve.
	third, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.ApproveDeviceLink(ctx, approver, mustCodeHash(t, third.Code), "req-device-link-4", serviceNow); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked session approved: %v", err)
	}

	// A password change (auth revision bump) between approval and claim kills the link.
	if _, err = service.ApproveDeviceLink(ctx, principal, third.Code, "req-device-link-5"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET auth_revision=auth_revision+1 WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ClaimDeviceLink(ctx, third.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("claim after auth revision change: %v", err)
	}

	// Suspension between approval and claim kills the link.
	other, otherPair := testAccount(t, service, ctx, "device-link-suspended")
	otherPrincipal, err := service.Authenticate(ctx, otherPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	fourth, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ApproveDeviceLink(ctx, otherPrincipal, fourth.Code, "req-device-link-6"); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET status='suspended' WHERE id=$1::uuid", other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ClaimDeviceLink(ctx, fourth.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("claim after suspension: %v", err)
	}

	// Expiry: an approved but unclaimed request cannot be claimed after TTL.
	fresh, freshPair := testAccount(t, service, ctx, "device-link-expiry")
	freshPrincipal, err := service.Authenticate(ctx, freshPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	fifth, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ApproveDeviceLink(ctx, freshPrincipal, fifth.Code, "req-device-link-7"); err != nil {
		t.Fatal(err)
	}
	serviceNow = serviceNow.Add(auth.DeviceLinkTTL)
	if _, err = service.ClaimDeviceLink(ctx, fifth.ClaimToken); !errors.Is(err, auth.ErrDeviceLinkFailed) {
		t.Fatalf("claim after expiry: %v", err)
	}
	_ = fresh

	// Cooldown after a password recovery blocks approval.
	if _, err = pool.Exec(ctx, "UPDATE users SET recovered_at=$2 WHERE id=$1::uuid", fresh.ID, serviceNow); err != nil {
		t.Fatal(err)
	}
	sixth, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ApproveDeviceLink(ctx, freshPrincipal, sixth.Code, "req-device-link-8"); !errors.Is(err, recoveryguard.ErrCooldown) {
		t.Fatalf("approval during cooldown: %v", err)
	}

	// Retention deletes requests a day past expiry.
	if err = store.CleanupExpiredSessions(ctx, serviceNow.Add(auth.DeviceLinkTTL+25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM device_link_requests").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("retention left %d requests err=%v", remaining, err)
	}
}

func TestDeviceLinkOutstandingCapIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Now().UTC()
	if _, err := pool.Exec(ctx, `
		INSERT INTO device_link_requests (code_hash, claim_hash, created_at, expires_at)
		SELECT sha256(('code' || g)::bytea), sha256(('claim' || g)::bytea), $1, $1::timestamptz + interval '3 minutes'
		FROM generate_series(1, $2::int) g`, now, auth.MaxOutstandingDeviceLinks,
	); err != nil {
		t.Fatal(err)
	}
	code := bytes.Repeat([]byte{1}, 32)
	claim := bytes.Repeat([]byte{2}, 32)
	if err := store.CreateDeviceLink(ctx, code, claim, nil, now, now.Add(auth.DeviceLinkTTL)); !errors.Is(err, auth.ErrRateLimited) {
		t.Fatalf("cap not enforced: %v", err)
	}
	// Expired requests do not count.
	if err := store.CreateDeviceLink(ctx, code, claim, nil, now.Add(auth.DeviceLinkTTL), now.Add(2*auth.DeviceLinkTTL)); err != nil {
		t.Fatalf("create after expiry: %v", err)
	}
	if err := store.CreateDeviceLink(ctx, claim, claim, nil, now.Add(auth.DeviceLinkTTL), now.Add(2*auth.DeviceLinkTTL)); err == nil {
		t.Fatal("identical code and claim digests accepted")
	}
}

func TestMigration023RollbackIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	_, pair := testAccount(t, service, ctx, "rollback-023")
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	started, err := service.StartDeviceLink(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ApproveDeviceLink(ctx, principal, started.Code, "req-rollback-023"); err != nil {
		t.Fatal(err)
	}
	linkedPair, err := service.ClaimDeviceLink(ctx, started.ClaimToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrateTo(ctx, store, 22); err != nil {
		t.Fatal(err)
	}
	var removed bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.device_link_requests') IS NULL
		   AND NOT EXISTS (SELECT 1 FROM admin_audit_events WHERE action='auth.device_link.approved')`,
	).Scan(&removed); err != nil || !removed {
		t.Fatalf("rollback left device link schema: removed=%v err=%v", removed, err)
	}
	// Sessions created through a link survive the rollback.
	if _, err = service.Authenticate(ctx, linkedPair.AccessToken); err != nil {
		t.Fatalf("linked session lost on rollback: %v", err)
	}
	if err = store.Migrate(ctx, false); err != nil {
		t.Fatalf("re-applying 023: %v", err)
	}
}

func mustCodeHash(t *testing.T, code string) []byte {
	t.Helper()
	normalized, ok := auth.NormalizeRecoveryCode(code)
	if !ok {
		t.Fatal("invalid code")
	}
	digest := sha256.Sum256([]byte(normalized))
	return digest[:]
}
