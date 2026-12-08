package bootstrap

import (
	"context"
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP requires HMAC-SHA1.
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

type fakeOwnerRepository struct {
	initialized bool
	user        auth.User
	secret      []byte
}

func (f *fakeOwnerRepository) OwnerInitialized(context.Context) (bool, error) {
	return f.initialized, nil
}

func (f *fakeOwnerRepository) InitializeOwner(
	_ context.Context,
	email, _passwordHash, displayName string, secret, _key []byte, _step int64, now time.Time,
) (auth.User, error) {
	if f.initialized {
		return auth.User{}, auth.ErrOwnerAlreadyInitialized
	}
	f.initialized = true
	f.secret = append([]byte(nil), secret...)
	f.user = auth.User{ID: "00000000-0000-0000-0000-000000000001", DisplayName: displayName, Role: auth.RoleOwner, Status: "active", CreatedAt: now}
	if email == "" {
		return auth.User{}, auth.ErrInvalidInput
	}
	return f.user, nil
}

func TestBootstrapCreatesOwnerOnlyAfterValidTOTP(t *testing.T) {
	repository := &fakeOwnerRepository{}
	service := NewService(repository, make([]byte, 32), "bootstrap-token")
	defer service.Close()
	service.now = func() time.Time { return time.Unix(1_800_000_000, 0).UTC() }

	challenge, err := service.CreateChallenge(context.Background(), "bootstrap-token", ChallengeInput{
		Username: "synthetic-owner", DisplayName: "Synthetic Owner",
		Password: "a sufficiently long password", PasswordConfirmation: "a sufficiently long password",
	})
	if err != nil {
		t.Fatalf("CreateChallenge() error = %v", err)
	}
	parsed, err := url.Parse(challenge.ProvisioningURI)
	if err != nil {
		t.Fatalf("Parse provisioning URI: %v", err)
	}
	rawSecret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(parsed.Query().Get("secret"))
	if err != nil {
		t.Fatalf("decode TOTP secret: %v", err)
	}
	codeStep, ok := auth.VerifyTOTP(rawSecret, "000000", service.now())
	if ok || codeStep != 0 {
		t.Fatal("synthetic invalid code unexpectedly verified")
	}
	if err = service.Complete(context.Background(), "bootstrap-token", challenge.Token, "000000"); err == nil {
		t.Fatal("invalid code completed bootstrap")
	}
	code := totpCodeForTest(rawSecret, service.now())
	if err = service.Complete(context.Background(), "bootstrap-token", challenge.Token, code); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if !repository.initialized || repository.user.Role != auth.RoleOwner {
		t.Fatalf("owner was not initialized: %+v", repository.user)
	}
	if len(repository.secret) != auth.TOTPSecretSize {
		t.Fatalf("stored TOTP secret length = %d", len(repository.secret))
	}
	if err = service.Complete(context.Background(), "bootstrap-token", challenge.Token, code); err == nil {
		t.Fatal("challenge replay succeeded")
	}
}

func TestBootstrapRejectsInvalidTokenAndExactInput(t *testing.T) {
	service := NewService(&fakeOwnerRepository{}, make([]byte, 32), "expected")
	defer service.Close()
	_, err := service.CreateChallenge(context.Background(), "wrong", ChallengeInput{})
	if err != ErrInvalidToken {
		t.Fatalf("invalid token error = %v, want %v", err, ErrInvalidToken)
	}
	_, err = service.CreateChallenge(context.Background(), "expected", ChallengeInput{
		Username: "synthetic-owner", DisplayName: "Owner",
		Password: "short", PasswordConfirmation: "short",
	})
	if err != ErrInvalidInput {
		t.Fatalf("invalid input error = %v, want %v", err, ErrInvalidInput)
	}
}

func TestBootstrapStatusChangesAfterOwnerInitialization(t *testing.T) {
	repository := &fakeOwnerRepository{initialized: true}
	service := NewService(repository, make([]byte, 32), "token")
	defer service.Close()
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if status.State != StateInitialized {
		t.Fatalf("status = %q, want %q", status.State, StateInitialized)
	}
}

func totpCodeForTest(secret []byte, now time.Time) string {
	step := now.Unix() / 30
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret) // #nosec G401 -- RFC 6238.
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", value%1_000_000)
}
