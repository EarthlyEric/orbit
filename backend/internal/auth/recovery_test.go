package auth

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"testing"
	"time"
)

type recoveryCode struct {
	userID string
	hash   []byte
	used   bool
}

// recoveryRepository adds an in-memory recovery-code store to memoryRepository.
type recoveryRepository struct {
	*memoryRepository
	codes       []*recoveryCode
	redeemCalls int
	audits      []string
}

func (r *recoveryRepository) GetCredentialsByID(_ context.Context, userID string) (Credentials, error) {
	credentials, ok := r.credentialsByID(userID)
	if !ok {
		return Credentials{}, ErrNotFound
	}
	return credentials, nil
}

func (r *recoveryRepository) ChangeUsername(context.Context, string, string, time.Time) (User, error) {
	return User{}, ErrNotFound
}

func (r *recoveryRepository) ReplaceRecoveryCodes(_ context.Context, userID string, hashes [][]byte, requestID string, _ time.Time) error {
	kept := r.codes[:0]
	for _, code := range r.codes {
		if code.userID != userID || code.used {
			kept = append(kept, code)
		}
	}
	r.codes = kept
	for _, hash := range hashes {
		r.codes = append(r.codes, &recoveryCode{userID: userID, hash: hash})
	}
	if requestID != "" {
		r.audits = append(r.audits, "auth.recovery_codes.regenerated")
	}
	return nil
}

func (r *recoveryRepository) CountRecoveryCodes(_ context.Context, userID string) (int, error) {
	count := 0
	for _, code := range r.codes {
		if code.userID == userID && !code.used {
			count++
		}
	}
	return count, nil
}

