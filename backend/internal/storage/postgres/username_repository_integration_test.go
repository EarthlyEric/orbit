package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

func TestUsernameIdentityIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return now },
	})
	password := "synthetic username password"

	user, err := service.Register(ctx, "Synthetic.User", password, "Synthetic User", "")
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "synthetic.user" {
		t.Fatalf("username not normalized: %+v", user)
	}
	var email *string
	if err = pool.QueryRow(ctx, "SELECT email::text FROM users WHERE id=$1::uuid", user.ID).Scan(&email); err != nil || email != nil {
		t.Fatalf("registration must not store email: %v %v", email, err)
	}
	if _, err = service.Register(ctx, "SYNTHETIC.USER", password, "Dup", ""); !errors.Is(err, auth.ErrUsernameUnavailable) {
		t.Fatalf("case-insensitive duplicate: %v", err)
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO users (username, password_hash, display_name)
		VALUES ('Upper.Case', 'argon-placeholder', 'Bypass')`); err == nil {
		t.Fatal("database accepted an un-normalized username")
	}

	pair, err := service.Login(ctx, "synthetic.user", password)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := service.Authenticate(ctx, pair.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := service.Profile(ctx, principal)
	if err != nil || profile.Username != "synthetic.user" || !profile.UsernameConfirmed {
		t.Fatalf("profile: %+v %v", profile, err)
	}

	if _, err = service.ChangeUsername(ctx, principal, "wrong password value", "renamed"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong current password: %v", err)
	}
	renamed, err := service.ChangeUsername(ctx, principal, password, "renamed")
	if err != nil || renamed.Username != "renamed" {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	if _, err = service.ChangeUsername(ctx, principal, password, "renamed-again"); !errors.Is(err, auth.ErrUsernameChangeTooSoon) {
		t.Fatalf("second rename within 30 days: %v", err)
	}
	if _, err = service.Register(ctx, "synthetic.user", password, "Squatter", ""); !errors.Is(err, auth.ErrUsernameUnavailable) {
		t.Fatalf("retired username must not be reusable: %v", err)
	}
	if _, err = service.Login(ctx, "synthetic.user", password); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old username still logs in: %v", err)
	}

	// After 30 days the account may return to its own retired name.
	now = now.Add(31 * 24 * time.Hour)
	back, err := service.ChangeUsername(ctx, principal, password, "synthetic.user")
	if err != nil || back.Username != "synthetic.user" {
		t.Fatalf("return to own retired name: %+v %v", back, err)
	}

	// A second account cannot take a name the first one retired.
	other, err := service.Register(ctx, "other-user", password, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	otherPair, err := service.Login(ctx, "other-user", password)
	if err != nil {
		t.Fatal(err)
	}
	otherPrincipal, err := service.Authenticate(ctx, otherPair.AccessToken)
	if err != nil || otherPrincipal.UserID != other.ID {
		t.Fatalf("other principal: %v", err)
	}
	if _, err = service.ChangeUsername(ctx, otherPrincipal, password, "renamed"); !errors.Is(err, auth.ErrUsernameUnavailable) {
		t.Fatalf("other account claimed retired name: %v", err)
	}
	if _, err = service.ChangeUsername(ctx, otherPrincipal, password, "admin"); !errors.Is(err, auth.ErrUsernameUnavailable) {
		t.Fatalf("reserved rename: %v", err)
	}
}

func TestUsernameConcurrentRegistrationIntegration(t *testing.T) {
	store, _, ctx := isolatedAuthStore(t)
	const attempts = 6
	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.CreateUser(ctx, "race-name", "argon-placeholder", "Race")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	created := 0
	for err := range results {
		switch {
		case err == nil:
			created++
		case !errors.Is(err, auth.ErrUsernameUnavailable):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if created != 1 {
		t.Fatalf("created %d accounts for one username", created)
	}
}

func TestMigration018BackfillsLegacyEmailAccountsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthPool(t)
	if err := migrateTo(ctx, store, 17); err != nil {
		t.Fatal(err)
	}
	legacy := []string{
		"alice@example.invalid",
		"Alice@other.invalid", // case-insensitive collision with the first
		"admin@example.invalid",
		"a@example.invalid",
		"x..y++z@example.invalid",
		"averyveryveryveryverylongemaillocalpart@example.invalid",
	}
	legacyPassword := "synthetic legacy password"
	legacyHash, err := auth.HashPassword(legacyPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range legacy {
		if _, err := pool.Exec(ctx, `
			INSERT INTO users (email, password_hash, display_name)
			VALUES ($1, $2, 'Legacy')`, email, legacyHash); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"alice@example.invalid":   "alice",
		"alice@other.invalid":     "alice-2",
		"admin@example.invalid":   "admin-2",
		"a@example.invalid":       "usera",
		"x..y++z@example.invalid": "x-y-z",
		"averyveryveryveryverylongemaillocalpart@example.invalid": "averyveryveryveryverylonge",
	}
	for email, username := range want {
		var got string
		var confirmed bool
		if err := pool.QueryRow(ctx,
			"SELECT username::text, username_confirmed FROM users WHERE email=$1::citext", email,
		).Scan(&got, &confirmed); err != nil {
			t.Fatal(err)
		}
		if got != username || confirmed {
			t.Fatalf("%s backfilled to %q confirmed=%v, want %q unconfirmed", email, got, confirmed, username)
		}
	}

	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	if _, err := service.Login(ctx, "Alice@Example.invalid", legacyPassword); err != nil {
		t.Fatalf("legacy email login during transition: %v", err)
	}
	if _, err := service.Login(ctx, "alice-2", legacyPassword); err != nil {
		t.Fatalf("backfilled username login: %v", err)
	}

	// Rolling back is refused once an email-less account exists.
	if _, err := store.CreateUser(ctx, "new-style", "argon-placeholder", "New"); err != nil {
		t.Fatal(err)
	}
	if err := migrateTo(ctx, store, 18); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, true); err == nil {
		t.Fatal("018 down must refuse to drop usernames of email-less accounts")
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE email IS NULL"); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, true); err != nil {
		t.Fatalf("018 down: %v", err)
	}
	var usernameRemoved bool
	if err := pool.QueryRow(ctx, `
		SELECT NOT EXISTS (
		  SELECT 1 FROM information_schema.columns
		  WHERE table_schema=current_schema() AND table_name='users' AND column_name='username'
		)`).Scan(&usernameRemoved); err != nil || !usernameRemoved {
		t.Fatalf("018 down left username: %v %v", usernameRemoved, err)
	}
}

// migrateTo applies migrations up to and including version.
func migrateTo(ctx context.Context, store Store, version int) error {
	if err := store.Migrate(ctx, false); err != nil {
		return err
	}
	for {
		var current int
		if err := store.Pool.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil {
			return err
		}
		if current <= version {
			return nil
		}
		if err := store.Migrate(ctx, true); err != nil {
			return err
		}
	}
}
