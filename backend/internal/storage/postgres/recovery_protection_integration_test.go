package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/invitation"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/notification"
	"example.com/orbit/backend/internal/recoveryguard"
	"example.com/orbit/backend/internal/social"
	"github.com/jackc/pgx/v5/pgxpool"
)

func befriendAndShare(t *testing.T, ctx context.Context, socialService *social.Service, ownerID, viewerID string) {
	t.Helper()
	friendship, err := socialService.Invite(ctx, ownerID, viewerID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, viewerID, friendship.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, ownerID, viewerID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
}

func notificationKinds(t *testing.T, ctx context.Context, pool *pgxpool.Pool, recipientID string) map[string]int {
	t.Helper()
	rows, err := pool.Query(ctx, `
		SELECT n.kind, count(*) FROM notifications n
		JOIN notification_push_deliveries d ON d.notification_id=n.id
		WHERE n.recipient_id=$1::uuid GROUP BY n.kind`, recipientID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	kinds := map[string]int{}
	for rows.Next() {
		var kind string
		var count int
		if err = rows.Scan(&kind, &count); err != nil {
			t.Fatal(err)
		}
		kinds[kind] = count
	}
	return kinds
}

// ADR 0030 §5 on the self-service path: SESSION_REVOKED, account and sharer
// notifications (inbound grants stay active), and the 24 h cooldown on every
// blocked action.
func TestRecoveryProtectionsAfterRecoveryCodeIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	serviceNow := time.Now().UTC()
	clock := func() time.Time { return serviceNow }
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen, Now: clock})
	defer service.Close()
	socialService := social.NewService(store, clock)
	locationService := location.NewService(store, clock)
	invitationService := invitation.NewService(store, clock)
	notificationService := notification.NewService(store, clock, nil)

	target, targetPair := testAccount(t, service, ctx, "recovered")
	sharer, _ := testAccount(t, service, ctx, "sharer")
	stranger, _ := testAccount(t, service, ctx, "stranger")
	other, _ := testAccount(t, service, ctx, "other")
	befriendAndShare(t, ctx, socialService, sharer.ID, target.ID)
	if _, err := socialService.PutGrant(ctx, target.ID, sharer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	friendship, err := socialService.Invite(ctx, target.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, other.ID, friendship.ID); err != nil {
		t.Fatal(err)
	}

	var username string
	if err = pool.QueryRow(ctx, "SELECT username::text FROM users WHERE id=$1::uuid", target.ID).Scan(&username); err != nil {
		t.Fatal(err)
	}
	codes, err := service.IssueInitialRecoveryCodes(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A session revoked for another reason keeps the generic error.
	_, logoutPair := testLoginAgain(t, service, ctx, username)
	logoutPrincipal, err := service.Authenticate(ctx, logoutPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, logoutPrincipal); err != nil {
		t.Fatal(err)
	}

	newPassword := "replacement password after recovery code"
	if err = service.RecoverWithCode(ctx, username, codes[0], newPassword, "req-account05-recover"); err != nil {
		t.Fatalf("recover: %v", err)
	}

	var revoked *auth.SessionRevokedError
	if _, err = service.Authenticate(ctx, targetPair.AccessToken); !errors.As(err, &revoked) ||
		!errors.Is(err, auth.ErrUnauthenticated) || revoked.Reason != auth.SessionRevokedPasswordReset ||
		revoked.RevokedAt.IsZero() {
		t.Fatalf("old access token err=%v, want SESSION_REVOKED password_reset", err)
	}
	if _, err = service.Refresh(ctx, targetPair.RefreshToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("old refresh token err=%v, want SESSION_REVOKED", err)
	}
	if _, err = service.Authenticate(ctx, logoutPair.AccessToken); err == nil || errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("logged-out session err=%v, want generic unauthenticated", err)
	}

	// Notifications: the account itself and the inbound sharer only, each with
	// a queued opaque push. The grant from the sharer stays active.
	if kinds := notificationKinds(t, ctx, pool, target.ID); kinds["password_reset"] != 1 || len(kinds) != 1 {
		t.Fatalf("account notifications=%v", kinds)
	}
	if kinds := notificationKinds(t, ctx, pool, sharer.ID); kinds["viewer_password_reset"] != 1 || len(kinds) != 1 {
		t.Fatalf("sharer notifications=%v", kinds)
	}
	if kinds := notificationKinds(t, ctx, pool, other.ID); len(kinds) != 0 {
		t.Fatalf("friend without a grant was notified: %v", kinds)
	}
	page, err := notificationService.List(ctx, sharer.ID, 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != notification.KindViewerPasswordReset ||
		page.Items[0].SubjectUserID != target.ID || page.Items[0].PlaceAlias != "" || page.Items[0].MessageKey != "" {
		t.Fatalf("sharer inbox=%+v err=%v", page, err)
	}
	if canView, viewErr := store.CanViewLatest(ctx, target.ID, sharer.ID); viewErr != nil || !canView {
		t.Fatalf("self-service recovery paused the inbound grant: %v %v", canView, viewErr)
	}
	claimAt := time.Now().UTC().Add(time.Second)
	events, err := store.ClaimRealtimeOutbox(ctx, claimAt, claimAt.Add(30*time.Second), 100)
	if err != nil {
		t.Fatal(err)
	}
	var sharerEvent bool
	for _, event := range events {
		if event.EventType == "notification.created" && event.ViewerID != nil && *event.ViewerID == sharer.ID {
			sharerEvent = true
		}
	}
	if !sharerEvent {
		t.Fatalf("no notification.created outbox event for the sharer: %+v", events)
	}

	// Cooldown: every blocked action returns the cooldown error.
	_, newPair := testLoginWith(t, service, ctx, username, newPassword)
	principal, err := service.Authenticate(ctx, newPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := service.Profile(ctx, principal)
	if err != nil || profile.RecoveryCooldownUntil == nil ||
		profile.RecoveryCooldownUntil.Sub(serviceNow) > recoveryguard.Cooldown ||
		profile.RecoveryCooldownUntil.Sub(serviceNow) < recoveryguard.Cooldown-time.Minute {
		t.Fatalf("profile cooldown=%v err=%v", profile.RecoveryCooldownUntil, err)
	}
	historyQuery := location.HistoryTripQuery{From: serviceNow.Add(-time.Hour), To: serviceNow}
	blocked := map[string]func() error{
		"friend invitation": func() error { _, e := socialService.Invite(ctx, target.ID, stranger.ID); return e },
		"put grant": func() error {
			_, e := socialService.PutGrant(ctx, target.ID, other.ID, social.GrantInput{CanViewLatest: true})
			return e
		},
		"widen grant": func() error {
			_, e := socialService.PutGrant(ctx, target.ID, sharer.ID, social.GrantInput{CanViewLatest: true, CanViewHistory: true})
			return e
		},
		"resume grant": func() error { _, e := socialService.ResumeGrant(ctx, target.ID, sharer.ID); return e },
		"own history": func() error {
			_, e := locationService.ListHistoryTrips(ctx, target.ID, target.ID, historyQuery)
			return e
		},
		"own route": func() error {
			_, e := locationService.ListHistoryRoute(ctx, target.ID, target.ID,
				location.HistoryRouteQuery{TripID: "00000000-0000-4000-8000-000000000009"})
			return e
		},
		"change username": func() error {
			_, e := service.ChangeUsername(ctx, principal, newPassword, "renamed-"+strings.ToLower(target.ID[:8]))
			return e
		},
		"regenerate codes": func() error {
			_, e := service.RegenerateRecoveryCodes(ctx, principal, newPassword, "req-account05-regen")
			return e
		},
		"registration invitation": func() error {
			_, e := invitationService.Create(ctx, principal, invitation.CreateInput{})
			return e
		},
	}
	for name, call := range blocked {
		err = call()
		var cooldown *recoveryguard.CooldownError
		if !errors.As(err, &cooldown) || cooldown.RetryAfter < 1 ||
			cooldown.RetryAfter > int64(recoveryguard.Cooldown/time.Second) {
			t.Fatalf("%s during cooldown err=%v, want ACCOUNT_RECOVERY_COOLDOWN", name, err)
		}
	}
	// Stopping sharing stays available during the cooldown.
	if err = socialService.RevokeGrant(ctx, target.ID, sharer.ID); err != nil {
		t.Fatalf("revoke during cooldown: %v", err)
	}
	// Another account is not affected by this account's cooldown.
	if _, err = socialService.Invite(ctx, stranger.ID, sharer.ID); err != nil {
		t.Fatalf("unrelated account blocked: %v", err)
	}

	// After 24 h the same actions succeed (or fail only on their own rules).
	serviceNow = serviceNow.Add(recoveryguard.Cooldown + time.Second)
	if profile, err = service.Profile(ctx, principal); err != nil || profile.RecoveryCooldownUntil != nil {
		t.Fatalf("profile after cooldown=%v err=%v", profile.RecoveryCooldownUntil, err)
	}
	for name, call := range blocked {
		if err = call(); errors.Is(err, recoveryguard.ErrCooldown) {
			t.Fatalf("%s still blocked after cooldown", name)
		}
	}
	if _, err = socialService.PutGrant(ctx, target.ID, sharer.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatalf("grant after cooldown: %v", err)
	}
	if _, err = locationService.ListHistoryTrips(ctx, target.ID, target.ID,
		location.HistoryTripQuery{From: serviceNow.Add(-time.Hour), To: serviceNow}); err != nil {
		t.Fatalf("own history after cooldown: %v", err)
	}
}

func TestResumePausedGrantIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	socialService := social.NewService(store, nil)
	owner, _ := testAccount(t, service, ctx, "resume-owner")
	viewer, _ := testAccount(t, service, ctx, "resume-viewer")
	stranger, _ := testAccount(t, service, ctx, "resume-stranger")
	befriendAndShare(t, ctx, socialService, owner.ID, viewer.ID)
	if _, err := pool.Exec(ctx, `
		UPDATE sharing_grants SET can_view_history=true WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`,
		owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := socialService.ResumeGrant(ctx, owner.ID, viewer.ID); !errors.Is(err, social.ErrConflict) {
		t.Fatalf("resume active grant err=%v, want conflict", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sharing_grants SET status='paused', pause_reason='viewer_recovered_by_admin', revision=revision+1
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	// Only the location owner can resume: the viewer has no grant of its own
	// towards the owner, and a stranger has none at all.
	for name, call := range map[string]func() error{
		"viewer":   func() error { _, e := socialService.ResumeGrant(ctx, viewer.ID, owner.ID); return e },
		"stranger": func() error { _, e := socialService.ResumeGrant(ctx, stranger.ID, viewer.ID); return e },
		"self":     func() error { _, e := socialService.ResumeGrant(ctx, owner.ID, owner.ID); return e },
	} {
		if err := call(); err == nil {
			t.Fatalf("%s resumed the owner's grant", name)
		}
	}
	if canView, err := store.CanViewLatest(ctx, viewer.ID, owner.ID); err != nil || canView {
		t.Fatalf("paused grant visible before resume: %v %v", canView, err)
	}
	resumed, err := socialService.ResumeGrant(ctx, owner.ID, viewer.ID)
	if err != nil || resumed.Status != social.GrantActive || resumed.PauseReason != nil ||
		!resumed.CanViewLatest || !resumed.CanViewHistory {
		t.Fatalf("resume=%+v err=%v (scopes must be kept)", resumed, err)
	}
	if canView, err := store.CanViewLatest(ctx, viewer.ID, owner.ID); err != nil || !canView {
		t.Fatalf("resumed grant not visible: %v %v", canView, err)
	}
	var events int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM sharing_grant_events
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid AND action='resumed' AND revision=$3`,
		owner.ID, viewer.ID, resumed.Revision).Scan(&events); err != nil || events != 1 {
		t.Fatalf("resumed events=%d err=%v", events, err)
	}
	if _, err = socialService.ResumeGrant(ctx, owner.ID, viewer.ID); !errors.Is(err, social.ErrConflict) {
		t.Fatalf("second resume err=%v, want conflict", err)
	}
	if err = socialService.RevokeGrant(ctx, owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.ResumeGrant(ctx, owner.ID, viewer.ID); !errors.Is(err, social.ErrConflict) {
		t.Fatalf("resume revoked grant err=%v, want conflict", err)
	}
	if _, err = socialService.ResumeGrant(ctx, owner.ID, stranger.ID); !errors.Is(err, social.ErrConflict) &&
		!errors.Is(err, social.ErrNotFound) {
		t.Fatalf("resume without friendship err=%v", err)
	}
}

func TestMigration022RollbackIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	user, pair := testAccount(t, service, ctx, "rollback-022")
	if _, err := pool.Exec(ctx, `UPDATE users SET recovered_at=now() WHERE id=$1::uuid`, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sessions SET revoked_reason='password_reset' WHERE user_id=$1::uuid`, user.ID); err == nil {
		t.Fatal("revoked_reason accepted on a live session")
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sessions SET revoked_at=now(), revoked_reason='something' WHERE user_id=$1::uuid`, user.ID); err == nil {
		t.Fatal("unknown revoked_reason accepted")
	}
	if _, err := pool.Exec(ctx, `
		UPDATE sessions SET revoked_at=now(), revoked_reason='password_reset' WHERE user_id=$1::uuid`, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO notifications (recipient_id, actor_id, kind, place_alias, created_at, expires_at)
		VALUES ($1::uuid, $1::uuid, 'password_reset', 'Home', now(), now() + interval '1 day')`, user.ID); err == nil {
		t.Fatal("password_reset notification accepted a Place alias")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO notifications (recipient_id, actor_id, kind, created_at, expires_at)
		VALUES ($1::uuid, $1::uuid, 'password_reset', now(), now() + interval '1 day')`, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(ctx, store, 21); err != nil {
		t.Fatal(err)
	}
	var notifications int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE recipient_id=$1::uuid", user.ID).Scan(&notifications); err != nil || notifications != 0 {
		t.Fatalf("notifications after rollback=%d err=%v", notifications, err)
	}
	// The session stays revoked without its reason.
	if _, err := service.Authenticate(ctx, pair.AccessToken); err == nil {
		t.Fatal("revoked session revived by rollback")
	}
	if err := store.Migrate(ctx, false); err != nil {
		t.Fatalf("re-applying 022: %v", err)
	}
}

func testLoginWith(t *testing.T, service *auth.Service, ctx context.Context, username, password string) (string, auth.TokenPair) {
	t.Helper()
	pair, err := service.Login(ctx, username, password)
	if err != nil {
		t.Fatal(err)
	}
	return username, pair
}

// testLoginAgain opens a second session for an account made by testAccount.
func testLoginAgain(t *testing.T, service *auth.Service, ctx context.Context, username string) (string, auth.TokenPair) {
	t.Helper()
	return testLoginWith(t, service, ctx, username, "synthetic integration password")
}