func (r *recoveryRepository) FindRecoveryCode(_ context.Context, username string, codeHash []byte) (string, error) {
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

func (r *recoveryRepository) RedeemRecoveryCode(_ context.Context, userID string, codeHash []byte, passwordHash, _ string, now time.Time) error {
	r.redeemCalls++
	for _, code := range r.codes {
		if code.userID == userID && !code.used && bytes.Equal(code.hash, codeHash) {
			code.used = true
			for username, credentials := range r.users {
				if credentials.ID == userID {
					credentials.PasswordHash = passwordHash
					credentials.AuthRevision++
					r.users[username] = credentials
				}
			}
			for _, session := range r.sessions {
				if session.userID == userID {
					session.revokedAt = now
					session.accessExpiresAt = now
				}
			}
			r.audits = append(r.audits, "auth.password_recovered")
			return nil
		}
	}
	return ErrNotFound
}

func newRecoveryService(t *testing.T) (*Service, *recoveryRepository, User, []string) {
	t.Helper()
	repository := &recoveryRepository{memoryRepository: newMemoryRepository()}
	service := NewService(repository, ServiceConfig{RegistrationMode: RegistrationOpen})
	t.Cleanup(service.Close)
	user, err := service.Register(context.Background(), "person", "long synthetic password", "Person", "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := service.IssueInitialRecoveryCodes(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return service, repository, user, codes
}

var displayedCode = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$`)

func TestRecoveryCodesAreUniqueCrockfordAndStoredAsDigests(t *testing.T) {
	codes, hashes, err := NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != RecoveryCodeCount || len(hashes) != RecoveryCodeCount {
		t.Fatalf("got %d codes, %d hashes", len(codes), len(hashes))
	}
	seen := map[string]bool{}
	for i, code := range codes {
		if !displayedCode.MatchString(code) || seen[code] {
			t.Fatalf("bad or duplicate code %q", code)
		}
		seen[code] = true
		normalized, ok := NormalizeRecoveryCode(code)
		if !ok || !bytes.Equal(recoveryCodeHash(normalized), hashes[i]) || bytes.Contains(hashes[i], []byte(normalized)) {
			t.Fatalf("hash %d is not SHA-256 of the normalized code", i)
		}
	}
}

func TestNormalizeRecoveryCodeAcceptsLookAlikesAndRejectsGarbage(t *testing.T) {
	cases := map[string]string{
		"abcd-efgh-jkmn-pqrs": "ABCDEFGHJKMNPQRS",
		"ABCD EFGH JKMN PQRS": "ABCDEFGHJKMNPQRS",
		"oooo-iiii-llll-0000": "0000111111110000",
	}
	for input, want := range cases {
		if got, ok := NormalizeRecoveryCode(input); !ok || got != want {
			t.Fatalf("%q: got %q ok=%v, want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{"", "ABCD-EFGH-JKMN-PQR", "ABCD-EFGH-JKMN-PQRSU", "UUUU-UUUU-UUUU-UUUU", "ABCD_EFGH_JKMN_PQRS", "ÄBCD-EFGH-JKMN-PQRS"} {
		if _, ok := NormalizeRecoveryCode(input); ok {
			t.Fatalf("%q accepted", input)
		}
	}
}

func TestRecoverWithCodeResetsPasswordRevokesSessionsAndCodeIsSingleUse(t *testing.T) {
	service, repository, user, codes := newRecoveryService(t)
	ctx := context.Background()
	pair, err := service.Login(ctx, "person", "long synthetic password")
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := service.Profile(ctx, principal)
	if err != nil || profile.RecoveryCodesRemaining == nil || *profile.RecoveryCodesRemaining != RecoveryCodeCount {
		t.Fatalf("remaining=%v err=%v", profile.RecoveryCodesRemaining, err)
	}

	if err = service.RecoverWithCode(ctx, "PERSON", codes[3], "a new long synthetic password", "req-1"); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, pair.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old access token still valid: %v", err)
	}
	if _, err = service.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("old refresh token still valid: %v", err)
	}
	if _, err = service.Login(ctx, "person", "long synthetic password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("old password still works: %v", err)
	}
	if _, err = service.Login(ctx, "person", "a new long synthetic password"); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}
	if remaining, _ := repository.CountRecoveryCodes(ctx, user.ID); remaining != RecoveryCodeCount-1 {
		t.Fatalf("remaining after use = %d", remaining)
	}
	if err = service.RecoverWithCode(ctx, "person", codes[3], "yet another long password", "req-2"); !errors.Is(err, ErrRecoveryFailed) {
		t.Fatalf("reused code: got %v, want ErrRecoveryFailed", err)
	}
	if len(repository.audits) != 1 || repository.audits[0] != "auth.password_recovered" {
		t.Fatalf("audits = %v", repository.audits)
	}
}

func TestRecoverWithCodeFailuresAreIndistinguishableAndCheckedBeforeHashing(t *testing.T) {
	service, repository, _, codes := newRecoveryService(t)
	ctx := context.Background()
	other, err := service.Register(ctx, "other", "long synthetic password", "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	otherCodes, err := service.IssueInitialRecoveryCodes(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	credentials := repository.users["other"]
	credentials.Status = "suspended"
	repository.users["other"] = credentials

	// Holding every registration slot proves no Argon2 hash is attempted:
	// a hashing path would return ErrRateLimited instead.
	for i := 0; i < cap(service.registrationSlots); i++ {
		service.registrationSlots <- struct{}{}
	}
	attempts := []struct{ username, code string }{
		{"nobody", codes[0]},              // unknown username
		{"person", otherCodes[0]},         // another account's code
		{"other", otherCodes[0]},          // suspended account
		{"person", "0000-0000-0000-0000"}, // wrong code
		{"person", "not a code"},          // malformed code
	}
	for _, attempt := range attempts {
		if err = service.RecoverWithCode(ctx, attempt.username, attempt.code, "a new long synthetic password", "req"); !errors.Is(err, ErrRecoveryFailed) {
			t.Fatalf("%s/%s: got %v, want ErrRecoveryFailed", attempt.username, attempt.code, err)
		}
	}
	if repository.redeemCalls != 0 {
		t.Fatalf("redeem reached %d times for invalid codes", repository.redeemCalls)
	}
	// A valid code with every slot busy is limited, not consumed.
	if err = service.RecoverWithCode(ctx, "person", codes[0], "a new long synthetic password", "req"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("saturated slots: got %v", err)
	}
	if remaining, _ := repository.CountRecoveryCodes(ctx, repository.users["person"].ID); remaining != RecoveryCodeCount {
		t.Fatalf("code consumed while rate limited, remaining=%d", remaining)
	}
	for i := 0; i < cap(service.registrationSlots); i++ {
		<-service.registrationSlots
	}
	if err = service.RecoverWithCode(ctx, "person", codes[0], "short", "req"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("weak new password: got %v, want ErrInvalidInput", err)
	}
}

func TestRecoverWithCodeIsLimitedPerUsername(t *testing.T) {
	service, _, _, codes := newRecoveryService(t)
	ctx := context.Background()
	for i := 0; i < defaultLoginAttempts; i++ {
		if err := service.RecoverWithCode(ctx, "person", "0000-0000-0000-0000", "a new long synthetic password", "req"); !errors.Is(err, ErrRecoveryFailed) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if err := service.RecoverWithCode(ctx, "person", codes[0], "a new long synthetic password", "req"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("after %d failures: got %v, want ErrRateLimited", defaultLoginAttempts, err)
	}
}

func TestRegenerateRecoveryCodesNeedsPasswordAndReplacesUnusedCodes(t *testing.T) {
	service, repository, user, codes := newRecoveryService(t)
	ctx := context.Background()
	pair, err := service.Login(ctx, "person", "long synthetic password")
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.RegenerateRecoveryCodes(ctx, Principal{}, "long synthetic password", "req"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("no session: %v", err)
	}
	if _, err = service.RegenerateRecoveryCodes(ctx, principal, "wrong password", "req"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if len(repository.audits) != 0 {
		t.Fatalf("rejected regeneration audited: %v", repository.audits)
	}
	fresh, err := service.RegenerateRecoveryCodes(ctx, principal, "long synthetic password", "req")
	if err != nil || len(fresh) != RecoveryCodeCount {
		t.Fatalf("regenerate: %d codes, err=%v", len(fresh), err)
	}
	if remaining, _ := repository.CountRecoveryCodes(ctx, user.ID); remaining != RecoveryCodeCount {
		t.Fatalf("remaining=%d", remaining)
	}
	if err = service.RecoverWithCode(ctx, "person", codes[0], "a new long synthetic password", "req"); !errors.Is(err, ErrRecoveryFailed) {
		t.Fatalf("old batch still valid: %v", err)
	}
	if len(repository.audits) != 1 || repository.audits[0] != "auth.recovery_codes.regenerated" {
		t.Fatalf("audits=%v", repository.audits)
	}
}
