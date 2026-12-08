package auth

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

type resetCode struct {
	userID string
	hash   []byte
	used   bool
}

// resetRepository adds an in-memory administrator reset-code store. Role and
// MFA authorization belong to the Postgres repository and are covered by the
// integration test; this fake only records what the service passes on.
type resetRepository struct {
	*memoryRepository
	codes       []*resetCode
	issueCalls  int
	revokeCalls int
	findCalls   int
	redeemCalls int
	lastExpiry  time.Time
}

func (r *resetRepository) IssuePasswordResetCode(
	_ context.Context, _ AdminMutationPrincipal, targetID string, codeHash []byte, _, _ string, _, expiresAt time.Time,
) error {
	r.issueCalls++
	r.lastExpiry = expiresAt
	r.codes = append(r.codes, &resetCode{userID: targetID, hash: codeHash})
	return nil
}

func (r *resetRepository) RevokePasswordResetCode(context.Context, AdminMutationPrincipal, string, string, time.Time) error {
	r.revokeCalls++
	return nil
}

func (r *resetRepository) FindPasswordResetCode(_ context.Context, username string, codeHash []byte, _ time.Time) (string, error) {
	r.findCalls++
	credentials, ok := r.users[username]
	if !ok || credentials.Status != "active" {
		return "", ErrNotFound
	}
	for _, code := range r.codes {
		if code.userID == credentials.ID && !code.used && bytes.Equal(code.hash, codeHash) {
			return code.userID, nil
		}
	}
	return "", ErrNotFound
}

func (r *resetRepository) RedeemPasswordResetCode(_ context.Context, userID string, codeHash []byte, passwordHash, _ string, _ time.Time) error {
	r.redeemCalls++
	for _, code := range r.codes {
		if code.userID == userID && !code.used && bytes.Equal(code.hash, codeHash) {
			code.used = true
			for username, credentials := range r.users {
				if credentials.ID == userID {
					credentials.PasswordHash = passwordHash
					r.users[username] = credentials
				}
			}
			return nil
		}
	}
	return ErrNotFound
}

const (
	testActorID    = "11111111-1111-4111-8111-111111111111"
	testInstanceID = "22222222-2222-4222-8222-222222222222"
)

func newResetService(t *testing.T) (*Service, *resetRepository, User) {
	t.Helper()
	repository := &resetRepository{memoryRepository: newMemoryRepository()}
	service := NewService(repository, ServiceConfig{RegistrationMode: RegistrationOpen})
	t.Cleanup(service.Close)
	user, err := service.Register(context.Background(), "reset-person", "long synthetic password", "Person", "")
	if err != nil {
		t.Fatal(err)
	}
	// Admin endpoints take canonical UUIDs; the shared fake uses "user-N".
	credentials := repository.users["reset-person"]
	credentials.ID = "44444444-4444-4444-8444-444444444444"
	repository.users["reset-person"] = credentials
	user.ID = credentials.ID
	return service, repository, user
}

func consoleActor() AdminMutationPrincipal {
	return AdminMutationPrincipal{
		SessionID: "33333333-3333-4333-8333-333333333333", UserID: testActorID, InstanceID: testInstanceID,
	}
}

func TestCanIssuePasswordResetMatrix(t *testing.T) {
	cases := []struct {
		actor, target string
		want          bool
	}{
		{RoleOwner, RoleAdmin, true},
		{RoleOwner, RoleUser, true},
		{RoleOwner, RoleOwner, false},
		{RoleAdmin, RoleUser, true},
		{RoleAdmin, RoleAdmin, false},
		{RoleAdmin, RoleOwner, false},
		{RoleUser, RoleUser, false},
		{"", RoleUser, false},
	}
	for _, tc := range cases {
		if got := CanIssuePasswordReset(tc.actor, tc.target); got != tc.want {
			t.Fatalf("%s → %s = %v, want %v", tc.actor, tc.target, got, tc.want)
		}
	}
	if HasCapability(RoleUser, CapabilityAdminUsersPasswordReset) ||
		!HasCapability(RoleOwner, CapabilityAdminUsersPasswordReset) ||
		!HasCapability(RoleAdmin, CapabilityAdminUsersPasswordReset) {
		t.Fatal("admin.users.password_reset must be Owner/Admin only")
	}
}

