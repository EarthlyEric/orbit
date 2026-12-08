package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/config"
	"example.com/orbit/backend/internal/storage/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Owner recovery on the host (ADR 0030 §4, ACCOUNT-04). There is no network
// path that resets an Owner's password or MFA; these commands need the same
// host access as `orbitctl owner init`. Neither command accepts secrets as
// arguments or environment variables, and neither prints them.

func openMigratedStore(ctx context.Context, getenv func(string) string) (postgres.Store, func(), error) {
	databaseURL, err := config.LoadDatabaseURL(getenv)
	if err != nil {
		return postgres.Store{}, nil, err
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return postgres.Store{}, nil, err
	}
	store := postgres.Store{Pool: pool}
	if err = store.Migrate(ctx, false); err != nil {
		pool.Close()
		return postgres.Store{}, nil, err
	}
	return store, pool.Close, nil
}

// cliRequestID marks audit rows written by orbitctl; it carries no secret.
func cliRequestID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "orbitctl-" + hex.EncodeToString(raw[:]), nil
}

func resetOwnerPassword(stdin *os.File, terminalFD int, getenv func(string) string, out, errOut io.Writer) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	store, closeStore, err := openMigratedStore(ctx, getenv)
	if err != nil {
		fmt.Fprintln(errOut, "Owner password reset failed; verify database configuration and availability")
		return 1
	}
	defer closeStore()

	reader := bufio.NewReaderSize(stdin, 1)
	usernameInput, err := readLine(reader, out, "Owner username")
	if err != nil {
		fmt.Fprintln(errOut, "Owner password reset cancelled")
		return 1
	}
	username, err := auth.NormalizeUsername(usernameInput)
	if err != nil {
		fmt.Fprintln(errOut, "target must be the active Owner")
		return 1
	}
	owner, err := store.FindCredentials(ctx, username)
	if err != nil || owner.Role != auth.RoleOwner || owner.Status != "active" {
		fmt.Fprintln(errOut, "target must be the active Owner")
		return 1
	}
	password, err := readSecret(terminalFD, out, "New password")
	if err != nil {
		fmt.Fprintln(errOut, "Owner password reset cancelled")
		return 1
	}
	defer clear(password)
	confirmation, err := readSecret(terminalFD, out, "Confirm new password")
	if err != nil {
		fmt.Fprintln(errOut, "Owner password reset cancelled")
		return 1
	}
	defer clear(confirmation)
	if !auth.ValidPassword(string(password)) {
		fmt.Fprintln(errOut, "password must be between 12 and 128 characters")
		return 1
	}
	if !bytes.Equal(password, confirmation) {
		fmt.Fprintln(errOut, "password confirmation did not match")
		return 1
	}
	passwordHash, err := auth.HashPassword(string(password))
	if err != nil {
		fmt.Fprintln(errOut, "password hashing unavailable")
		return 1
	}
	requestID, err := cliRequestID()
	if err != nil {
		fmt.Fprintln(errOut, "Owner password reset failed")
		return 1
	}
	if _, err = store.ResetOwnerPasswordFromHost(ctx, username, passwordHash, requestID, time.Now().UTC()); err != nil {
		if errors.Is(err, auth.ErrNotFound) {
			fmt.Fprintln(errOut, "target must be the active Owner")
		} else {
			fmt.Fprintln(errOut, "Owner password reset failed; verify database availability")
		}
		return 1
	}
	fmt.Fprintln(out, "Owner password reset. Every App session, Console session and admin elevation of the Owner was revoked.")
	fmt.Fprintln(out, "MFA is unchanged; use `orbitctl owner mfa reset` if the authenticator is also lost.")
	return 0
}

func resetOwnerMFA(stdin *os.File, terminalFD int, getenv func(string) string, out, errOut io.Writer) int {
	encryptionKey, err := config.LoadMFAEncryptionKey(getenv)
	if err != nil || len(encryptionKey) != 32 {
		clear(encryptionKey)
		fmt.Fprintln(errOut, "Owner MFA reset requires a valid ORBIT_MFA_ENCRYPTION_KEY")
		return 1
	}
	defer clear(encryptionKey)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	store, closeStore, err := openMigratedStore(ctx, getenv)
	if err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset failed; verify database configuration and availability")
		return 1
	}
	defer closeStore()
	// Refuse a key that does not decrypt the stored credentials: a secret
	// sealed with the wrong key would lock the Owner out of the Console.
	if err = store.ValidateMFAEncryptionKey(ctx, encryptionKey); err != nil {
		fmt.Fprintln(errOut, "ORBIT_MFA_ENCRYPTION_KEY does not match this database")
		return 1
	}

	reader := bufio.NewReaderSize(stdin, 1)
	usernameInput, err := readLine(reader, out, "Owner username")
	if err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset cancelled")
		return 1
	}
	password, err := readSecret(terminalFD, out, "Owner password")
	if err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset cancelled")
		return 1
	}
	defer clear(password)
	username, err := auth.NormalizeUsername(usernameInput)
	if err != nil {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	owner, err := store.FindCredentials(ctx, username)
	if err != nil || owner.Role != auth.RoleOwner || owner.Status != "active" {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	matches, err := auth.VerifyPassword(owner.PasswordHash, string(password))
	if err != nil || !matches {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}

	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	defer clear(secret)
	provisioningURI, err := auth.TOTPProvisioningURI(owner.Username, secret)
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	fmt.Fprintln(out, "Enroll a new authenticator with this one-time URI; do not copy it to logs:")
	fmt.Fprintln(out, provisioningURI)
	code, err := readSecret(terminalFD, out, "Enter current 6-digit MFA code from the new authenticator")
	if err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset cancelled")
		return 1
	}
	defer clear(code)
	now := time.Now().UTC()
	step, valid := auth.VerifyTOTP(secret, strings.TrimSpace(string(code)), now)
	if !valid {
		fmt.Fprintln(errOut, "MFA enrollment code is invalid")
		return 1
	}
	ciphertext, err := auth.EncryptMFASecret(encryptionKey, owner.ID, secret)
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	defer clear(ciphertext)
	requestID, err := cliRequestID()
	if err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset failed")
		return 1
	}
	if err = store.ResetOwnerMFAFromHost(ctx, owner.ID, owner.AuthRevision, ciphertext, step, requestID, now); err != nil {
		fmt.Fprintln(errOut, "Owner MFA reset failed; verify Owner state and retry")
		return 1
	}
	fmt.Fprintln(out, "Owner MFA re-enrolled. The previous authenticator no longer works, and every session of the Owner was revoked.")
	return 0
}
