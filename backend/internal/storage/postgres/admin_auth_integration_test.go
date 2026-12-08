package postgres

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP uses HMAC-SHA1.
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestAdminMFAChallengeAndSessionRequireOwnerEnrollmentAndAreRevokedOnRoleChangeIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x2a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x31}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	adminSecret := bytes.Repeat([]byte{0x42}, auth.TOTPSecretSize)
	defer clear(adminSecret)
	ownerPassword := "synthetic owner admin-console password"
	adminPassword := "synthetic admin console password"
	ownerEmail := "owner-admin-console"
	adminEmail := "admin-admin-console"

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

	admin, err := service.Register(
		ctx, adminEmail, adminPassword, "Synthetic Admin", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	user, err := service.Register(
		ctx, "user-admin-console", "synthetic ordinary-user password", "Synthetic User", "",
	)
	if err != nil {
		t.Fatal(err)
	}

	ownerPair, err := service.Login(ctx, ownerEmail, ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerPrincipal, err := service.Authenticate(ctx, ownerPair.AccessToken)
	if err != nil || ownerPrincipal.UserID != owner.ID {
		t.Fatalf("Owner bearer session unavailable: principal=%+v err=%v", ownerPrincipal, err)
	}
	if _, err = service.BeginAdminLogin(ctx, user.ID, "synthetic ordinary-user password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("ordinary User was accepted for Console login: %v", err)
	}

	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, admin.ID, auth.RoleAdmin); err != nil {
		t.Fatalf("Owner could not promote Admin target: %v", err)
	}
	ownerCode := testTOTPCode(ownerSecret, currentStep)
	adminCode := testTOTPCode(adminSecret, currentStep)
	ownerStep, ownerCodeValid := auth.VerifyTOTP(ownerSecret, ownerCode, now)
	adminStep, adminCodeValid := auth.VerifyTOTP(adminSecret, adminCode, now)
	if !ownerCodeValid || !adminCodeValid || ownerStep != currentStep || adminStep != currentStep {
		t.Fatal("synthetic MFA vectors did not match the current enrollment step")
	}
	ciphertext, err := auth.EncryptMFASecret(key, admin.ID, adminSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(ciphertext)
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, 0, currentStep-3, admin.ID, ciphertext, currentStep, now,
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale Owner MFA approval was accepted: %v", err)
	}
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, 0, ownerStep, admin.ID, ciphertext, currentStep-3, now,
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale target MFA enrollment code was accepted: %v", err)
	}
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, 0, ownerStep, admin.ID, ciphertext, adminStep, now,
	); err != nil {
		t.Fatalf("Owner-approved Admin MFA enrollment failed: %v", err)
	}

	if _, err = service.BeginAdminLogin(ctx, adminEmail, "incorrect admin password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("incorrect Admin password was accepted: %v", err)
	}
	failedChallenge, err := service.BeginAdminLogin(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		if _, err = service.CompleteAdminLogin(ctx, failedChallenge.Token, "not-a-code"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("invalid MFA attempt %d was not rejected: %v", attempt+1, err)
		}
	}
	if _, err = service.CompleteAdminLogin(ctx, failedChallenge.Token, adminCode); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("MFA challenge accepted a code after five failures: %v", err)
	}

	challenge, err := service.BeginAdminLogin(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	nextStep := currentStep + 1
	nextCode := testTOTPCode(adminSecret, nextStep)
	login, err := service.CompleteAdminLogin(ctx, challenge.Token, nextCode)
	if err != nil {
		t.Fatalf("valid Admin TOTP did not create a Console session: %v", err)
	}
	principal, err := service.AuthenticateAdminSession(ctx, login.Token)
	if err != nil || principal.UserID != admin.ID {
		t.Fatalf("Admin session could not be authenticated: principal=%+v err=%v", principal, err)
	}
	access, err := service.AdminAccess(ctx, principal, "synthetic-instance")
	if err != nil || access.Role != auth.RoleAdmin || len(access.Capabilities) == 0 {
		t.Fatalf("Admin access hints were not returned: %+v err=%v", access, err)
	}
	wrongCSRF := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0x7b}, 32))
	if err = service.LogoutAdminSession(ctx, principal, wrongCSRF); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("Admin session accepted a mismatched CSRF token: %v", err)
	}

	pendingChallenge, err := service.BeginAdminLogin(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, admin.ID, auth.RoleUser); err != nil {
		t.Fatalf("Owner demotion failed: %v", err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, login.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("role change left Admin Cookie session valid: %v", err)
	}
	if _, err = service.CompleteAdminLogin(ctx, pendingChallenge.Token, nextCode); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("role change left an Admin MFA challenge valid: %v", err)
	}

	var sessionRevoked, challengeConsumed bool
	if err = pool.QueryRow(ctx, `
		SELECT revoked_at IS NOT NULL FROM admin_sessions WHERE session_hash=$1`,
		tokenDigest(login.Token),
	).Scan(&sessionRevoked); err != nil || !sessionRevoked {
		t.Fatalf("role change did not revoke the Admin Cookie session: revoked=%v err=%v", sessionRevoked, err)
	}
	if err = pool.QueryRow(ctx, `
		SELECT consumed_at IS NOT NULL FROM admin_mfa_challenges WHERE challenge_hash=$1`,
		tokenDigest(pendingChallenge.Token),
	).Scan(&challengeConsumed); err != nil || !challengeConsumed {
		t.Fatalf("role change did not consume the pending MFA challenge: consumed=%v err=%v", challengeConsumed, err)
	}
	if err = service.LogoutAdminSession(ctx, principal, login.CSRFToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked Admin session accepted logout: %v", err)
	}
}

