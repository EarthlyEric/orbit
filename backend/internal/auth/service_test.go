package auth

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testSession struct {
	id              string
	userID          string
	accessHash      string
	refreshHash     string
	accessExpiresAt time.Time
	expiresAt       time.Time
	revokedAt       time.Time
	authRevision    int64
}

type memoryRepository struct {
	users       map[string]Credentials
	sessions    map[string]*testSession
	refreshes   map[string]*testSession
	history     map[string]*testSession
	reuseEvents int
	nextID      int
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{
		users:     make(map[string]Credentials),
		sessions:  make(map[string]*testSession),
		refreshes: make(map[string]*testSession),
		history:   make(map[string]*testSession),
	}
}

func (r *memoryRepository) CreateUser(_ context.Context, email, passwordHash, displayName string) (User, error) {
	if _, exists := r.users[email]; exists {
		return User{}, ErrUsernameUnavailable
	}
	r.nextID++
	user := User{ID: fmt.Sprintf("user-%d", r.nextID), DisplayName: displayName, Status: "active", Role: "user", CreatedAt: time.Now()}
	r.users[email] = Credentials{User: user, PasswordHash: passwordHash}
	return user, nil
}

func (r *memoryRepository) FindCredentials(_ context.Context, email string) (Credentials, error) {
	credentials, ok := r.users[email]
	if !ok {
		return Credentials{}, ErrNotFound
	}
	return credentials, nil
}

func (r *memoryRepository) GetProfile(_ context.Context, userID string) (User, error) {
	for _, credentials := range r.users {
		if credentials.ID == userID {
			return credentials.User, nil
		}
	}
	return User{}, ErrNotFound
}

func (r *memoryRepository) ChangeUserRole(ctx context.Context, principal Principal, targetID, nextRole string, now time.Time) (User, error) {
	actorSession := r.sessions[principal.SessionID]
	if actorSession == nil || actorSession.userID != principal.UserID ||
		!actorSession.revokedAt.IsZero() || !actorSession.accessExpiresAt.After(now) ||
		!actorSession.expiresAt.After(now) {
		return User{}, ErrUnauthenticated
	}
	actorCredentials, exists := r.credentialsByID(principal.UserID)
	if !exists || actorCredentials.AuthRevision != actorSession.authRevision {
		return User{}, ErrUnauthenticated
	}
	actor, err := r.GetProfile(ctx, principal.UserID)
	if err != nil || actor.Status != "active" {
		return User{}, ErrForbidden
	}
	targetEmail := ""
	var target Credentials
	for email, credentials := range r.users {
		if credentials.ID == targetID {
			targetEmail = email
			target = credentials
			break
		}
	}
	if targetEmail == "" {
		return User{}, ErrNotFound
	}
	if !CanChangeRole(actor.Role, target.Role, nextRole) || target.Status == "deleted" {
		return User{}, ErrForbidden
	}
	target.Role = nextRole
	target.AuthRevision++
	r.users[targetEmail] = target
	for _, session := range r.sessions {
		if session.userID == targetID && session.revokedAt.IsZero() {
			session.revokedAt = now
			session.accessExpiresAt = now
			delete(r.refreshes, session.refreshHash)
		}
	}
	return target.User, nil
}

func (r *memoryRepository) CreateSession(_ context.Context, userID string, authRevision int64, accessHash, refreshHash string, accessExpiresAt, expiresAt, _ time.Time) error {
	r.nextID++
	session := &testSession{id: fmt.Sprintf("session-%d", r.nextID), userID: userID, accessHash: accessHash, refreshHash: refreshHash, accessExpiresAt: accessExpiresAt, expiresAt: expiresAt, authRevision: authRevision}
	r.sessions[session.id] = session
	r.refreshes[refreshHash] = session
	return nil
}

