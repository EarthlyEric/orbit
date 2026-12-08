package postgres

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestAdminRoleMutationRequiresRecentOwnerMFAAndAuditsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x2a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x31}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	ownerPassword := "synthetic owner role-mutation password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(
		ctx, "owner-role-mutation", ownerHash, "Synthetic Owner",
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
	target, err := service.Register(
		ctx, "target-role-mutation", "synthetic target role password",
		"Synthetic Target", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	challenge, err := service.BeginAdminLogin(ctx, "owner-role-mutation", ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	login, err := service.CompleteAdminLogin(ctx, challenge.Token, testTOTPCode(ownerSecret, currentStep))
	if err != nil {
		t.Fatal(err)
	}
	actor, err := service.AuthenticateAdminSession(ctx, login.Token)
	if err != nil || actor.UserID != owner.ID {
		t.Fatalf("Owner Console session unavailable: principal=%+v err=%v", actor, err)
	}
	mutationPrincipal := auth.AdminMutationPrincipal{
		SessionID:  actor.SessionID,
		UserID:     actor.UserID,
		InstanceID: instanceID,
	}
	updated, err := service.ChangeAdminUserRole(
		ctx, mutationPrincipal, target.ID, auth.RoleAdmin,
		"Approved admin onboarding", "request-role-change-1",
	)
	if err != nil || updated.Role != auth.RoleAdmin {
		t.Fatalf("recent-MFA Owner role update failed: user=%+v err=%v", updated, err)
	}
	wrongInstancePrincipal := mutationPrincipal
	wrongInstancePrincipal.InstanceID = "00000000-0000-0000-0000-000000000001"
	if _, err = service.ChangeAdminUserRole(
		ctx, wrongInstancePrincipal, target.ID, auth.RoleUser,
		"Wrong Instance must not mutate roles", "request-role-change-wrong-instance",
	); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("Owner mutation accepted principal from another Instance: %v", err)
	}

	targetSecret := bytes.Repeat([]byte{0x49}, auth.TOTPSecretSize)
	defer clear(targetSecret)
	targetCiphertext, err := auth.EncryptMFASecret(key, target.ID, targetSecret)
	if err != nil {
		t.Fatal(err)
	}
	var ownerRevision int64
	if err = pool.QueryRow(ctx, "SELECT auth_revision FROM users WHERE id=$1::uuid", owner.ID).Scan(&ownerRevision); err != nil {
		t.Fatal(err)
	}
	serviceNow = now.Add(auth.TOTPPeriod)
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, ownerRevision, currentStep+1, target.ID,
		targetCiphertext, currentStep+1, serviceNow,
	); err != nil {
		t.Fatalf("target Admin MFA enrollment failed: %v", err)
	}
	serviceNow = now.Add(2 * auth.TOTPPeriod)
	targetPair, err := service.Login(
		ctx, "target-role-mutation", "synthetic target role password",
	)
	if err != nil {
		t.Fatal(err)
	}
	targetPrincipal, err := service.Authenticate(ctx, targetPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	targetElevation, err := service.StepUpAdmin(
		ctx, targetPrincipal, "synthetic target role password",
		testTOTPCode(targetSecret, currentStep+2), instanceID,
	)
	if err != nil {
		t.Fatalf("target App elevation setup failed: %v", err)
	}
	serviceNow = now.Add(3 * auth.TOTPPeriod)
	targetChallenge, err := service.BeginAdminLogin(
		ctx, "target-role-mutation", "synthetic target role password",
	)
	if err != nil {
		t.Fatal(err)
	}
	targetAdminSession, err := service.CompleteAdminLogin(
		ctx, targetChallenge.Token, testTOTPCode(targetSecret, currentStep+3),
	)
	if err != nil {
		t.Fatalf("target Console session setup failed: %v", err)
	}
	pendingTargetChallenge, err := service.BeginAdminLogin(
		ctx, "target-role-mutation", "synthetic target role password",
	)
	if err != nil {
		t.Fatalf("target pending MFA challenge setup failed: %v", err)
	}
	demoted, err := service.ChangeAdminUserRole(
		ctx, mutationPrincipal, target.ID, auth.RoleUser,
		"Revoke admin access", "request-role-change-2",
	)
	if err != nil || demoted.Role != auth.RoleUser {
		t.Fatalf("Owner role demotion failed: user=%+v err=%v", demoted, err)
	}
	if _, err = service.Authenticate(ctx, targetPair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("target bearer session survived role demotion: %v", err)
	}
	if _, err = service.AuthenticateAdminElevation(ctx, targetElevation.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("target Android elevation survived role demotion: %v", err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, targetAdminSession.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("target Console session survived role demotion: %v", err)
	}
	serviceNow = now.Add(4 * auth.TOTPPeriod)
	if _, err = service.CompleteAdminLogin(
		ctx, pendingTargetChallenge.Token, testTOTPCode(targetSecret, currentStep+4),
	); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("target pending MFA challenge survived role demotion: %v", err)
	}

	serviceNow = now.Add(5*time.Minute + time.Second)
	if _, err = service.ChangeAdminUserRole(
		ctx, mutationPrincipal, target.ID, auth.RoleUser,
		"Stale proof must not change role", "request-role-change-3",
	); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("stale MFA was not rejected: %v", err)
	}
	var role string
	if err = pool.QueryRow(ctx, "SELECT role FROM users WHERE id=$1::uuid", target.ID).Scan(&role); err != nil || role != auth.RoleUser {
		t.Fatalf("stale-MFA request changed target role: role=%q err=%v", role, err)
	}
	var auditCount int
	if err = pool.QueryRow(ctx, `
		SELECT count(*)::integer
		FROM admin_audit_events
		WHERE actor_user_id=$1::uuid AND target_id=$2::uuid
		  AND action='admin.user.role_changed' AND result='success'
		  AND request_id IN ('request-role-change-1','request-role-change-2')`,
		owner.ID, target.ID,
	).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("successful role changes audit missing or duplicated: count=%d err=%v", auditCount, err)
	}
}

