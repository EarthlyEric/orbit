package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/invitation"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRegistrationInvitationLifecycleIsAtomicAndInstanceBoundIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	owner := invitationTestOwner(t, store, pool, ctx, "lifecycle")
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationInviteOnly,
		Now:              func() time.Time { return now },
	})
	t.Cleanup(service.Close)

	validCode := invitationTestCode(t, "valid")
	valid := createTestInvitation(t, store, ctx, owner.ID, validCode, now.Add(time.Hour), now)
	if _, err := service.Register(ctx, invitationTestEmail(t, "valid"), "synthetic invite password", "Synthetic Invite User", validCode); err != nil {
		t.Fatalf("valid invitation registration failed: %v", err)
	}
	if _, err := service.Register(ctx, invitationTestEmail(t, "replay"), "synthetic invite password", "Replay User", validCode); !errors.Is(err, auth.ErrRegistrationDenied) {
		t.Fatalf("replayed invitation error=%v, want registration denied", err)
	}
	var useCount int
	var consumedAt *time.Time
	if err := pool.QueryRow(ctx, `
		SELECT use_count, consumed_at
		FROM registration_invitations
		WHERE id=$1::uuid`, valid.ID).Scan(&useCount, &consumedAt); err != nil {
		t.Fatal(err)
	}
	if useCount != 1 || consumedAt == nil {
		t.Fatalf("one-time invitation state use_count=%d consumed_at=%v", useCount, consumedAt)
	}

	expiredCode := invitationTestCode(t, "expired")
	createTestInvitation(t, store, ctx, owner.ID, expiredCode, now.Add(-time.Second), now)
	if _, err := service.Register(ctx, invitationTestEmail(t, "expired"), "synthetic invite password", "Expired User", expiredCode); !errors.Is(err, auth.ErrRegistrationDenied) {
		t.Fatalf("expired invitation error=%v, want registration denied", err)
	}

	revokedCode := invitationTestCode(t, "revoked")
	revoked := createTestInvitation(t, store, ctx, owner.ID, revokedCode, now.Add(time.Hour), now)
	if err := store.RevokeInvitation(ctx, owner.ID, revoked.ID, now); err != nil {
		t.Fatalf("revoke invitation: %v", err)
	}
	if _, err := service.Register(ctx, invitationTestEmail(t, "revoked"), "synthetic invite password", "Revoked User", revokedCode); !errors.Is(err, auth.ErrRegistrationDenied) {
		t.Fatalf("revoked invitation error=%v, want registration denied", err)
	}
}

func TestRegistrationInvitationIsBoundToInstanceAndConcurrentConsumptionIsOneUseIntegration(t *testing.T) {
	storeA, poolA, ctxA := isolatedAuthStore(t)
	ownerA := invitationTestOwner(t, storeA, poolA, ctxA, "instance-a")
	now := time.Now().UTC().Truncate(time.Microsecond)
	code := invitationTestCode(t, "cross-instance")
	createTestInvitation(t, storeA, ctxA, ownerA.ID, code, now.Add(time.Hour), now)

	storeB, poolB, ctxB := isolatedAuthStore(t)
	_ = invitationTestOwner(t, storeB, poolB, ctxB, "instance-b")
	serviceB := auth.NewService(storeB, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationInviteOnly,
		Now:              func() time.Time { return now },
	})
	t.Cleanup(serviceB.Close)
	if _, err := serviceB.Register(ctxB, invitationTestEmail(t, "cross-instance"), "synthetic invite password", "Cross Instance User", code); !errors.Is(err, auth.ErrRegistrationDenied) {
		t.Fatalf("cross-instance invitation error=%v, want registration denied", err)
	}

	raceStore, racePool, raceCtx := isolatedAuthStore(t)
	raceOwner := invitationTestOwner(t, raceStore, racePool, raceCtx, "race")
	raceCode := invitationTestCode(t, "race")
	raceInvitation := createTestInvitation(t, raceStore, raceCtx, raceOwner.ID, raceCode, now.Add(time.Hour), now)

	results := make(chan error, 2)
	var wait sync.WaitGroup
	wait.Add(2)
	for i := range 2 {
		go func(index int) {
			defer wait.Done()
			// Race the transactional consumption directly: auth.Register lets
			// only one unauthenticated registration hash at a time (ADR 0029),
			// so racing it would mostly measure that limit instead.
			raceHash := sha256.Sum256([]byte(raceCode))
			_, err := raceStore.CreateUserWithInvitation(
				raceCtx,
				invitationTestEmail(t, fmt.Sprintf("race-%d", index)),
				"argon-placeholder",
				fmt.Sprintf("Race User %d", index),
				raceHash[:],
				now,
			)
			results <- err
		}(i)
	}
	wait.Wait()
	close(results)

	var successes, denied int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, auth.ErrRegistrationDenied):
			denied++
		default:
			t.Fatalf("concurrent invitation registration error=%v", err)
		}
	}
	if successes != 1 || denied != 1 {
		t.Fatalf("concurrent invitation results successes=%d denied=%d", successes, denied)
	}
	var useCount int
	if err := racePool.QueryRow(raceCtx, `
		SELECT use_count FROM registration_invitations WHERE id=$1::uuid`,
		raceInvitation.ID).Scan(&useCount); err != nil {
		t.Fatal(err)
	}
	if useCount != 1 {
		t.Fatalf("concurrent invitation use_count=%d, want 1", useCount)
	}
}