func (r *memoryRepository) RotateRefresh(_ context.Context, oldHash, accessHash, refreshHash string, requestedAccessExpiry, now time.Time) (RotationResult, time.Time, error) {
	if session := r.refreshes[oldHash]; session != nil {
		delete(r.refreshes, oldHash)
		user, exists := r.credentialsByID(session.userID)
		if !exists || user.AuthRevision != session.authRevision || !session.revokedAt.IsZero() || !session.expiresAt.After(now) {
			return RotationInvalid, time.Time{}, nil
		}
		r.history[oldHash] = session
		session.accessHash = accessHash
		session.refreshHash = refreshHash
		session.accessExpiresAt = requestedAccessExpiry
		if session.expiresAt.Before(session.accessExpiresAt) {
			session.accessExpiresAt = session.expiresAt
		}
		r.refreshes[refreshHash] = session
		return RotationSucceeded, session.accessExpiresAt, nil
	}
	if session := r.history[oldHash]; session != nil && session.expiresAt.After(now) {
		if session.revokedAt.IsZero() {
			session.revokedAt = now
			session.accessExpiresAt = now
		}
		r.reuseEvents++
		return RotationReused, time.Time{}, nil
	}
	return RotationInvalid, time.Time{}, nil
}

func (r *memoryRepository) AuthenticateAccess(_ context.Context, accessHash string, now time.Time) (Principal, error) {
	for _, session := range r.sessions {
		user, exists := r.credentialsByID(session.userID)
		if exists && user.AuthRevision == session.authRevision && session.accessHash == accessHash &&
			session.revokedAt.IsZero() && session.accessExpiresAt.After(now) && session.expiresAt.After(now) {
			return Principal{SessionID: session.id, UserID: session.userID}, nil
		}
	}
	return Principal{}, ErrUnauthenticated
}

func (r *memoryRepository) credentialsByID(userID string) (Credentials, bool) {
	for _, credentials := range r.users {
		if credentials.ID == userID {
			return credentials, true
		}
	}
	return Credentials{}, false
}

func (r *memoryRepository) RevokeSession(_ context.Context, sessionID, userID string, now time.Time) error {
	session := r.sessions[sessionID]
	if session == nil || session.userID != userID {
		return ErrNotFound
	}
	session.revokedAt = now
	session.accessExpiresAt = now
	return nil
}

func (r *memoryRepository) CleanupExpiredSessions(_ context.Context, now time.Time) error {
	for id, session := range r.sessions {
		if !session.expiresAt.After(now) {
			delete(r.refreshes, session.refreshHash)
			delete(r.sessions, id)
		}
	}
	return nil
}

func testService(repository Repository) *Service {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	return NewService(repository, ServiceConfig{RegistrationMode: RegistrationOpen, Now: func() time.Time { return now }})
}

func TestPasswordHashIsArgon2idAndBounded(t *testing.T) {
	hash, err := HashPassword("Synthetic password 42")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") || strings.Contains(hash, "Synthetic password") {
		t.Fatalf("unexpected password encoding: %q", hash)
	}
	if ok, err := VerifyPassword(hash, "Synthetic password 42"); err != nil || !ok {
		t.Fatalf("valid password rejected: %v", err)
	}
	if ok, err := VerifyPassword(hash, "wrong password"); err != nil || ok {
		t.Fatalf("invalid password accepted: %v", err)
	}
	if ok, err := VerifyPassword(strings.Replace(hash, "m=19456", "m=999999999", 1), "anything"); err == nil || ok {
		t.Fatal("unbounded hash parameters must be rejected before derivation")
	}
	if ok, err := VerifyPassword(dummyPasswordHash, "not the dummy password"); err != nil || ok {
		t.Fatalf("timing equalization hash invalid: %v", err)
	}
}

