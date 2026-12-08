package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAuthRepositoryRotationReplayLogoutIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return time.Now().UTC() },
	})

	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	email := fmt.Sprintf("synthetic-%s", hex.EncodeToString(random))
	password := "synthetic integration password"
	user, err := service.Register(ctx, email, password, "Synthetic Integration", "")
	if err != nil {
		t.Fatal(err)
	}
	if user.Role != "user" || user.Status != "active" {
		t.Fatalf("registration role/status invariant: %+v", user)
	}

	var storedPasswordHash string
	if err = pool.QueryRow(ctx, "SELECT password_hash FROM users WHERE id=$1::uuid", user.ID).Scan(&storedPasswordHash); err != nil {
		t.Fatal(err)
	}
	if storedPasswordHash == password || strings.Contains(storedPasswordHash, password) || !strings.HasPrefix(storedPasswordHash, "$argon2id$") {
		t.Fatal("database does not contain only an Argon2id password hash")
	}

	pair, err := service.Login(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}
	if len(pair.AccessToken) != 43 || len(pair.RefreshToken) != 43 || pair.AccessToken == pair.RefreshToken {
		t.Fatal("unexpected opaque token format")
	}
	assertOnlyHashStored := func(column, token string) {
		t.Helper()
		digest := sha256.Sum256([]byte(token))
		var stored string
		query := fmt.Sprintf("SELECT %s FROM sessions WHERE user_id=$1::uuid ORDER BY created_at DESC LIMIT 1", column)
		if scanErr := pool.QueryRow(ctx, query, user.ID).Scan(&stored); scanErr != nil {
			t.Fatal(scanErr)
		}
		if stored == token || stored != hex.EncodeToString(digest[:]) {
			t.Fatalf("%s token is not stored as its SHA-256 hash", column)
		}
	}
	assertOnlyHashStored("access_hash", pair.AccessToken)
	assertOnlyHashStored("refresh_hash", pair.RefreshToken)

	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil || principal.UserID != user.ID {
		t.Fatalf("access token authentication: %+v, %v", principal, err)
	}
	var fixedSessionExpiry time.Time
	if err = pool.QueryRow(ctx, "SELECT expires_at FROM sessions WHERE id=$1::uuid", principal.SessionID).Scan(&fixedSessionExpiry); err != nil {
		t.Fatal(err)
	}
	rotated, err := service.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.RefreshToken == pair.RefreshToken || rotated.AccessToken == pair.AccessToken {
		t.Fatal("refresh token rotation did not replace both tokens")
	}
	var rotatedSessionExpiry time.Time
	if err = pool.QueryRow(ctx, "SELECT expires_at FROM sessions WHERE id=$1::uuid", principal.SessionID).Scan(&rotatedSessionExpiry); err != nil {
		t.Fatal(err)
	}
	if !rotatedSessionExpiry.Equal(fixedSessionExpiry) {
		t.Fatalf("refresh extended fixed session expiry: before=%s after=%s", fixedSessionExpiry, rotatedSessionExpiry)
	}
	assertOnlyHashStored("access_hash", rotated.AccessToken)
	assertOnlyHashStored("refresh_hash", rotated.RefreshToken)
	var historyCount int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM session_refresh_history WHERE session_id=$1::uuid", principal.SessionID).Scan(&historyCount); err != nil || historyCount != 1 {
		t.Fatalf("refresh history count=%d err=%v", historyCount, err)
	}
	if _, err = service.Refresh(ctx, pair.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("reused refresh token was not rejected: %v", err)
	}
	var revoked bool
	var eventCount int
	if err = pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM sessions WHERE id=$1::uuid", principal.SessionID).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("refresh reuse did not revoke the session: revoked=%v err=%v", revoked, err)
	}
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM auth_security_events WHERE user_id=$1::uuid AND event_type='refresh_token_reuse'", user.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("refresh reuse risk event count=%d err=%v", eventCount, err)
	}
	if _, err = service.Authenticate(ctx, rotated.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("replay did not revoke rotated access token: %v", err)
	}

	freshPair, err := service.Login(ctx, email, password)
	if err != nil {
		t.Fatal(err)
	}
	freshPrincipal, err := service.Authenticate(ctx, freshPair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.Logout(ctx, freshPrincipal); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, freshPair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("logout did not immediately revoke access: %v", err)
	}

	if _, err = pool.Exec(ctx, "UPDATE users SET auth_revision=auth_revision+1 WHERE id=$1::uuid", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Authenticate(ctx, freshPair.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("session revision change did not invalidate access: %v", err)
	}
	if _, err = pool.Exec(ctx, `
		UPDATE sessions
		SET expires_at=now()-interval '1 day',
		    access_expires_at=now()-interval '1 day'
		WHERE user_id=$1::uuid`, user.ID); err != nil {
		t.Fatal(err)
	}
	if err = service.CleanupExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		table string
		query string
	}{
		{"sessions", "SELECT count(*) FROM sessions WHERE user_id=$1::uuid"},
		{"session_refresh_history", "SELECT count(*) FROM session_refresh_history"},
		{"auth_security_events", "SELECT count(*) FROM auth_security_events WHERE user_id=$1::uuid"},
	} {
		var rows int
		if check.table == "session_refresh_history" {
			err = pool.QueryRow(ctx, check.query).Scan(&rows)
		} else {
			err = pool.QueryRow(ctx, check.query, user.ID).Scan(&rows)
		}
		if err != nil {
			t.Fatal(err)
		}
		if rows != 0 {
			t.Fatalf("expired session cleanup retained %d rows in %s", rows, check.table)
		}
	}
}

