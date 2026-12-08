package postgres

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/social"
)

// ADR 0030 §3 and the inbound-share pause of §5.
func TestAdminPasswordResetCodesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(auth.TOTPPeriod)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x5a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x41}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	adminSecret := bytes.Repeat([]byte{0x42}, auth.TOTPSecretSize)
	defer clear(adminSecret)

	ownerPassword := "synthetic owner reset password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(ctx, "owner-reset", ownerHash, "Synthetic Owner",
		ownerSecret, key, currentStep-1, now)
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

	register := func(username string) (auth.User, string) {
		t.Helper()
		password := "synthetic password for " + username
		user, registerErr := service.Register(ctx, username, password, "Synthetic "+username, "")
		if registerErr != nil {
			t.Fatal(registerErr)
		}
		return user, password
	}
	admin, adminPassword := register("admin-reset")
	otherAdmin, _ := register("other-admin-reset")
	target, targetPassword := register("target-reset")
	sharer, _ := register("sharer-reset")
	suspended, _ := register("suspended-reset")

	ownerPair, err := service.Login(ctx, "owner-reset", ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerBearer, err := service.Authenticate(ctx, ownerPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{admin.ID, otherAdmin.ID} {
		if _, err = service.ChangeUserRole(ctx, ownerBearer, id, auth.RoleAdmin); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET status='suspended' WHERE id=$1::uuid", suspended.ID); err != nil {
		t.Fatal(err)
	}
	adminCiphertext, err := auth.EncryptMFASecret(key, admin.ID, adminSecret)
	if err != nil {
		t.Fatal(err)
	}
	var ownerRevision int64
	if err = pool.QueryRow(ctx, "SELECT auth_revision FROM users WHERE id=$1::uuid", owner.ID).Scan(&ownerRevision); err != nil {
		t.Fatal(err)
	}
	if err = store.EnrollAdminMFA(ctx, owner.ID, ownerRevision, currentStep, admin.ID,
		adminCiphertext, currentStep, now); err != nil {
		t.Fatal(err)
	}

	consolePrincipal := func(username, password string, secret []byte, step int64) auth.AdminMutationPrincipal {
		t.Helper()
		challenge, loginErr := service.BeginAdminLogin(ctx, username, password)
		if loginErr != nil {
			t.Fatal(loginErr)
		}
		login, loginErr := service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(secret, step))
		if loginErr != nil {
			t.Fatal(loginErr)
		}
		session, loginErr := service.AuthenticateAdminSession(ctx, login.Token)
		if loginErr != nil {
			t.Fatal(loginErr)
		}
		return auth.AdminMutationPrincipal{SessionID: session.SessionID, UserID: session.UserID, InstanceID: instanceID}
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	ownerConsole := consolePrincipal("owner-reset", ownerPassword, ownerSecret, currentStep+1)
	adminConsole := consolePrincipal("admin-reset", adminPassword, adminSecret, currentStep+1)
	const reason = "User lost password and recovery codes"

	// Role matrix: Admin → User only; never self, never an Owner.
	denied := []struct {
		name      string
		principal auth.AdminMutationPrincipal
		targetID  string
		want      error
	}{
		{"admin to admin", adminConsole, otherAdmin.ID, auth.ErrForbidden},
		{"admin to owner", adminConsole, owner.ID, auth.ErrForbidden},
		{"admin to self", adminConsole, admin.ID, auth.ErrForbidden},
		{"owner to self", ownerConsole, owner.ID, auth.ErrForbidden},
		{"suspended target", ownerConsole, suspended.ID, auth.ErrConflict},
		{"unknown target", ownerConsole, "00000000-0000-4000-8000-000000000001", auth.ErrNotFound},
	}
	for _, tc := range denied {
		if _, err = service.IssuePasswordResetCode(ctx, tc.principal, tc.targetID, reason, "req-"+strings.ReplaceAll(tc.name, " ", "-")); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err=%v, want %v", tc.name, err, tc.want)
		}
	}
	if _, err = service.IssuePasswordResetCode(ctx, ownerConsole, target.ID, "no", "req-short-reason"); !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("short reason err=%v", err)
	}
	wrongInstance := ownerConsole
	wrongInstance.InstanceID = "00000000-0000-4000-8000-000000000002"
	if _, err = service.IssuePasswordResetCode(ctx, wrongInstance, target.ID, reason, "req-wrong-instance"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("wrong instance err=%v", err)
	}
	if err = service.RevokePasswordResetCode(ctx, ownerConsole, target.ID, "req-revoke-none"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("revoke without code err=%v", err)
	}

	// Owner → Admin is allowed.
	if _, err = service.IssuePasswordResetCode(ctx, ownerConsole, otherAdmin.ID, reason, "req-owner-admin"); err != nil {
		t.Fatalf("Owner could not issue for Admin: %v", err)
	}

	// A sharer shares latest + history with the target before the reset.
	socialService := social.NewService(store, nil)
	invitation, err := socialService.Invite(ctx, sharer.ID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, target.ID, invitation.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, sharer.ID, target.ID, social.GrantInput{CanViewLatest: true, CanViewHistory: true}); err != nil {
		t.Fatal(err)
	}
	// The target also shares with the sharer: outbound grants are not paused.
	if _, err = socialService.PutGrant(ctx, target.ID, sharer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	deviceID := createTestLocationDevice(t, pool, ctx, sharer.ID)
	locationNow := time.Now().UTC().Truncate(time.Second)
	locationService := location.NewService(store, func() time.Time { return locationNow })
	if _, err = locationService.Ingest(ctx, sharer.ID,
		validLocationInput(locationNow, deviceID, "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa")); err != nil {
		t.Fatal(err)
	}
	if visible, visibleErr := locationService.LatestForFriends(ctx, target.ID); visibleErr != nil || len(visible) != 1 {
		t.Fatalf("setup: target cannot see sharer: %+v %v", visible, visibleErr)
	}
	targetPair, err := service.Login(ctx, "target-reset", targetPassword)
	if err != nil {
		t.Fatal(err)
	}

	// Admin → User; issuing again revokes the first code.
	first, err := service.IssuePasswordResetCode(ctx, adminConsole, target.ID, reason, "req-admin-user-1")
	if err != nil || first.Code == "" || !first.ExpiresAt.Equal(serviceNow.UTC().Add(auth.PasswordResetCodeTTL)) {
		t.Fatalf("Admin could not issue for User: code=%+v err=%v", first, err)
	}
	second, err := service.IssuePasswordResetCode(ctx, adminConsole, target.ID, reason, "req-admin-user-2")
	if err != nil || second.Code == first.Code {
		t.Fatalf("second issue failed: %v", err)
	}
	var outstanding, stored int
	var plaintextStored bool
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE used_at IS NULL AND revoked_at IS NULL), count(*),
		       bool_or(position(convert_to($2, 'UTF8') in code_hash) > 0)
		FROM password_reset_codes WHERE user_id=$1::uuid`, target.ID, second.Code,
	).Scan(&outstanding, &stored, &plaintextStored); err != nil || outstanding != 1 || stored != 2 || plaintextStored {
		t.Fatalf("outstanding=%d stored=%d plaintext=%v err=%v", outstanding, stored, plaintextStored, err)
	}
	newPassword := "replacement password after admin reset"
	if err = service.ResetPasswordWithAdminCode(ctx, "target-reset", first.Code, newPassword, "req-redeem-old"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("superseded code err=%v", err)
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "sharer-reset", second.Code, newPassword, "req-redeem-other"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("code of another username err=%v", err)
	}

	// Recent MFA is required: a Console session older than 5 minutes fails.
	serviceNow = now.Add(auth.TOTPPeriod + 6*time.Minute)
	if _, err = service.IssuePasswordResetCode(ctx, adminConsole, target.ID, reason, "req-stale-mfa"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale MFA err=%v", err)
	}
	if err = service.RevokePasswordResetCode(ctx, adminConsole, target.ID, "req-stale-mfa-revoke"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale MFA revoke err=%v", err)
	}

	// Redeem: password replaced, sessions revoked, inbound grant paused.
	if err = service.ResetPasswordWithAdminCode(ctx, "TARGET-RESET", strings.ToLower(second.Code), newPassword, "req-redeem"); err != nil {
		t.Fatalf("redeem failed: %v", err)
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "target-reset", second.Code, "another replacement password", "req-redeem-again"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("second use err=%v", err)
	}
	if _, err = service.Authenticate(ctx, targetPair.AccessToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("old access token after admin reset err=%v, want SESSION_REVOKED", err)
	}
	if _, err = service.Refresh(ctx, targetPair.RefreshToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("old refresh token after admin reset err=%v, want SESSION_REVOKED", err)
	}
	// ADR 0030 §5: the sharer is told the grant was paused; the account
	// itself gets password_reset; both carry a queued opaque push.
	var pausedNotices, selfNotices int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE n.recipient_id=$1::uuid AND n.kind='viewer_password_reset_paused'
		                          AND n.actor_id=$2::uuid AND n.place_alias IS NULL AND n.message_key IS NULL),
		       count(*) FILTER (WHERE n.recipient_id=$2::uuid AND n.kind='password_reset')
		FROM notifications n JOIN notification_push_deliveries d ON d.notification_id=n.id`,
		sharer.ID, target.ID).Scan(&pausedNotices, &selfNotices); err != nil || pausedNotices != 1 || selfNotices != 1 {
		t.Fatalf("paused notices=%d self notices=%d err=%v", pausedNotices, selfNotices, err)
	}
	if _, err = service.Login(ctx, "target-reset", targetPassword); err == nil {
		t.Fatal("old password still accepted")
	}
	if _, err = service.Login(ctx, "target-reset", newPassword); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}

	var inboundStatus, outboundStatus string
	var pauseReason *string
	if err = pool.QueryRow(ctx, `
		SELECT status, pause_reason FROM sharing_grants WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		sharer.ID, target.ID).Scan(&inboundStatus, &pauseReason); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `
		SELECT status FROM sharing_grants WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		target.ID, sharer.ID).Scan(&outboundStatus); err != nil {
		t.Fatal(err)
	}
	if inboundStatus != social.GrantPaused || pauseReason == nil || *pauseReason != auth.PausedByAdminRecovery ||
		outboundStatus != social.GrantActive {
		t.Fatalf("inbound=%s reason=%v outbound=%s", inboundStatus, pauseReason, outboundStatus)
	}
	// "Paused means immediately unavailable": latest, history and realtime.
	if visible, visibleErr := locationService.LatestForFriends(ctx, target.ID); visibleErr != nil || len(visible) != 0 {
		t.Fatalf("paused grant still exposes latest location: %+v %v", visible, visibleErr)
	}
	if canView, viewErr := store.CanViewLatest(ctx, target.ID, sharer.ID); viewErr != nil || canView {
		t.Fatalf("paused grant still authorizes latest: %v %v", canView, viewErr)
	}
	historyQuery := location.HistoryTripQuery{From: locationNow.Add(-time.Hour), To: locationNow.Add(time.Minute)}
	if _, err = locationService.ListHistoryTrips(ctx, target.ID, sharer.ID, historyQuery); !errors.Is(err, location.ErrHistoryForbidden) {
		t.Fatalf("paused grant still exposes history: %v", err)
	}
	claimAt := serviceNow.Add(time.Second)
	if wall := time.Now().UTC().Add(time.Second); wall.After(claimAt) {
		claimAt = wall
	}
	events, err := store.ClaimRealtimeOutbox(ctx, claimAt, claimAt.Add(30*time.Second), 100)
	if err != nil {
		t.Fatal(err)
	}
	var pausedEvent bool
	for _, event := range events {
		if event.EventType == "sharing.revoked" && event.OwnerID == sharer.ID &&
			event.ViewerID != nil && *event.ViewerID == target.ID {
			pausedEvent = true
		}
	}
	if !pausedEvent {
		t.Fatalf("no sharing.revoked outbox event for the paused grant: %+v", events)
	}
	var grantEvents int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM sharing_grant_events
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid AND action='paused'`,
		sharer.ID, target.ID).Scan(&grantEvents); err != nil || grantEvents != 1 {
		t.Fatalf("paused grant events=%d err=%v", grantEvents, err)
	}
	grants, err := socialService.ListGrants(ctx, sharer.ID)
	if err != nil || len(grants) != 1 || grants[0].Status != social.GrantPaused ||
		grants[0].PauseReason == nil || *grants[0].PauseReason != auth.PausedByAdminRecovery {
		t.Fatalf("sharer grant list = %+v, %v", grants, err)
	}

	// The sharer resumes by saving the grant again.
	resumed, err := socialService.PutGrant(ctx, sharer.ID, target.ID, social.GrantInput{CanViewLatest: true})
	if err != nil || resumed.Status != social.GrantActive || resumed.PauseReason != nil {
		t.Fatalf("resume = %+v, %v", resumed, err)
	}
	if visible, visibleErr := locationService.LatestForFriends(ctx, target.ID); visibleErr != nil || len(visible) != 1 {
		t.Fatalf("resumed grant not visible: %+v %v", visible, visibleErr)
	}

	// Revoking a paused grant works too.
	if _, err = pool.Exec(ctx, `
		UPDATE sharing_grants SET status='paused', pause_reason='viewer_recovered_by_admin'
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, sharer.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if err = socialService.RevokeGrant(ctx, sharer.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `
		SELECT status, pause_reason FROM sharing_grants WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		sharer.ID, target.ID).Scan(&inboundStatus, &pauseReason); err != nil || inboundStatus != social.GrantRevoked || pauseReason != nil {
		t.Fatalf("revoking a paused grant: status=%s reason=%v err=%v", inboundStatus, pauseReason, err)
	}

	// Revoke and expiry.
	serviceNow = now.Add(10 * time.Minute)
	freshOwner := consolePrincipal("owner-reset", ownerPassword, ownerSecret, currentStep+20)
	revokedCode, err := service.IssuePasswordResetCode(ctx, freshOwner, target.ID, reason, "req-to-revoke")
	if err != nil {
		t.Fatal(err)
	}
	if err = service.RevokePasswordResetCode(ctx, freshOwner, target.ID, "req-revoke"); err != nil {
		t.Fatal(err)
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "target-reset", revokedCode.Code, newPassword, "req-redeem-revoked"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("revoked code err=%v", err)
	}
	expiring, err := service.IssuePasswordResetCode(ctx, freshOwner, target.ID, reason, "req-expiring")
	if err != nil {
		t.Fatal(err)
	}
	serviceNow = serviceNow.Add(auth.PasswordResetCodeTTL + time.Second)
	if err = service.ResetPasswordWithAdminCode(ctx, "target-reset", expiring.Code, newPassword, "req-redeem-expired"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("expired code err=%v", err)
	}

	// A code dies when its issuer may no longer issue it (Admin demoted).
	serviceNow = now.Add(15 * time.Minute)
	freshAdmin := consolePrincipal("admin-reset", adminPassword, adminSecret, currentStep+30)
	orphaned, err := service.IssuePasswordResetCode(ctx, freshAdmin, target.ID, reason, "req-orphaned")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET role='user' WHERE id=$1::uuid", admin.ID); err != nil {
		t.Fatal(err)
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "target-reset", orphaned.Code, newPassword, "req-redeem-orphaned"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("code of a demoted issuer err=%v", err)
	}

	// Audit: issue/revoke by actor, redeem by the account; reason is stored
	// but the audit API does not expose it.
	var issued, revokedAudits, recovered int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE action='admin.user.password_reset_issued' AND target_id=$1::uuid),
		       count(*) FILTER (WHERE action='admin.user.password_reset_revoked' AND target_id=$1::uuid),
		       count(*) FILTER (WHERE action='auth.password_recovered' AND target_id=$1::uuid
		                        AND reason=$2)
		FROM admin_audit_events`, target.ID, auth.PasswordRecoveredByAdminReason,
	).Scan(&issued, &revokedAudits, &recovered); err != nil {
		t.Fatal(err)
	}
	if issued != 5 || revokedAudits != 1 || recovered != 1 {
		t.Fatalf("audit issued=%d revoked=%d recovered=%d", issued, revokedAudits, recovered)
	}
	var leaked bool
	for _, secret := range []string{first.Code, second.Code, revokedCode.Code, newPassword, "target-reset"} {
		if err = pool.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM admin_audit_events WHERE reason LIKE '%' || $1 || '%' OR request_id LIKE '%' || $1 || '%')`,
			secret).Scan(&leaked); err != nil || leaked {
			t.Fatalf("audit contains a code, password or username: leaked=%v err=%v", leaked, err)
		}
	}

	// Retention: rows are deleted 7 days after expiry.
	serviceNow = now.Add(8 * 24 * time.Hour)
	if err = service.CleanupExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM password_reset_codes").Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("expired reset codes survived cleanup: %d %v", stored, err)
	}
}

// Rolling back migration 020 must never re-open a paused grant.
func TestMigration020RollbackRevokesPausedGrantsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	owner, _ := testAccount(t, service, ctx, "rollback-owner")
	viewer, _ := testAccount(t, service, ctx, "rollback-viewer")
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
	if _, err = pool.Exec(ctx, `
		UPDATE sharing_grants SET status='paused', pause_reason='viewer_recovered_by_admin'
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
		UPDATE sharing_grants SET status='paused', pause_reason='something else'
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, owner.ID, viewer.ID); err == nil {
		t.Fatal("unknown pause_reason accepted")
	}
	if _, err = pool.Exec(ctx, `
		UPDATE sharing_grants SET status='active', pause_reason='viewer_recovered_by_admin'
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, owner.ID, viewer.ID); err == nil {
		t.Fatal("pause_reason accepted on an active grant")
	}
	if err = migrateTo(ctx, store, 19); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = pool.QueryRow(ctx, `
		SELECT status FROM sharing_grants WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		owner.ID, viewer.ID).Scan(&status); err != nil || status != social.GrantRevoked {
		t.Fatalf("paused grant after rollback = %q, %v; want revoked", status, err)
	}
	if err = store.Migrate(ctx, false); err != nil {
		t.Fatalf("re-applying 020: %v", err)
	}
}