func TestRegisterLoginRefreshReuseAndLogout(t *testing.T) {
	repository := newMemoryRepository()
	service := testService(repository)
	ctx := context.Background()
	password := "correct horse battery"

	user, err := service.Register(ctx, "Person", password, "Synthetic Person", "")
	if err != nil {
		t.Fatal(err)
	}
	if user.Role != "user" || user.Status != "active" || user.DisplayName != "Synthetic Person" {
		t.Fatalf("unexpected public registration result: %+v", user)
	}
	credentials := repository.users["person"]
	if credentials.PasswordHash == password || strings.Contains(credentials.PasswordHash, password) {
		t.Fatal("password was persisted in plaintext")
	}
	if _, err := service.Register(ctx, "person", password, "Duplicate", ""); !errors.Is(err, ErrUsernameUnavailable) {
		t.Fatalf("duplicate username: %v", err)
	}
	if _, err := service.Register(ctx, "bad name", password, "Name", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid username: %v", err)
	}
	if _, err := service.Register(ctx, "other", "short", "Name", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("short password: %v", err)
	}

	pair, err := service.Login(ctx, "PERSON", password)
	if err != nil {
		t.Fatal(err)
	}
	if pair.TokenType != "Bearer" || pair.ExpiresIn != int64(AccessTokenTTL.Seconds()) || pair.AccessToken == pair.RefreshToken || !validToken(pair.AccessToken) || !validToken(pair.RefreshToken) {
		t.Fatalf("invalid token pair: %+v", pair)
	}
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil || principal.UserID != user.ID {
		t.Fatalf("access token authentication: %+v %v", principal, err)
	}
	profile, err := service.Profile(ctx, principal)
	if err != nil || profile.ID != user.ID || profile.Role != RoleUser || len(profile.Capabilities) != 0 {
		t.Fatalf("authenticated profile lookup: %+v %v", profile, err)
	}

	rotated, err := service.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.RefreshToken == pair.RefreshToken || rotated.AccessToken == pair.AccessToken {
		t.Fatal("refresh did not rotate both credentials")
	}
	if _, err = service.Refresh(ctx, pair.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("reused refresh token must be rejected: %v", err)
	}
	if repository.reuseEvents != 1 {
		t.Fatalf("refresh replay risk event count=%d, want 1", repository.reuseEvents)
	}
	if _, err = service.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("replay must revoke the current access token: %v", err)
	}

	fresh, err := service.Login(ctx, "person", password)
	if err != nil {
		t.Fatal(err)
	}
	freshPrincipal, err := service.Authenticate(ctx, fresh.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, freshPrincipal); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, fresh.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("logout did not revoke access: %v", err)
	}
}

func TestRoleCapabilityMatrixAndPrivateLocationDenial(t *testing.T) {
	expected := map[string][]Capability{
		RoleOwner: {
			CapabilityConsoleLogin,
			CapabilityAppAdminStepUp,
			CapabilityAdminOverviewRead,
			CapabilityAdminServicesRead,
			CapabilityAdminUserStatusManage,
			CapabilityAdminDevicesRead,
			CapabilityAdminAuditRead,
			CapabilityAdminSettingsRead,
			CapabilityAdminSettingsWrite,
			CapabilityAdminBackupsRead,
			CapabilityAdminBackupsOperate,
			CapabilityAdminLogsRead,
			CapabilityAdminNotificationsRead,
			CapabilityAdminRolesManage,
			CapabilityAdminInvitationsManage,
			CapabilityAdminUsersPasswordReset,
		},
		RoleAdmin: {
			CapabilityConsoleLogin,
			CapabilityAppAdminStepUp,
			CapabilityAdminOverviewRead,
			CapabilityAdminServicesRead,
			CapabilityAdminUserStatusManage,
			CapabilityAdminDevicesRead,
			CapabilityAdminAuditRead,
			CapabilityAdminSettingsRead,
			CapabilityAdminSettingsLimited,
			CapabilityAdminBackupsRead,
			CapabilityAdminLogsRead,
			CapabilityAdminNotificationsRead,
			CapabilityAdminInvitationsManage,
			CapabilityAdminUsersPasswordReset,
		},
		RoleUser: {},
	}
	for role, want := range expected {
		if got := CapabilitiesForRole(role); !reflect.DeepEqual(got, want) {
			t.Fatalf("role %q capabilities=%v, want %v", role, got, want)
		}
	}
	ownerCapabilities := CapabilitiesForRole(RoleOwner)
	ownerCapabilities[0] = "forged.client.capability"
	if !HasCapability(RoleOwner, CapabilityConsoleLogin) {
		t.Fatal("mutating a returned capability slice changed the server policy")
	}
	if !HasCapability(RoleOwner, CapabilityAdminRolesManage) ||
		!HasCapability(RoleOwner, CapabilityAdminBackupsOperate) ||
		HasCapability(RoleAdmin, CapabilityAdminRolesManage) ||
		HasCapability(RoleAdmin, CapabilityAdminBackupsOperate) ||
		!HasCapability(RoleAdmin, CapabilityAdminSettingsLimited) ||
		!HasCapability(RoleOwner, CapabilityAdminDevicesRead) ||
		!HasCapability(RoleAdmin, CapabilityAdminDevicesRead) ||
		HasCapability(RoleUser, CapabilityAdminDevicesRead) ||
		HasCapability(RoleUser, CapabilityConsoleLogin) {
		t.Fatal("role capability matrix does not match the RBAC policy")
	}
	if len(CapabilitiesForRole("unknown")) != 0 {
		t.Fatal("unknown role received capabilities")
	}
	for _, role := range []string{RoleOwner, RoleAdmin, RoleUser} {
		for _, privateCapability := range []Capability{
			"location.private.read",
			"place.private.read",
		} {
			if HasCapability(role, privateCapability) {
				t.Fatalf("role %q received private capability %q", role, privateCapability)
			}
		}
	}
	for _, allowed := range []struct {
		actor, target, next string
	}{
		{RoleOwner, RoleUser, RoleAdmin},
		{RoleOwner, RoleAdmin, RoleUser},
	} {
		if !CanChangeRole(allowed.actor, allowed.target, allowed.next) {
			t.Fatalf("allowed role transition rejected: %+v", allowed)
		}
	}
	for _, denied := range []struct {
		actor, target, next string
	}{
		{RoleAdmin, RoleUser, RoleAdmin},
		{RoleUser, RoleUser, RoleAdmin},
		{RoleOwner, RoleOwner, RoleAdmin},
		{RoleOwner, RoleUser, RoleOwner},
		{RoleOwner, RoleAdmin, RoleAdmin},
	} {
		if CanChangeRole(denied.actor, denied.target, denied.next) {
			t.Fatalf("forbidden role transition accepted: %+v", denied)
		}
	}
}

