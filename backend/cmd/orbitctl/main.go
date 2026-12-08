package main

import (
	"bufio"
	"bytes"
	"context"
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
	"golang.org/x/term"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	return runWith(args, os.Stdin, os.Stdout, os.Getenv, os.Stdout, os.Stderr)
}

func runWith(args []string, stdin, stdout *os.File, getenv func(string) string, out, errOut io.Writer) int {
	ownerInit := len(args) == 2 && args[0] == "owner" && args[1] == "init"
	adminMFAEnroll := len(args) == 3 && args[0] == "admin" && args[1] == "mfa" && args[2] == "enroll"
	adminProvision := len(args) == 2 && args[0] == "admin" && args[1] == "provision"
	ownerResetPassword := len(args) == 2 && args[0] == "owner" && args[1] == "reset-password"
	ownerMFAReset := len(args) == 3 && args[0] == "owner" && args[1] == "mfa" && args[2] == "reset"
	if !ownerInit && !adminMFAEnroll && !adminProvision && !ownerResetPassword && !ownerMFAReset {
		fmt.Fprintln(errOut, "usage: orbitctl owner init | orbitctl owner reset-password | orbitctl owner mfa reset | orbitctl admin mfa enroll | orbitctl admin provision")
		return 2
	}
	if !term.IsTerminal(int(stdin.Fd())) || !term.IsTerminal(int(stdout.Fd())) {
		fmt.Fprintln(errOut, "orbitctl command requires an interactive terminal")
		return 2
	}
	switch {
	case ownerInit:
		return initializeOwner(stdin, int(stdin.Fd()), getenv, out, errOut)
	case ownerResetPassword:
		return resetOwnerPassword(stdin, int(stdin.Fd()), getenv, out, errOut)
	case ownerMFAReset:
		return resetOwnerMFA(stdin, int(stdin.Fd()), getenv, out, errOut)
	}
	return enrollAdminMFA(stdin, int(stdin.Fd()), getenv, out, errOut, adminProvision)
}

func initializeOwner(stdin *os.File, terminalFD int, getenv func(string) string, out, errOut io.Writer) int {
	databaseURL, err := config.LoadDatabaseURL(getenv)
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization failed; verify database configuration")
		return 1
	}
	encryptionKey, err := config.LoadMFAEncryptionKey(getenv)
	if err != nil || len(encryptionKey) != 32 {
		clear(encryptionKey)
		fmt.Fprintln(errOut, "owner initialization requires a valid ORBIT_MFA_ENCRYPTION_KEY")
		return 1
	}
	defer clear(encryptionKey)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization failed; verify database availability")
		return 1
	}
	defer pool.Close()
	store := postgres.Store{Pool: pool}
	if err = store.Migrate(ctx, false); err != nil {
		fmt.Fprintln(errOut, "owner initialization failed; verify database availability")
		return 1
	}
	initialized, err := store.OwnerInitialized(ctx)
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization failed; verify database availability")
		return 1
	}
	if initialized {
		fmt.Fprintln(errOut, "an Owner is already initialized for this Instance")
		return 1
	}

	reader := bufio.NewReaderSize(stdin, 1)
	username, err := readLine(reader, out, "Owner username")
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization cancelled")
		return 1
	}
	normalizedUsername, err := auth.NormalizeNewUsername(username)
	if err != nil {
		fmt.Fprintln(errOut, "invalid owner username (3-32 lowercase letters, digits, '.', '_' or '-'; not reserved)")
		return 1
	}
	displayName, err := readLine(reader, out, "Owner display name")
	if err != nil || !auth.ValidDisplayName(displayName) {
		fmt.Fprintln(errOut, "invalid owner display name")
		return 1
	}
	password, err := readSecret(terminalFD, out, "Password")
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization cancelled")
		return 1
	}
	defer clear(password)
	confirmation, err := readSecret(terminalFD, out, "Confirm password")
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization cancelled")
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

	totpSecret, err := auth.GenerateTOTPSecret()
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	defer clear(totpSecret)
	provisioningURI, err := auth.TOTPProvisioningURI(normalizedUsername, totpSecret)
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	fmt.Fprintln(out, "Enroll an authenticator with this one-time URI; do not copy it to logs:")
	fmt.Fprintln(out, provisioningURI)
	enrollmentCode, err := readSecret(terminalFD, out, "Enter current 6-digit MFA code")
	if err != nil {
		fmt.Fprintln(errOut, "owner initialization cancelled")
		return 1
	}
	defer clear(enrollmentCode)
	step, valid := auth.VerifyTOTP(totpSecret, strings.TrimSpace(string(enrollmentCode)), time.Now().UTC())
	if !valid {
		fmt.Fprintln(errOut, "MFA enrollment code is invalid")
		return 1
	}

	passwordHash, err := auth.HashPassword(string(password))
	if err != nil {
		fmt.Fprintln(errOut, "password hashing unavailable")
		return 1
	}
	user, err := store.InitializeOwner(ctx, normalizedUsername, passwordHash, displayName, totpSecret, encryptionKey, step, time.Now().UTC())
	if err != nil {
		if err == auth.ErrOwnerAlreadyInitialized {
			fmt.Fprintln(errOut, "an Owner is already initialized for this Instance")
		} else {
			fmt.Fprintln(errOut, "owner initialization failed; verify database availability and bootstrap state")
		}
		return 1
	}
	if user.Role != "owner" || user.Status != "active" {
		fmt.Fprintln(errOut, "owner initialization failed; verify database availability and bootstrap state")
		return 1
	}
	fmt.Fprintln(out, "Owner initialized and MFA enrollment completed.")
	fmt.Fprintln(out, "Keep ORBIT_MFA_ENCRYPTION_KEY backed up separately from the database.")
	return 0
}