func TestDevicePrimaryAndSessionOwnershipConstraintsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	firstUser, err := store.CreateUser(ctx, "first", "argon-placeholder", "First")
	if err != nil {
		t.Fatal(err)
	}
	secondUser, err := store.CreateUser(ctx, "second", "argon-placeholder", "Second")
	if err != nil {
		t.Fatal(err)
	}
	var firstDeviceID string
	if err = pool.QueryRow(ctx, `
		INSERT INTO devices (user_id, name, platform, is_primary)
		VALUES ($1::uuid, 'Synthetic Device', 'android', true)
		RETURNING id::text`, firstUser.ID).Scan(&firstDeviceID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO devices (user_id, name, platform)
		VALUES ($1::uuid, 'Synthetic Device', 'ios')`, firstUser.ID); err == nil {
		t.Fatal("unsupported device platform was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23514" {
			t.Fatalf("unexpected device-platform constraint error: %v", err)
		}
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO devices (user_id, name, platform)
		VALUES ($1::uuid, repeat('x', 81), 'android')`, firstUser.ID); err == nil {
		t.Fatal("device name longer than the API contract was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23514" {
			t.Fatalf("unexpected device-name constraint error: %v", err)
		}
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO devices (user_id, name, platform, is_primary)
		VALUES ($1::uuid, 'Second Synthetic Device', 'android', true)`, firstUser.ID); err == nil {
		t.Fatal("two active primary devices were accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23505" {
			t.Fatalf("unexpected primary-device constraint error: %v", err)
		}
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO sessions (
			user_id, device_id, access_hash, refresh_hash, access_expires_at,
			expires_at, last_used_at, auth_revision
		) VALUES ($1::uuid, $2::uuid, 'access-hash', 'refresh-hash', now()+interval '15 minutes',
		         now()+interval '30 days', now(), 0)`, secondUser.ID, firstDeviceID); err == nil {
		t.Fatal("a session was allowed to bind another user's device")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23503" {
			t.Fatalf("unexpected device ownership constraint error: %v", err)
		}
	}
}