func TestOwnerCanCompleteConsoleLoginWithSameAccountAndMFAIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x2a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x31}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	const ownerEmail = "synthetic-owner-console"
	const ownerPassword = "synthetic owner console password"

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
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
		MFAEncryptionKey: key,
	})
	defer service.Close()

	challenge, err := service.BeginAdminLogin(ctx, ownerEmail, ownerPassword)
	if err != nil {
		t.Fatalf("Owner with the Android account credentials could not start Console login: %v", err)
	}
	login, err := service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(ownerSecret, currentStep))
	if err != nil {
		t.Fatalf("Owner TOTP did not complete Console login: %v", err)
	}
	principal, err := service.AuthenticateAdminSession(ctx, login.Token)
	if err != nil || principal.UserID != owner.ID {
		t.Fatalf("Owner Console session unavailable: principal=%+v err=%v", principal, err)
	}
	access, err := service.AdminAccess(ctx, principal, "synthetic-instance")
	if err != nil || access.Role != auth.RoleOwner || len(access.Capabilities) == 0 {
		t.Fatalf("Owner Console access was not returned: %+v err=%v", access, err)
	}
	if err = service.LogoutAdminSession(ctx, principal, login.CSRFToken); err != nil {
		t.Fatalf("Owner Console logout failed: %v", err)
	}
}

func TestOwnerProvisionAdminWithMFAIsAtomicAndInvalidatesUserSessionsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	serviceNow := now
	key := bytes.Repeat([]byte{0x5c}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x63}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	adminSecret := bytes.Repeat([]byte{0x74}, auth.TOTPSecretSize)
	defer clear(adminSecret)
	ownerEmail := "owner-provision"
	adminEmail := "admin-provision"
	ownerPassword := "synthetic provision Owner password"
	adminPassword := "synthetic provision Admin password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(
		ctx, ownerEmail, ownerHash, "Provision Owner", ownerSecret, key, currentStep-1, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return serviceNow },
		MFAEncryptionKey: key,
	})
	defer service.Close()
	target, err := service.Register(ctx, adminEmail, adminPassword, "Provision Target", "")
	if err != nil {
		t.Fatal(err)
	}
	userToken, err := service.Login(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, userToken.AccessToken); err != nil {
		t.Fatalf("pre-provision User session unavailable: %v", err)
	}
	ciphertext, err := auth.EncryptMFASecret(key, target.ID, adminSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(ciphertext)

	if err = store.ProvisionAdminWithMFA(
		ctx, owner.ID, 0, currentStep+5, target.ID, ciphertext, currentStep, now,
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("out-of-window Owner TOTP step was accepted: %v", err)
	}
	if err = store.ProvisionAdminWithMFA(
		ctx, owner.ID, 0, currentStep, target.ID, ciphertext, currentStep+5, now,
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("out-of-window target TOTP step was accepted: %v", err)
	}
	var role string
	var revision int64
	if err = pool.QueryRow(ctx,
		"SELECT role, auth_revision FROM users WHERE id=$1::uuid", target.ID,
	).Scan(&role, &revision); err != nil || role != auth.RoleUser || revision != 0 {
		t.Fatalf("failed validation changed User: role=%q revision=%d err=%v", role, revision, err)
	}

	if err = store.ProvisionAdminWithMFA(
		ctx, owner.ID, 0, currentStep, target.ID, ciphertext, currentStep, now,
	); err != nil {
		t.Fatalf("Owner-approved atomic Admin provisioning failed: %v", err)
	}
	if err = pool.QueryRow(ctx,
		"SELECT role, auth_revision FROM users WHERE id=$1::uuid", target.ID,
	).Scan(&role, &revision); err != nil || role != auth.RoleAdmin || revision != 1 {
		t.Fatalf("Admin role/revision not committed: role=%q revision=%d err=%v", role, revision, err)
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("provisioned Admin MFA could not be decrypted: %v", err)
	}
	if _, err = service.Authenticate(ctx, userToken.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("pre-provision User access token survived promotion: %v", err)
	}
	if _, err = service.Refresh(ctx, userToken.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("pre-provision User refresh token survived promotion: %v", err)
	}

	challenge, err := service.BeginAdminLogin(ctx, adminEmail, adminPassword)
	if err != nil {
		t.Fatalf("provisioned Admin could not start Console login: %v", err)
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	adminCode := testTOTPCode(adminSecret, currentStep+1)
	if _, err = service.CompleteAdminLogin(ctx, challenge.Token, adminCode); err != nil {
		t.Fatalf("provisioned Admin MFA was not usable: %v", err)
	}

	ownerStep, _ := auth.VerifyTOTP(ownerSecret, testTOTPCode(ownerSecret, currentStep+1), serviceNow)
	if err = store.ProvisionAdminWithMFA(
		ctx, owner.ID, 0, ownerStep, target.ID, ciphertext, currentStep+1, serviceNow,
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("already-provisioned Admin was accepted again: %v", err)
	}
	var storedOwnerStep int64
	if err = pool.QueryRow(ctx,
		"SELECT last_used_step FROM user_mfa_credentials WHERE user_id=$1::uuid", owner.ID,
	).Scan(&storedOwnerStep); err != nil || storedOwnerStep != currentStep {
		t.Fatalf("Owner approval TOTP was not consumed: step=%d err=%v", storedOwnerStep, err)
	}
}

func testTOTPCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(counter[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 0x0f
	value := binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}

func tokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
