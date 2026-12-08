package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/social"
)

func testAccount(t *testing.T, service *auth.Service, ctx context.Context, label string) (auth.User, auth.TokenPair) {
	t.Helper()
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	email := fmt.Sprintf("s-%s", hex.EncodeToString(random))
	password := "synthetic integration password"
	user, err := service.Register(ctx, email, password, "Synthetic "+label, "")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := service.Login(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}
	return user, pair
}

func TestSocialLifecycleSharingRevocationIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return time.Now().UTC() },
	})
	socialService := social.NewService(store, nil)

	alice, alicePair := testAccount(t, authService, ctx, "alice")
	bob, bobPair := testAccount(t, authService, ctx, "bob")
	carol, carolPair := testAccount(t, authService, ctx, "carol")
	_ = alicePair
	_ = bobPair

	friendship, err := socialService.Invite(ctx, alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if friendship.Status != social.FriendshipPending {
		t.Fatalf("invite status = %q", friendship.Status)
	}
	if _, err = socialService.AcceptInvitation(ctx, carol.ID, friendship.ID); err != social.ErrForbidden {
		t.Fatalf("non-addressee accept error = %v, want forbidden", err)
	}
	if _, err = socialService.BlockFriend(ctx, carol.ID, friendship.ID); err != social.ErrForbidden {
		t.Fatalf("non-participant block error = %v, want forbidden", err)
	}
	if _, err = socialService.PutGrant(ctx, alice.ID, bob.ID, social.GrantInput{CanViewLatest: true}); err != social.ErrConflict {
		t.Fatalf("grant before acceptance error = %v, want conflict", err)
	}

	accepted, err := socialService.AcceptInvitation(ctx, bob.ID, friendship.ID)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Status != social.FriendshipAccepted {
		t.Fatalf("accept status = %q", accepted.Status)
	}
	allowed, err := socialService.CanViewLatest(ctx, bob.ID, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if allowed {
		t.Fatal("friendship must not imply sharing")
	}

	grant, err := socialService.PutGrant(ctx, alice.ID, bob.ID, social.GrantInput{CanViewLatest: true})
	if err != nil {
		t.Fatal(err)
	}
	if grant.Status != social.GrantActive || grant.Revision != 1 || !grant.CanViewLatest {
		t.Fatalf("grant = %+v", grant)
	}
	allowed, err = socialService.CanViewLatest(ctx, bob.ID, alice.ID)
	if err != nil || !allowed {
		t.Fatalf("CanViewLatest after grant = %v, %v", allowed, err)
	}
	// Reverse direction remains off: sharing is per owner/viewer.
	allowed, err = socialService.CanViewLatest(ctx, alice.ID, bob.ID)
	if err != nil || allowed {
		t.Fatalf("reverse CanViewLatest = %v, %v", allowed, err)
	}
	if _, err = socialService.PutGrant(ctx, alice.ID, bob.ID, social.GrantInput{CanViewLatest: false}); err != social.ErrInvalidInput {
		t.Fatalf("grant without latest error = %v", err)
	}
	if _, err = socialService.PutGrant(ctx, carol.ID, bob.ID, social.GrantInput{CanViewLatest: true}); err != social.ErrConflict {
		t.Fatalf("grant between non-friends error = %v", err)
	}

	if err = socialService.RevokeGrant(ctx, alice.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	allowed, err = socialService.CanViewLatest(ctx, bob.ID, alice.ID)
	if err != nil || allowed {
		t.Fatalf("CanViewLatest after revoke = %v, %v", allowed, err)
	}
	grants, err := socialService.ListGrants(ctx, alice.ID)
	if err != nil || len(grants) != 1 || grants[0].Status != social.GrantRevoked {
		t.Fatalf("grants after revoke = %+v, %v", grants, err)
	}

	// Re-enable, then removal must revoke immediately.
	if _, err = socialService.PutGrant(ctx, alice.ID, bob.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	if err = socialService.RemoveFriend(ctx, bob.ID, friendship.ID); err != nil {
		t.Fatal(err)
	}
	allowed, err = socialService.CanViewLatest(ctx, bob.ID, alice.ID)
	if err != nil || allowed {
		t.Fatalf("CanViewLatest after friendship removal = %v, %v", allowed, err)
	}

	// Block is participant-only and keeps the blocked actor from re-inviting.
	if _, err = socialService.Invite(ctx, alice.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.BlockFriend(ctx, bob.ID, friendship.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.Invite(ctx, alice.ID, bob.ID); err != social.ErrConflict {
		t.Fatalf("invite after block error = %v, want conflict", err)
	}
	friends, err := socialService.ListFriends(ctx, alice.ID)
	if err != nil || len(friends) != 1 || friends[0].Status != social.FriendshipBlocked {
		t.Fatalf("friends after block = %+v, %v", friends, err)
	}
	_ = carolPair
}

func socialTestTOTPCode(t *testing.T, secret []byte, now time.Time) string {
	t.Helper()
	step := now.Unix() / 30
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	if _, err := mac.Write(counter[:]); err != nil {
		t.Fatal(err)
	}
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 0x0f
	value := binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

func TestAdminElevationBoundToSessionAndRoleIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	clock := func() time.Time { return now }
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              clock,
		MFAEncryptionKey: key,
	})
	user, pair := testAccount(t, service, ctx, "elevation")
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.StepUpAdmin(
		ctx, principal, "synthetic integration password", "123456", instanceID,
	); err != auth.ErrForbidden {
		t.Fatalf("User step-up error = %v, want forbidden", err)
	}

	secret := make([]byte, 20)
	for i := range secret {
		secret[i] = byte(255 - i)
	}
	ciphertext, err := auth.EncryptMFASecret(key, user.ID, secret)
	if err != nil {
		t.Fatal(err)
	}
	var revision int64
	if err = pool.QueryRow(ctx, "SELECT auth_revision FROM users WHERE id=$1::uuid", user.ID).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET role='admin' WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO user_mfa_credentials (user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
		VALUES ($1::uuid, $2, 0, $3)`, user.ID, ciphertext, now); err != nil {
		t.Fatal(err)
	}

	code := socialTestTOTPCode(t, secret, now)
	elevation, err := service.StepUpAdmin(ctx, principal, "synthetic integration password", code, instanceID)
	if err != nil {
		t.Fatal(err)
	}
	elevated, err := service.AuthenticateAdminElevation(ctx, elevation.Token)
	if err != nil {
		t.Fatal(err)
	}
	info, err := service.AdminAccessForElevation(ctx, elevated, instanceID)
	if err != nil {
		t.Fatal(err)
	}
	if info.Role != auth.RoleAdmin || info.InstanceID != instanceID {
		t.Fatalf("admin access = %+v", info)
	}
	if _, err = service.AdminAccessForElevation(ctx, elevated, "00000000-0000-4000-8000-000000000099"); err != auth.ErrUnauthenticated {
		t.Fatalf("elevation accepted by another instance: %v", err)
	}
	// A normal API credential must not be accepted as elevation.
	if _, err = service.AuthenticateAdminElevation(ctx, pair.AccessToken); err != auth.ErrUnauthenticated {
		t.Fatalf("access token as elevation error = %v", err)
	}
	// Replaying the same TOTP step must fail.
	if _, err = service.StepUpAdmin(ctx, principal, "synthetic integration password", code, instanceID); err != auth.ErrInvalidCredentials {
		t.Fatalf("replayed TOTP error = %v", err)
	}

	if _, err = pool.Exec(ctx, "UPDATE users SET role='user', auth_revision=auth_revision+1 WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.AuthenticateAdminElevation(ctx, elevation.Token); err != auth.ErrUnauthenticated {
		t.Fatal("elevation survived role demotion")
	}
}

func TestAdminElevationRevokedOnLogoutIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
		MFAEncryptionKey: key,
	})
	user, pair := testAccount(t, service, ctx, "logout")
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 20)
	for i := range secret {
		secret[i] = byte(i + 3)
	}
	ciphertext, err := auth.EncryptMFASecret(key, user.ID, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET role='owner' WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO user_mfa_credentials (user_id, totp_secret_ciphertext, last_used_step, enrolled_at)
		VALUES ($1::uuid, $2, 0, $3)`, user.ID, ciphertext, now); err != nil {
		t.Fatal(err)
	}
	elevation, err := service.StepUpAdmin(ctx, principal, "synthetic integration password", socialTestTOTPCode(t, secret, now), instanceID)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, principal); err != nil {
		t.Fatal(err)
	}
	if _, err = service.AuthenticateAdminElevation(ctx, elevation.Token); err != auth.ErrUnauthenticated {
		t.Fatal("elevation survived session logout")
	}
}