func TestIssuePasswordResetCodeValidatesBeforeTheRepository(t *testing.T) {
	service, repository, user := newResetService(t)
	ctx := context.Background()
	actor := consoleActor()
	reason := "User lost every credential"
	invalid := []struct {
		name      string
		principal AdminMutationPrincipal
		target    string
		reason    string
		requestID string
		want      error
	}{
		{"self", AdminMutationPrincipal{SessionID: actor.SessionID, UserID: user.ID, InstanceID: testInstanceID}, user.ID, reason, "req-1", ErrForbidden},
		{"short reason", actor, user.ID, "x", "req-2", ErrInvalidInput},
		{"control reason", actor, user.ID, "bad\u0007reason", "req-3", ErrInvalidInput},
		{"bad target", actor, "not-a-uuid", reason, "req-4", ErrInvalidInput},
		{"no session", AdminMutationPrincipal{UserID: testActorID}, user.ID, reason, "req-5", ErrInvalidInput},
		{"no request id", actor, user.ID, reason, "", ErrInvalidInput},
	}
	for _, tc := range invalid {
		if _, err := service.IssuePasswordResetCode(ctx, tc.principal, tc.target, tc.reason, tc.requestID); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err=%v, want %v", tc.name, err, tc.want)
		}
	}
	if repository.issueCalls != 0 {
		t.Fatalf("repository called %d times for invalid input", repository.issueCalls)
	}
	if err := service.RevokePasswordResetCode(ctx,
		AdminMutationPrincipal{SessionID: actor.SessionID, UserID: user.ID, InstanceID: testInstanceID},
		user.ID, "req-6"); !errors.Is(err, ErrForbidden) || repository.revokeCalls != 0 {
		t.Fatalf("self revoke err=%v calls=%d", err, repository.revokeCalls)
	}

	before := service.now().UTC()
	code, err := service.IssuePasswordResetCode(ctx, actor, user.ID, "  "+reason+"  ", "req-ok")
	if err != nil || !displayedCode.MatchString(code.Code) {
		t.Fatalf("issue = %+v, %v", code, err)
	}
	if code.ExpiresAt.Sub(before) < PasswordResetCodeTTL || code.ExpiresAt.Sub(before) > PasswordResetCodeTTL+time.Minute ||
		!repository.lastExpiry.Equal(code.ExpiresAt) {
		t.Fatalf("expiry %v is not 30 minutes after %v", code.ExpiresAt, before)
	}
	normalized, _ := NormalizeRecoveryCode(code.Code)
	if !bytes.Equal(repository.codes[0].hash, recoveryCodeHash(normalized)) {
		t.Fatal("repository did not receive the SHA-256 digest of the normalized code")
	}
}

func TestResetPasswordWithAdminCodeChecksCodeBeforeHashingAndIsGeneric(t *testing.T) {
	service, repository, user := newResetService(t)
	ctx := context.Background()
	code, err := service.IssuePasswordResetCode(ctx, consoleActor(), user.ID, "User lost every credential", "req-issue")
	if err != nil {
		t.Fatal(err)
	}
	newPassword := "replacement synthetic password"
	if err = service.ResetPasswordWithAdminCode(ctx, "reset-person", code.Code, "short", "req"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("weak password err=%v", err)
	}
	// Occupy every unauthenticated Argon2 slot: a wrong code must still fail
	// with RECOVERY_FAILED, proving the code is checked before hashing.
	for i := 0; i < cap(service.registrationSlots); i++ {
		service.registrationSlots <- struct{}{}
	}
	for _, attempt := range []struct{ username, code string }{
		{"reset-person", "0000-0000-0000-0000"},
		{"nobody-at-all", code.Code},
		{"reset-person", "not a code"},
		{"!!", code.Code},
	} {
		if err = service.ResetPasswordWithAdminCode(ctx, attempt.username, attempt.code, newPassword, "req"); !errors.Is(err, ErrRecoveryFailed) {
			t.Fatalf("%+v: err=%v, want ErrRecoveryFailed", attempt, err)
		}
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "reset-person", code.Code, newPassword, "req"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("valid code without a free Argon2 slot err=%v, want ErrRateLimited", err)
	}
	for i := 0; i < cap(service.registrationSlots); i++ {
		<-service.registrationSlots
	}
	if repository.redeemCalls != 0 {
		t.Fatal("redeem reached the repository before a password hash existed")
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "Reset-Person", code.Code, newPassword, "req"); err != nil {
		t.Fatalf("redeem err=%v", err)
	}
	if err = service.ResetPasswordWithAdminCode(ctx, "reset-person", code.Code, newPassword, "req"); !errors.Is(err, ErrRecoveryFailed) {
		t.Fatalf("second use err=%v", err)
	}
	if _, err = service.Login(ctx, "reset-person", newPassword); err != nil {
		t.Fatalf("login with the new password: %v", err)
	}
}

func TestResetPasswordWithAdminCodeSharesTheRecoveryLimiter(t *testing.T) {
	service, repository, user := newResetService(t)
	ctx := context.Background()
	code, err := service.IssuePasswordResetCode(ctx, consoleActor(), user.ID, "User lost every credential", "req-issue")
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		_ = service.ResetPasswordWithAdminCode(ctx, "reset-person", "0000-0000-0000-0000", "replacement synthetic password", "req")
	}
	findCalls := repository.findCalls
	if err = service.ResetPasswordWithAdminCode(ctx, "reset-person", code.Code, "replacement synthetic password", "req"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("after 5 failures err=%v, want ErrRateLimited", err)
	}
	if repository.findCalls != findCalls {
		t.Fatal("limited attempt still queried the repository")
	}
	// The recovery-code path (RecoverWithCode) uses the same bucket key.
	if service.limiter.allow("recover:reset-person") {
		t.Fatal("admin-code failures did not consume the shared recovery bucket")
	}
}