func TestOwnerRoleChangesRevokeTargetSessionsAndIncrementRevisionIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	key := make([]byte, 32)
	secret := make([]byte, auth.TOTPSecretSize)
	passwordHash, err := auth.HashPassword("synthetic owner integration password")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(
		ctx, "owner-rbac", passwordHash, "Synthetic Owner",
		secret, key, now.Unix()/30, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
	})
	target, err := service.Register(
		ctx, "target-rbac", "synthetic target password", "Synthetic Target", "",
	)
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.Register(
		ctx, "other-rbac", "synthetic other password", "Synthetic Other", "",
	)
	if err != nil {
		t.Fatal(err)
	}

	ownerTokens, err := service.Login(ctx, "owner-rbac", "synthetic owner integration password")
	if err != nil {
		t.Fatal(err)
	}
	ownerPrincipal, err := service.Authenticate(ctx, ownerTokens.AccessToken)
	if err != nil || ownerPrincipal.UserID != owner.ID {
		t.Fatalf("Owner authentication failed: principal=%+v err=%v", ownerPrincipal, err)
	}
	ownerProfile, err := service.Profile(ctx, ownerPrincipal)
	if err != nil || !auth.HasCapability(ownerProfile.Role, auth.CapabilityAdminRolesManage) {
		t.Fatalf("Owner profile omitted role-management capability: %+v err=%v", ownerProfile, err)
	}

	targetTokens, err := service.Login(ctx, "target-rbac", "synthetic target password")
	if err != nil {
		t.Fatal(err)
	}
	targetPrincipal, err := service.Authenticate(ctx, targetTokens.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	userProfile, err := service.Profile(ctx, targetPrincipal)
	if err != nil || userProfile.Role != auth.RoleUser || len(userProfile.Capabilities) != 0 {
		t.Fatalf("User profile must not receive admin capabilities: %+v err=%v", userProfile, err)
	}
	if _, err = service.ChangeUserRole(ctx, targetPrincipal, other.ID, auth.RoleAdmin); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("User role change was not denied: %v", err)
	}

	promoted, err := service.ChangeUserRole(ctx, ownerPrincipal, target.ID, auth.RoleAdmin)
	if err != nil || promoted.Role != auth.RoleAdmin {
		t.Fatalf("Owner promotion failed: role=%q err=%v", promoted.Role, err)
	}
	if _, err = service.Authenticate(ctx, targetTokens.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("promotion left old access token valid: %v", err)
	}
	if _, err = service.Refresh(ctx, targetTokens.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("promotion left old refresh token valid: %v", err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, owner.ID, auth.RoleUser); !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("Owner self-demotion was not rejected: %v", err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, other.ID, auth.RoleOwner); !errors.Is(err, auth.ErrInvalidInput) {
		t.Fatalf("assigning another Owner was not rejected: %v", err)
	}

	adminTokens, err := service.Login(ctx, "target-rbac", "synthetic target password")
	if err != nil {
		t.Fatal(err)
	}
	adminPrincipal, err := service.Authenticate(ctx, adminTokens.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	adminProfile, err := service.Profile(ctx, adminPrincipal)
	if err != nil || adminProfile.Role != auth.RoleAdmin ||
		!auth.HasCapability(adminProfile.Role, auth.CapabilityAdminOverviewRead) ||
		auth.HasCapability(adminProfile.Role, auth.CapabilityAdminRolesManage) {
		t.Fatalf("Admin capabilities incorrect: %+v err=%v", adminProfile, err)
	}
	if _, err = service.ChangeUserRole(ctx, adminPrincipal, other.ID, auth.RoleAdmin); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("Admin role change was not denied: %v", err)
	}

	demoted, err := service.ChangeUserRole(ctx, ownerPrincipal, target.ID, auth.RoleUser)
	if err != nil || demoted.Role != auth.RoleUser {
		t.Fatalf("Owner demotion failed: role=%q err=%v", demoted.Role, err)
	}
	if _, err = service.Authenticate(ctx, adminTokens.AccessToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("demotion left old access token valid: %v", err)
	}
	if _, err = service.Refresh(ctx, adminTokens.RefreshToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("demotion left old refresh token valid: %v", err)
	}

	var revision int64
	var revokedSessions int
	if err = pool.QueryRow(ctx, `
		SELECT users.auth_revision,
		       count(*) FILTER (WHERE revoked_at IS NOT NULL)::integer
		FROM users
		JOIN sessions ON sessions.user_id=users.id
		WHERE users.id=$1::uuid
		GROUP BY users.auth_revision`, target.ID,
	).Scan(&revision, &revokedSessions); err != nil {
		t.Fatal(err)
	}
	if revision != 2 || revokedSessions != 2 {
		t.Fatalf("role changes did not atomically revise/revoke sessions: revision=%d revoked=%d", revision, revokedSessions)
	}
	if err = service.Logout(ctx, ownerPrincipal); err != nil {
		t.Fatal(err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, other.ID, auth.RoleAdmin); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("revoked Owner session changed a role: %v", err)
	}
}

func isolatedAuthStore(t *testing.T) (Store, *pgxpool.Pool, context.Context) {
	t.Helper()
	store, pool, ctx := isolatedAuthPool(t)
	if err := store.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	return store, pool, ctx
}

func isolatedAuthPool(t *testing.T) (Store, *pgxpool.Pool, context.Context) {
	t.Helper()
	dsn := os.Getenv("ORBIT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ORBIT_TEST_DATABASE_URL missing: isolated disposable PostGIS integration database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 8)
	if _, err = rand.Read(suffix); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	schema := "auth_test_" + hex.EncodeToString(suffix)
	if _, err = adminPool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	extensionTx, err := adminPool.Begin(ctx)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	if _, err = extensionTx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024001)"); err == nil {
		_, err = extensionTx.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS postgis WITH SCHEMA public")
	}
	if err == nil {
		_, err = extensionTx.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public")
	}
	if err != nil {
		_ = extensionTx.Rollback(ctx)
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	if err = extensionTx.Commit(ctx); err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
	})
	return Store{Pool: pool}, pool, ctx
}