func readLine(reader *bufio.Reader, out io.Writer, prompt string) (string, error) {
	if _, err := fmt.Fprintf(out, "%s: ", prompt); err != nil {
		return "", err
	}
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func readSecret(terminalFD int, out io.Writer, prompt string) ([]byte, error) {
	if _, err := fmt.Fprintf(out, "%s: ", prompt); err != nil {
		return nil, err
	}
	secret, err := term.ReadPassword(terminalFD)
	fmt.Fprintln(out)
	if err != nil {
		clear(secret)
		return nil, err
	}
	return secret, nil
}

func enrollAdminMFA(
	stdin *os.File,
	terminalFD int,
	getenv func(string) string,
	out, errOut io.Writer,
	provision bool,
) int {
	databaseURL, err := config.LoadDatabaseURL(getenv)
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment failed; verify database configuration")
		return 1
	}
	encryptionKey, err := config.LoadMFAEncryptionKey(getenv)
	if err != nil || len(encryptionKey) != 32 {
		clear(encryptionKey)
		fmt.Fprintln(errOut, "Admin MFA enrollment requires a valid ORBIT_MFA_ENCRYPTION_KEY")
		return 1
	}
	defer clear(encryptionKey)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment failed; verify database availability")
		return 1
	}
	defer pool.Close()
	store := postgres.Store{Pool: pool}
	if err = store.Migrate(ctx, false); err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment failed; verify database availability")
		return 1
	}

	reader := bufio.NewReaderSize(stdin, 1)
	ownerInput, err := readLine(reader, out, "Approving Owner username")
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment cancelled")
		return 1
	}
	ownerIdentifier, err := auth.NormalizeLoginIdentifier(ownerInput)
	if err != nil {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	ownerPassword, err := readSecret(terminalFD, out, "Owner password")
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment cancelled")
		return 1
	}
	defer clear(ownerPassword)
	owner, err := store.FindCredentials(ctx, ownerIdentifier)
	if err != nil || owner.Role != auth.RoleOwner || owner.Status != "active" {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	passwordMatches, err := auth.VerifyPassword(owner.PasswordHash, string(ownerPassword))
	if err != nil || !passwordMatches {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}

	targetPrompt := "Target Admin username"
	if provision {
		targetPrompt = "Target User username"
	}
	targetInput, err := readLine(reader, out, targetPrompt)
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment cancelled")
		return 1
	}
	targetIdentifier, err := auth.NormalizeLoginIdentifier(targetInput)
	if err != nil {
		fmt.Fprintln(errOut, "target account is invalid")
		return 1
	}
	target, err := store.FindCredentials(ctx, targetIdentifier)
	expectedRole := auth.RoleAdmin
	if provision {
		expectedRole = auth.RoleUser
	}
	if err != nil || target.Role != expectedRole || target.Status != "active" || target.ID == owner.ID {
		if provision {
			fmt.Fprintln(errOut, "target must be an active User")
		} else {
			fmt.Fprintln(errOut, "target must be an active Admin")
		}
		return 1
	}
	if _, _, err = store.GetMFASecret(ctx, target.ID); err == nil {
		fmt.Fprintln(errOut, "target account already has MFA")
		return 1
	} else if !errors.Is(err, auth.ErrNotFound) {
		fmt.Fprintln(errOut, "Admin MFA enrollment state unavailable")
		return 1
	}

	adminSecret, err := auth.GenerateTOTPSecret()
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	defer clear(adminSecret)
	provisioningURI, err := auth.TOTPProvisioningURI(target.Username, adminSecret)
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	fmt.Fprintln(out, "Enroll the target authenticator with this one-time URI; do not copy it to logs:")
	fmt.Fprintln(out, provisioningURI)
	adminCode, err := readSecret(terminalFD, out, "Enter target Admin 6-digit MFA code")
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment cancelled")
		return 1
	}
	defer clear(adminCode)
	ownerCode, err := readSecret(terminalFD, out, "Approving Owner 6-digit MFA code")
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment cancelled")
		return 1
	}
	defer clear(ownerCode)

	now := time.Now().UTC()
	ownerCiphertext, ownerLastStep, err := store.GetMFASecret(ctx, owner.ID)
	if err != nil {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	ownerSecret, err := auth.DecryptMFASecret(encryptionKey, owner.ID, ownerCiphertext)
	clear(ownerCiphertext)
	if err != nil {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	defer clear(ownerSecret)
	ownerStep, ownerValid := auth.VerifyTOTP(ownerSecret, strings.TrimSpace(string(ownerCode)), now)
	if !ownerValid || ownerStep <= ownerLastStep {
		fmt.Fprintln(errOut, "Owner authorization failed")
		return 1
	}
	adminStep, adminValid := auth.VerifyTOTP(adminSecret, strings.TrimSpace(string(adminCode)), now)
	if !adminValid {
		fmt.Fprintln(errOut, "Admin MFA enrollment code is invalid")
		return 1
	}
	ciphertext, err := auth.EncryptMFASecret(encryptionKey, target.ID, adminSecret)
	if err != nil {
		fmt.Fprintln(errOut, "MFA enrollment unavailable")
		return 1
	}
	defer clear(ciphertext)
	if provision {
		err = store.ProvisionAdminWithMFA(
			ctx, owner.ID, owner.AuthRevision, ownerStep, target.ID, ciphertext, adminStep, now,
		)
	} else {
		err = store.EnrollAdminMFA(
			ctx, owner.ID, owner.AuthRevision, ownerStep, target.ID, ciphertext, adminStep, now,
		)
	}
	if err != nil {
		fmt.Fprintln(errOut, "Admin MFA enrollment failed; verify Owner authorization and target state")
		return 1
	}
	if provision {
		fmt.Fprintln(out, "Owner-approved Admin provisioning and MFA enrollment completed.")
	} else {
		fmt.Fprintln(out, "Owner-approved Admin MFA enrollment completed.")
	}
	return 0
}
