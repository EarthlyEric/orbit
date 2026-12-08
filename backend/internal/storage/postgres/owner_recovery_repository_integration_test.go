package postgres

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestOwnerHostRecoveryResetsPasswordAndMFAAndRevokesSessionsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x2c}, 32)
	defer clear(key)
	oldSecret := bytes.Repeat([]byte{0x41}, auth.TOTPSecretSize)
	defer clear(oldSecret)
	const ownerName = "synthetic-host-owner"
	const oldPassword = "synthetic owner old password"
	const newPassword = "synthetic owner new password"

	oldHash, err := auth.HashPassword(oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(ctx, ownerName, oldHash, "Synthetic Owner", oldSecret, key, currentStep-3, now)
	if err != nil {
		t.Fatal(err)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
		MFAEncryptionKey: key,
	})
	defer service.Close()
	member, err := service.Register(ctx, "synthetic-host-member", "synthetic member password", "Member", "")
	if err != nil {
		t.Fatal(err)
	}

	pair, err := service.Login(ctx, ownerName, oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	challenge, err := service.BeginAdminLogin(ctx, ownerName, oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	console, err := service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(oldSecret, currentStep-1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, console.Token); err != nil {
		t.Fatal(err)
	}

	// The CLI never resets anyone but the active Owner.
	passwordHash, err := auth.HashPassword(newPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"synthetic-host-member", "missing-account"} {
		if _, err = store.ResetOwnerPasswordFromHost(ctx, name, passwordHash, "orbitctl-test", now); !errors.Is(err, auth.ErrNotFound) {
			t.Fatalf("reset-password on %q: %v", name, err)
		}
	}
	if _, err = service.Login(ctx, "synthetic-host-member", "synthetic member password"); err != nil {
		t.Fatalf("refused reset changed the member password: %v", err)
	}

	resetID, err := store.ResetOwnerPasswordFromHost(ctx, ownerName, passwordHash, "orbitctl-reset-password", now)
	if err != nil || resetID != owner.ID {
		t.Fatalf("owner reset-password: id=%q err=%v", resetID, err)
	}
	if _, err = service.Authenticate(ctx, pair.AccessToken); !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("old access token after reset-password err=%v, want SESSION_REVOKED", err)
	}
	if recoveredAt, recoveredErr := store.RecoveredAt(ctx, owner.ID); recoveredErr != nil || recoveredAt == nil ||
		!recoveredAt.Equal(now.UTC()) {
		t.Fatalf("recovered_at after reset-password=%v err=%v", recoveredAt, recoveredErr)
	}
	if _, err = service.Refresh(ctx, pair.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("old refresh token survived reset-password: %v", err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, console.Token); err == nil {
		t.Fatal("old Console session survived reset-password")
	}
	if _, err = service.Login(ctx, ownerName, oldPassword); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old password survived reset-password: %v", err)
	}
	pair, err = service.Login(ctx, ownerName, newPassword)
	if err != nil {
		t.Fatalf("new password rejected: %v", err)
	}

	// MFA reset: a stale auth_revision (password changed after it was
	// checked) and a non-Owner target are refused without changes.
	credentials, err := store.FindCredentials(ctx, ownerName)
	if err != nil {
		t.Fatal(err)
	}
	newSecret := bytes.Repeat([]byte{0x52}, auth.TOTPSecretSize)
	defer clear(newSecret)
	ciphertext, err := auth.EncryptMFASecret(key, owner.ID, newSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ResetOwnerMFAFromHost(ctx, owner.ID, credentials.AuthRevision-1, ciphertext, currentStep-1, "orbitctl-stale", now); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale revision: %v", err)
	}
	memberCiphertext, err := auth.EncryptMFASecret(key, member.ID, newSecret)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ResetOwnerMFAFromHost(ctx, member.ID, 0, memberCiphertext, currentStep-1, "orbitctl-member", now); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("non-Owner MFA reset: %v", err)
	}
	if err = store.ResetOwnerMFAFromHost(ctx, owner.ID, credentials.AuthRevision, ciphertext, currentStep-1, "orbitctl-mfa-reset", now); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, pair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("access token survived MFA reset: %v", err)
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("re-enrolled credential not sealed with the server key: %v", err)
	}
	challenge, err = service.BeginAdminLogin(ctx, ownerName, newPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(oldSecret, currentStep)); err == nil {
		t.Fatal("old authenticator still completes Console login")
	}
	challenge, err = service.BeginAdminLogin(ctx, ownerName, newPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(newSecret, currentStep)); err != nil {
		t.Fatalf("new authenticator rejected: %v", err)
	}

	var passwordAudits, mfaAudits, otherAudits int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE action='auth.password_recovered' AND reason=$2 AND request_id='orbitctl-reset-password'),
		       count(*) FILTER (WHERE action='auth.mfa_reset' AND reason=$3 AND request_id='orbitctl-mfa-reset'),
		       count(*) FILTER (WHERE action NOT IN ('auth.password_recovered', 'auth.mfa_reset'))
		FROM admin_audit_events WHERE actor_user_id=$1::uuid AND target_id=$1::uuid`,
		owner.ID, auth.PasswordRecoveredByHostCLIReason, auth.OwnerMFAResetByHostCLIReason,
	).Scan(&passwordAudits, &mfaAudits, &otherAudits); err != nil {
		t.Fatal(err)
	}
	if passwordAudits != 1 || mfaAudits != 1 || otherAudits != 0 {
		t.Fatalf("audit rows: password=%d mfa=%d other=%d", passwordAudits, mfaAudits, otherAudits)
	}
	var leaked int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM admin_audit_events
		WHERE position($1 IN reason) > 0 OR position($2 IN reason) > 0`,
		newPassword, ownerName,
	).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("audit reason contains password or username: %d %v", leaked, err)
	}
}