func invitationTestOwner(t *testing.T, store Store, pool *pgxpool.Pool, ctx context.Context, suffix string) auth.User {
	t.Helper()
	passwordHash, err := auth.HashPassword("synthetic owner password")
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, auth.TOTPSecretSize)
	for index := range secret {
		secret[index] = byte(index + 1)
	}
	key := make([]byte, 32)
	for index := range key {
		key[index] = byte(0xa0 + index)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	owner, err := store.InitializeOwner(
		ctx,
		fmt.Sprintf("invite-owner-%s", suffix),
		passwordHash,
		"Synthetic Invitation Owner",
		secret,
		key,
		now.Unix()/30,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET can_invite_users=true WHERE id=$1::uuid", owner.ID); err != nil {
		t.Fatal(err)
	}
	return owner
}

func invitationTestCode(t *testing.T, label string) string {
	t.Helper()
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("synthetic-%s-%s", label, hex.EncodeToString(random))
}

func invitationTestEmail(t *testing.T, label string) string {
	t.Helper()
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("i-%s-%s", hex.EncodeToString(random)[:10], label)
}

func createTestInvitation(
	t *testing.T,
	store Store,
	ctx context.Context,
	ownerID, code string,
	expiresAt, now time.Time,
) invitation.Invitation {
	t.Helper()
	hash := sha256.Sum256([]byte(code))
	item, err := store.CreateInvitation(ctx, ownerID, hash[:], expiresAt, now)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestRegistrationInvitationCreatorPolicyIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	owner := invitationTestOwner(t, store, pool, ctx, "policy")
	if _, err := pool.Exec(ctx, "UPDATE users SET can_invite_users=false WHERE id=$1::uuid", owner.ID); err != nil {
		t.Fatal(err)
	}
	setPolicy := func(mode, creators string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `
			UPDATE server_settings SET registration_mode=$1, invitation_creators=$2
			WHERE singleton=true`, mode, creators); err != nil {
			t.Fatal(err)
		}
	}
	create := func(userID, label string) error {
		t.Helper()
		sum := sha256.Sum256([]byte(invitationTestCode(t, label)))
		_, err := store.CreateInvitation(ctx, userID, sum[:], now.Add(time.Hour), now)
		return err
	}
	user, err := store.CreateUser(ctx, invitationTestEmail(t, "policy-user"), "synthetic-hash", "Synthetic Policy User")
	if err != nil {
		t.Fatal(err)
	}

	setPolicy(auth.RegistrationInviteOnly, auth.InvitationCreatorsAllowlist)
	if err = create(owner.ID, "owner"); err != nil {
		t.Fatalf("Owner without flag must create invitations: %v", err)
	}
	if err = create(user.ID, "user-not-allowlisted"); !errors.Is(err, invitation.ErrForbidden) {
		t.Fatalf("User off allowlist error=%v, want forbidden", err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET can_invite_users=true WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if err = create(user.ID, "user-allowlisted"); err != nil {
		t.Fatalf("allowlisted User must create invitations: %v", err)
	}
	profile, err := store.GetProfile(ctx, user.ID)
	if err != nil || !profile.InvitePermission {
		t.Fatalf("GetProfile must load can_invite_users: %+v %v", profile, err)
	}

	if _, err = pool.Exec(ctx, "UPDATE users SET can_invite_users=false WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	setPolicy(auth.RegistrationInviteOnly, auth.InvitationCreatorsAllUsers)
	if err = create(user.ID, "user-all-users"); err != nil {
		t.Fatalf("all_users policy must allow an active User: %v", err)
	}

	setPolicy(auth.RegistrationOpen, auth.InvitationCreatorsAllUsers)
	if err = create(owner.ID, "owner-open"); !errors.Is(err, invitation.ErrNotInviteOnly) {
		t.Fatalf("open mode error=%v, want not-invite-only", err)
	}
	setPolicy(auth.RegistrationInviteOnly, auth.InvitationCreatorsAllUsers)
	if _, err = pool.Exec(ctx, "UPDATE users SET status='suspended' WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if err = create(user.ID, "user-suspended"); !errors.Is(err, invitation.ErrForbidden) {
		t.Fatalf("suspended User error=%v, want forbidden", err)
	}
	var created int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM registration_invitations WHERE creator_user_id=$1::uuid`, user.ID,
	).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if created != 2 {
		t.Fatalf("User invitations created=%d, want 2", created)
	}

	if _, err = pool.Exec(ctx, `UPDATE server_settings SET invitation_creators='everyone' WHERE singleton=true`); err == nil {
		t.Fatal("invitation_creators CHECK constraint must reject unknown values")
	}
}

func TestRegistrationPolicyUpdateRequiresRecentOwnerMFAAndAuditsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := make([]byte, 32)
	for index := range key {
		key[index] = 0x2b
	}
	ownerSecret := make([]byte, auth.TOTPSecretSize)
	for index := range ownerSecret {
		ownerSecret[index] = 0x41
	}
	ownerPassword := "synthetic owner policy password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.InitializeOwner(
		ctx, "owner-policy", ownerHash, "Synthetic Policy Owner",
		ownerSecret, key, currentStep-1, now,
	); err != nil {
		t.Fatal(err)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		DynamicRegistrationPolicy: true,
		Now:                       func() time.Time { return now },
		MFAEncryptionKey:          key,
	})
	defer service.Close()
	challenge, err := service.BeginAdminLogin(ctx, "owner-policy", ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(ownerSecret, currentStep))
	if err != nil {
		t.Fatal(err)
	}
	session, err := service.AuthenticateAdminSession(ctx, login.Token)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.AdminMutationPrincipal{SessionID: session.SessionID, UserID: session.UserID, InstanceID: instanceID}
	next := auth.RegistrationPolicy{RegistrationMode: auth.RegistrationOpen, InvitationCreators: auth.InvitationCreatorsAllUsers}

	if _, err = store.UpdateRegistrationPolicy(ctx, actor, next, "Stale MFA attempt", "req-policy-stale", now.Add(5*time.Minute+time.Second)); err == nil {
		t.Fatal("stale MFA must not change the registration policy")
	}
	if policy, loadErr := store.LoadRegistrationPolicy(ctx); loadErr != nil || policy.RegistrationMode != auth.RegistrationInviteOnly {
		t.Fatalf("stale MFA changed policy: %+v %v", policy, loadErr)
	}

	updated, err := store.UpdateRegistrationPolicy(ctx, actor, next, "Open registration for launch", "req-policy-1", now)
	if err != nil || updated != next {
		t.Fatalf("Owner policy update=%+v err=%v", updated, err)
	}
	if got := service.RegistrationMode(ctx); got != auth.RegistrationOpen {
		t.Fatalf("discovery hint must follow the stored policy without restart, got %q", got)
	}
	if _, err = service.Register(ctx, "open-policy", "synthetic open password", "Open Policy User", ""); err != nil {
		t.Fatalf("open policy must allow registration without restart: %v", err)
	}
	var action, targetType, targetID, reason string
	if err = pool.QueryRow(ctx, `
		SELECT action, target_type, target_id::text, reason
		FROM admin_audit_events
		WHERE request_id='req-policy-1'`,
	).Scan(&action, &targetType, &targetID, &reason); err != nil {
		t.Fatal(err)
	}
	if action != "admin.registration_policy.changed" || targetType != "server_settings" ||
		targetID != instanceID || reason != "Open registration for launch" {
		t.Fatalf("unexpected audit row %q %q %q %q", action, targetType, targetID, reason)
	}

	disabled := auth.RegistrationPolicy{RegistrationMode: auth.RegistrationDisabled, InvitationCreators: auth.InvitationCreatorsAllowlist}
	if _, err = store.UpdateRegistrationPolicy(ctx, actor, disabled, "Close registration", "req-policy-2", now); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Register(ctx, "closed-policy", "synthetic closed password", "Closed Policy User", ""); !errors.Is(err, auth.ErrRegistrationDenied) {
		t.Fatalf("disabled policy error=%v, want registration denied", err)
	}
}

func TestInvitationAvailableMatchesConsumableInvitationsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	owner := invitationTestOwner(t, store, pool, ctx, "availability")
	hashOf := func(code string) []byte {
		sum := sha256.Sum256([]byte(code))
		return sum[:]
	}
	validCode := invitationTestCode(t, "available")
	createTestInvitation(t, store, ctx, owner.ID, validCode, now.Add(time.Hour), now)
	expiredCode := invitationTestCode(t, "unavailable-expired")
	createTestInvitation(t, store, ctx, owner.ID, expiredCode, now.Add(-time.Second), now)
	cases := []struct {
		name string
		code string
		want bool
	}{
		{"valid", validCode, true},
		{"expired", expiredCode, false},
		{"unknown", invitationTestCode(t, "never-issued"), false},
	}
	for _, tc := range cases {
		got, err := store.InvitationAvailable(ctx, hashOf(tc.code), now)
		if err != nil || got != tc.want {
			t.Fatalf("%s: available=%v err=%v, want %v", tc.name, got, err, tc.want)
		}
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationInviteOnly,
		Now:              func() time.Time { return now },
	})
	t.Cleanup(service.Close)
	if _, err := service.Register(ctx, invitationTestEmail(t, "availability"), "synthetic invite password", "Availability User", validCode); err != nil {
		t.Fatalf("register with available invitation: %v", err)
	}
	if got, err := store.InvitationAvailable(ctx, hashOf(validCode), now); err != nil || got {
		t.Fatalf("consumed one-use invitation still available=%v err=%v", got, err)
	}
}