func TestOwnerTransferRequiresTargetReauthenticationAndIsAtomicIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x5a}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x63}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	targetSecret := bytes.Repeat([]byte{0x74}, auth.TOTPSecretSize)
	defer clear(targetSecret)
	ownerPassword := "synthetic owner transfer password"
	targetPassword := "synthetic target transfer password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(
		ctx, "owner-transfer", ownerHash, "Synthetic Owner",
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
	target, err := service.Register(
		ctx, "target-transfer", targetPassword, "Synthetic Admin", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	ownerTokens, err := service.Login(ctx, "owner-transfer", ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerPrincipal, err := service.Authenticate(ctx, ownerTokens.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, target.ID, auth.RoleAdmin); err != nil {
		t.Fatalf("could not prepare existing Admin target: %v", err)
	}
	targetCiphertext, err := auth.EncryptMFASecret(key, target.ID, targetSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(targetCiphertext)
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, 0, currentStep, target.ID, targetCiphertext, currentStep, now,
	); err != nil {
		t.Fatalf("could not enroll target Admin MFA: %v", err)
	}

	serviceNow = now.Add(auth.TOTPPeriod)
	ownerStep := currentStep + 1
	ownerChallenge, err := service.BeginAdminLogin(ctx, "owner-transfer", ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerSession, err := service.CompleteAdminLogin(ctx, ownerChallenge.Token, testTOTPCode(ownerSecret, ownerStep))
	if err != nil {
		t.Fatal(err)
	}
	ownerAdminSession, err := service.AuthenticateAdminSession(ctx, ownerSession.Token)
	if err != nil {
		t.Fatal(err)
	}
	actor := auth.AdminMutationPrincipal{
		SessionID:  ownerAdminSession.SessionID,
		UserID:     ownerAdminSession.UserID,
		InstanceID: instanceID,
	}
	targetCode := testTOTPCode(targetSecret, ownerStep)
	if _, err = service.TransferAdminOwner(
		ctx, actor, target.ID, "incorrect target password", targetCode,
		"Owner succession", "request-transfer-wrong-password",
	); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("transfer accepted incorrect target password: %v", err)
	}
	newOwner, err := service.TransferAdminOwner(
		ctx, actor, target.ID, targetPassword, targetCode,
		"Owner succession", "request-owner-transfer-1",
	)
	if err != nil || newOwner.ID != target.ID || newOwner.Role != auth.RoleOwner {
		t.Fatalf("Owner transfer failed: new owner=%+v err=%v", newOwner, err)
	}

	var ownerCount int
	if err = pool.QueryRow(ctx, `
		SELECT count(*)::integer FROM users
		WHERE status='active' AND role='owner'`,
	).Scan(&ownerCount); err != nil || ownerCount != 1 {
		t.Fatalf("transfer violated the single-active-Owner invariant: count=%d err=%v", ownerCount, err)
	}
	var oldOwnerRole string
	if err = pool.QueryRow(ctx, "SELECT role FROM users WHERE id=$1::uuid", owner.ID).Scan(&oldOwnerRole); err != nil || oldOwnerRole != auth.RoleAdmin {
		t.Fatalf("former Owner did not become Admin: role=%q err=%v", oldOwnerRole, err)
	}
	if _, err = service.AuthenticateAdminSession(ctx, ownerSession.Token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("transfer left the former Owner's Console session active: %v", err)
	}
	var auditCount int
	if err = pool.QueryRow(ctx, `
		SELECT count(*)::integer
		FROM admin_audit_events
		WHERE actor_user_id=$1::uuid AND target_id=$2::uuid
		  AND action='admin.owner.transferred' AND result='success'
		  AND request_id='request-owner-transfer-1'`,
		owner.ID, target.ID,
	).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("atomic transfer audit missing or duplicated: count=%d err=%v", auditCount, err)
	}
}
