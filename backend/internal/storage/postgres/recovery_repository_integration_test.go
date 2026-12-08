package postgres

import (
	"crypto/sha256"
	"errors"
	"sync"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/recoveryguard"
)

func TestRecoveryCodesIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
	})
	password := "synthetic recovery password"
	user, err := service.Register(ctx, "recovery-user", password, "Recovery User", "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := service.IssueInitialRecoveryCodes(ctx, user.ID)
	if err != nil || len(codes) != auth.RecoveryCodeCount {
		t.Fatalf("initial codes: %d %v", len(codes), err)
	}
	// Only 32-byte digests are stored; no plaintext code appears anywhere.
	var stored, plaintextHits int
	if err = pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE position(convert_to($2, 'UTF8') IN code_hash) > 0)
		FROM account_recovery_codes WHERE user_id=$1::uuid AND octet_length(code_hash)=32`,
		user.ID, codes[0][0:4]+codes[0][5:9]+codes[0][10:14]+codes[0][15:19],
	).Scan(&stored, &plaintextHits); err != nil || stored != auth.RecoveryCodeCount || plaintextHits != 0 {
		t.Fatalf("stored=%d plaintextHits=%d err=%v", stored, plaintextHits, err)
	}

	other, err := service.Register(ctx, "recovery-other", password, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	otherCodes, err := service.IssueInitialRecoveryCodes(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}

	pair, err := service.Login(ctx, "recovery-user", password)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := service.Profile(ctx, principal)
	if err != nil || profile.RecoveryCodesRemaining == nil || *profile.RecoveryCodesRemaining != auth.RecoveryCodeCount {
		t.Fatalf("profile remaining: %+v %v", profile.RecoveryCodesRemaining, err)
	}

	// Another account's code never works for this username.
	if err = service.RecoverWithCode(ctx, "recovery-user", otherCodes[0], "a brand new password", "req-cross"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("cross-account code: %v", err)
	}

	if err = service.RecoverWithCode(ctx, "recovery-user", codes[1], "a brand new password", "req-recover"); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, pair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("old access token survived recovery: %v", err)
	}
	if _, err = service.Refresh(ctx, pair.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("old refresh token survived recovery: %v", err)
	}
	if _, err = service.Login(ctx, "recovery-user", password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old password survived recovery: %v", err)
	}
	if err = service.RecoverWithCode(ctx, "recovery-user", codes[1], "another new password", "req-reuse"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("used code accepted again: %v", err)
	}
	var auditCount int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM admin_audit_events
		WHERE action='auth.password_recovered' AND actor_user_id=$1::uuid AND target_id=$1::uuid
		  AND request_id='req-recover' AND reason=$2`,
		user.ID, auth.PasswordRecoveredReason,
	).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("recovery audit count=%d err=%v", auditCount, err)
	}

	// Suspended accounts fail with the same error and keep their code.
	if _, err = pool.Exec(ctx, "UPDATE users SET status='suspended' WHERE id=$1::uuid", other.ID); err != nil {
		t.Fatal(err)
	}
	if err = service.RecoverWithCode(ctx, "recovery-other", otherCodes[0], "a brand new password", "req-suspended"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("suspended account: %v", err)
	}
	if remaining, _ := store.CountRecoveryCodes(ctx, other.ID); remaining != auth.RecoveryCodeCount {
		t.Fatalf("suspended account code consumed, remaining=%d", remaining)
	}

	// Regeneration is blocked for 24 h after a recovery (ADR 0030 §5)…
	pair, err = service.Login(ctx, "recovery-user", "a brand new password")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RegenerateRecoveryCodes(ctx, principal, "a brand new password", "req-cooldown"); !errors.Is(err, recoveryguard.ErrCooldown) {
		t.Fatalf("regenerate during cooldown: %v", err)
	}
	// …then needs the password, replaces unused codes and is audited.
	now = now.Add(recoveryguard.Cooldown + time.Second)
	pair, err = service.Login(ctx, "recovery-user", "a brand new password")
	if err != nil {
		t.Fatal(err)
	}
	principal, err = service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RegenerateRecoveryCodes(ctx, principal, "wrong password value", "req-bad"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("regenerate with wrong password: %v", err)
	}
	fresh, err := service.RegenerateRecoveryCodes(ctx, principal, "a brand new password", "req-regen")
	if err != nil || len(fresh) != auth.RecoveryCodeCount {
		t.Fatalf("regenerate: %d %v", len(fresh), err)
	}
	if err = service.RecoverWithCode(ctx, "recovery-user", codes[2], "third new password", "req-old"); !errors.Is(err, auth.ErrRecoveryFailed) {
		t.Fatalf("old batch survived regeneration: %v", err)
	}
	var unused, used int
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE used_at IS NULL), count(*) FILTER (WHERE used_at IS NOT NULL)
		FROM account_recovery_codes WHERE user_id=$1::uuid`, user.ID,
	).Scan(&unused, &used); err != nil || unused != auth.RecoveryCodeCount || used != 1 {
		t.Fatalf("after regenerate unused=%d used=%d err=%v", unused, used, err)
	}
	if err = pool.QueryRow(ctx, `
		SELECT count(*) FROM admin_audit_events
		WHERE action='auth.recovery_codes.regenerated' AND actor_user_id=$1::uuid AND request_id='req-regen'`,
		user.ID,
	).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("regenerate audit count=%d err=%v", auditCount, err)
	}
}

func TestRecoveryCodeConcurrentRedeemIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	user, err := service.Register(ctx, "race-user", "synthetic recovery password", "Race", "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := service.IssueInitialRecoveryCodes(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	normalized, _ := auth.NormalizeRecoveryCode(codes[0])
	digest := sha256Digest(normalized)
	now := time.Now().UTC()

	var wg sync.WaitGroup
	results := make(chan error, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- store.RedeemRecoveryCode(ctx, user.ID, digest, "argon-placeholder-"+string(rune('a'+i)), "req-race", now)
		}()
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, auth.ErrNotFound):
		default:
			t.Fatalf("unexpected redeem error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("one code redeemed %d times", succeeded)
	}
}

func sha256Digest(value string) []byte {
	digest := sha256.Sum256([]byte(value))
	return digest[:]
}
