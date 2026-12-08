package auth

import (
	"bytes"
	"encoding/base32"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTOTPMatchesRFC6238SixDigitVectorAndWindow(t *testing.T) {
	secret := []byte("12345678901234567890")
	step, ok := VerifyTOTP(secret, "287082", time.Unix(59, 0))
	if !ok || step != 1 {
		t.Fatalf("RFC 6238 vector mismatch: step=%d ok=%v", step, ok)
	}
	if !TOTPStepWithinWindow(1, time.Unix(59, 0)) ||
		TOTPStepWithinWindow(0, time.Unix(90, 0)) {
		t.Fatal("TOTP step freshness window mismatch")
	}
	if _, ok = VerifyTOTP(secret, "287083", time.Unix(59, 0)); ok {
		t.Fatal("invalid TOTP was accepted")
	}
	previousStepCode := totpCode(secret, 1)
	if matched, accepted := VerifyTOTP(secret, previousStepCode, time.Unix(60, 0)); !accepted || matched != 1 {
		t.Fatal("one-step clock drift was not accepted")
	}
	if _, ok = VerifyTOTP(secret, "28x082", time.Unix(59, 0)); ok {
		t.Fatal("non-digit TOTP was accepted")
	}
	if _, ok = VerifyTOTP(secret, "287082", time.Unix(-1, 0)); ok {
		t.Fatal("pre-epoch TOTP was accepted")
	}
}

func TestTOTPSecretAndProvisioningURI(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(secret)
	if len(secret) != TOTPSecretSize {
		t.Fatalf("secret length=%d", len(secret))
	}
	uri, err := TOTPProvisioningURI("Owner.Test", secret)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "otpauth" || parsed.Host != "totp" {
		t.Fatalf("invalid TOTP URI: %v", err)
	}
	label, err := url.PathUnescape(strings.TrimPrefix(parsed.EscapedPath(), "/"))
	if err != nil || label != "Orbit:owner.test" {
		t.Fatalf("TOTP URI label mismatch: %q err=%v", label, err)
	}
	if !strings.Contains(uri, "algorithm=SHA1") ||
		!strings.Contains(uri, "digits=6") ||
		!strings.Contains(uri, "period=30") {
		t.Fatalf("unexpected TOTP URI: %s", uri)
	}
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	if !strings.Contains(uri, "secret="+encoded) {
		t.Fatal("provisioning URI does not contain generated secret")
	}
}

func TestMFASecretEncryptionIsBoundToUserAndAuthenticated(t *testing.T) {
	key := bytes.Repeat([]byte{0x5a}, 32)
	secret := bytes.Repeat([]byte{0x31}, TOTPSecretSize)
	ciphertext, err := EncryptMFASecret(key, "owner-1", secret)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, secret) || len(ciphertext) != 48 {
		t.Fatal("MFA secret is not stored as authenticated ciphertext")
	}
	decrypted, err := DecryptMFASecret(key, "owner-1", ciphertext)
	if err != nil || !bytes.Equal(decrypted, secret) {
		t.Fatalf("MFA secret round-trip failed: %v", err)
	}
	clear(decrypted)
	if _, err = DecryptMFASecret(key, "owner-2", ciphertext); err == nil {
		t.Fatal("ciphertext was accepted for a different user")
	}
	otherKey := bytes.Repeat([]byte{0x6b}, 32)
	if _, err = DecryptMFASecret(otherKey, "owner-1", ciphertext); err == nil {
		t.Fatal("ciphertext was accepted with a different key")
	}
	ciphertext[len(ciphertext)-1] ^= 1
	if _, err = DecryptMFASecret(key, "owner-1", ciphertext); err == nil {
		t.Fatal("tampered MFA ciphertext was accepted")
	}
}
