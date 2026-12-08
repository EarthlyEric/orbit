package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP requires HMAC-SHA1.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

const (
	TOTPSecretSize = 20
	TOTPPeriod     = 30 * time.Second
	totpDigits     = 6
)

var mfaSecretAADPrefix = []byte("orbit:mfa:totp:v1:")

func GenerateTOTPSecret() ([]byte, error) {
	secret := make([]byte, TOTPSecretSize)
	if _, err := rand.Read(secret); err != nil {
		clear(secret)
		return nil, errors.New("MFA secret unavailable")
	}
	return secret, nil
}

// TOTPProvisioningURI labels the authenticator entry with the username
// (ADR 0030); a legacy email label is still accepted for migrated callers.
func TOTPProvisioningURI(account string, secret []byte) (string, error) {
	label, err := normalizeLoginIdentifier(account)
	if err != nil || len(secret) != TOTPSecretSize {
		return "", ErrInvalidInput
	}
	encodedSecret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	values := url.Values{}
	values.Set("secret", encodedSecret)
	values.Set("issuer", "Orbit")
	values.Set("algorithm", "SHA1")
	values.Set("digits", strconv.Itoa(totpDigits))
	values.Set("period", strconv.Itoa(int(TOTPPeriod/time.Second)))
	return "otpauth://totp/" + url.PathEscape("Orbit:"+label) + "?" + values.Encode(), nil
}

// VerifyTOTP accepts the current step and one adjacent step to tolerate small
// clock drift. It returns the matching step so callers can persist a replay
// barrier before granting MFA-backed access.
func VerifyTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	if len(secret) != TOTPSecretSize || len(code) != totpDigits || now.Unix() < 0 {
		return 0, false
	}
	for _, character := range code {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	current := now.Unix() / int64(TOTPPeriod/time.Second)
	for _, offset := range [...]int64{0, -1, 1} {
		step := current + offset
		if step < 0 {
			continue
		}
		expected := totpCode(secret, step)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func TOTPStepWithinWindow(step int64, now time.Time) bool {
	if step < 0 || now.Unix() < 0 {
		return false
	}
	current := now.Unix() / int64(TOTPPeriod/time.Second)
	return step >= current-1 && step <= current+1
}

func EncryptMFASecret(key []byte, userID string, secret []byte) ([]byte, error) {
	if len(key) != 32 || userID == "" || len(secret) != TOTPSecretSize {
		return nil, errors.New("MFA encryption unavailable")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("MFA encryption unavailable")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("MFA encryption unavailable")
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		clear(nonce)
		return nil, errors.New("MFA encryption unavailable")
	}
	aad := append(append([]byte(nil), mfaSecretAADPrefix...), userID...)
	ciphertext := gcm.Seal(nil, nonce, secret, aad)
	return append(nonce, ciphertext...), nil
}

func DecryptMFASecret(key []byte, userID string, ciphertext []byte) ([]byte, error) {
	if len(key) != 32 || userID == "" {
		return nil, errors.New("MFA decryption unavailable")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("MFA decryption unavailable")
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(ciphertext) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("MFA decryption unavailable")
	}
	nonce, sealed := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	aad := append(append([]byte(nil), mfaSecretAADPrefix...), userID...)
	secret, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil || len(secret) != TOTPSecretSize {
		clear(secret)
		return nil, errors.New("MFA decryption unavailable")
	}
	return secret, nil
}

func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(counter[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 0x0f
	value := binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%1_000_000)
}