func TestAdminDeviceCursorMustBeCanonicalSHA256Hex(t *testing.T) {
	if !ValidAdminDeviceCursor("") || !ValidAdminDeviceCursor(strings.Repeat("a", 64)) {
		t.Fatal("empty or canonical SHA-256 cursor rejected")
	}
	for _, cursor := range []string{
		strings.Repeat("A", 64),
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
		strings.Repeat("g", 64),
	} {
		if ValidAdminDeviceCursor(cursor) {
			t.Fatalf("non-canonical cursor accepted: %q", cursor)
		}
	}
}

func TestOwnerRoleChangeInvalidatesTargetSessionsAndAdminCannotChangeRoles(t *testing.T) {
	repository := newMemoryRepository()
	service := testService(repository)
	ctx := context.Background()
	owner, err := service.Register(ctx, "synthetic-owner", "synthetic owner password", "Synthetic Owner", "")
	if err != nil {
		t.Fatal(err)
	}
	ownerCredentials := repository.users["synthetic-owner"]
	ownerCredentials.Role = RoleOwner
	repository.users["synthetic-owner"] = ownerCredentials

	target, err := service.Register(ctx, "target", "synthetic target password", "Synthetic Target", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.Register(ctx, "other", "synthetic other password", "Synthetic Other", "")
	if err != nil {
		t.Fatal(err)
	}
	ownerPair, err := service.Login(ctx, "synthetic-owner", "synthetic owner password")
	if err != nil {
		t.Fatal(err)
	}
	ownerPrincipal, err := service.Authenticate(ctx, ownerPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	targetPair, err := service.Login(ctx, "target", "synthetic target password")
	if err != nil {
		t.Fatal(err)
	}
	targetPrincipal, err := service.Authenticate(ctx, targetPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = service.ChangeUserRole(ctx, targetPrincipal, other.ID, RoleAdmin); !errors.Is(err, ErrForbidden) {
		t.Fatalf("User role change was not denied: %v", err)
	}
	updated, err := service.ChangeUserRole(ctx, ownerPrincipal, target.ID, RoleAdmin)
	if err != nil || updated.Role != RoleAdmin {
		t.Fatalf("Owner promotion failed: role=%q err=%v", updated.Role, err)
	}
	if _, err = service.Authenticate(ctx, targetPair.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("role promotion left old access token valid: %v", err)
	}
	if _, err = service.Refresh(ctx, targetPair.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("role promotion left old refresh token valid: %v", err)
	}
	adminPair, err := service.Login(ctx, "target", "synthetic target password")
	if err != nil {
		t.Fatal(err)
	}
	adminPrincipal, err := service.Authenticate(ctx, adminPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	adminProfile, err := service.Profile(ctx, adminPrincipal)
	if err != nil || adminProfile.Role != RoleAdmin ||
		!HasCapability(adminProfile.Role, CapabilityAdminOverviewRead) ||
		HasCapability(adminProfile.Role, CapabilityAdminRolesManage) {
		t.Fatalf("Admin profile capabilities incorrect: %+v err=%v", adminProfile, err)
	}
	if _, err = service.ChangeUserRole(ctx, adminPrincipal, other.ID, RoleAdmin); !errors.Is(err, ErrForbidden) {
		t.Fatalf("Admin role change was not denied: %v", err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, owner.ID, RoleUser); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Owner self-demotion was not rejected: %v", err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, target.ID, RoleOwner); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Owner assignment to another user was not rejected: %v", err)
	}

	demoted, err := service.ChangeUserRole(ctx, ownerPrincipal, target.ID, RoleUser)
	if err != nil || demoted.Role != RoleUser {
		t.Fatalf("Owner demotion failed: role=%q err=%v", demoted.Role, err)
	}
	if _, err = service.Authenticate(ctx, adminPair.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("role demotion left old access token valid: %v", err)
	}
	if _, err = service.Refresh(ctx, adminPair.RefreshToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("role demotion left old refresh token valid: %v", err)
	}
	if err = service.Logout(ctx, ownerPrincipal); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, other.ID, RoleAdmin); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked Owner session changed a role: %v", err)
	}
}

func TestRegistrationPolicyAndLoginLimiter(t *testing.T) {
	repository := newMemoryRepository()
	inviteService := NewService(repository, ServiceConfig{RegistrationMode: RegistrationInviteOnly, RegistrationInviteCode: "synthetic-invite"})
	ctx := context.Background()
	if _, err := inviteService.Register(ctx, "user-a", "long synthetic password", "A", "wrong"); !errors.Is(err, ErrRegistrationDenied) {
		t.Fatalf("wrong invite accepted: %v", err)
	}
	if _, err := inviteService.Register(ctx, "user-a", "long synthetic password", "A", "synthetic-invite"); err != nil {
		t.Fatalf("configured invite rejected: %v", err)
	}
	disabledService := NewService(repository, ServiceConfig{RegistrationMode: RegistrationDisabled})
	if _, err := disabledService.Register(ctx, "user-b", "long synthetic password", "B", ""); !errors.Is(err, ErrRegistrationDenied) {
		t.Fatalf("disabled registration accepted: %v", err)
	}

	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(2, time.Minute, func() time.Time { return now })
	for attempt := 0; attempt < 2; attempt++ {
		if !limiter.allow("person") {
			t.Fatalf("attempt %d unexpectedly denied", attempt+1)
		}
	}
	if limiter.allow("person") {
		t.Fatal("third login attempt must be denied")
	}
	if !limiter.allow("other") {
		t.Fatal("rate limit should be per normalized email")
	}
	limiter.clear("person")
	if !limiter.allow("person") {
		t.Fatal("successful login should clear the account bucket")
	}
	now = now.Add(time.Minute)
	if !limiter.allow("third") {
		t.Fatal("expired buckets should be reclaimed")
	}
}

func TestLoginLimiterConcurrentAttemptsStayBounded(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(5, 15*time.Minute, func() time.Time { return now })
	var allowed atomic.Int32
	var wait sync.WaitGroup
	for attempt := 0; attempt < 64; attempt++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if limiter.allow("person") {
				allowed.Add(1)
			}
		}()
	}
	wait.Wait()
	if allowed.Load() != 5 {
		t.Fatalf("concurrent login attempts allowed=%d, want 5", allowed.Load())
	}
}
