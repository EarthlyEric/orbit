package postgres

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestOwnerBootstrapIsOneTimeAndProtectsTheLastActiveOwnerIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	key := bytes.Repeat([]byte{0x4a}, 32)
	defer clear(key)
	secret := bytes.Repeat([]byte{0x37}, auth.TOTPSecretSize)
	defer clear(secret)
	now := time.Now().UTC()
	step := now.Unix() / 30
	passwordHash, err := auth.HashPassword("synthetic owner integration password")
	if err != nil {
		t.Fatal(err)
	}
	initialized, err := store.OwnerInitialized(ctx)
	if err != nil || initialized {
		t.Fatalf("fresh database should be eligible for bootstrap: initialized=%v err=%v", initialized, err)
	}

	owner, err := store.InitializeOwner(
		ctx,
		"synthetic-owner",
		passwordHash,
		"Synthetic Owner",
		secret,
		key,
		step,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if owner.Role != "owner" || owner.Status != "active" {
		t.Fatalf("unexpected bootstrapped identity: role=%q status=%q", owner.Role, owner.Status)
	}
	initialized, err = store.OwnerInitialized(ctx)
	if err != nil || !initialized {
		t.Fatalf("bootstrap state was not committed: initialized=%v err=%v", initialized, err)
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("valid MFA encryption key was rejected: %v", err)
	}
	wrongKey := bytes.Repeat([]byte{0x5b}, 32)
	defer clear(wrongKey)
	if err = store.ValidateMFAEncryptionKey(ctx, wrongKey); err == nil || err.Error() != "MFA encryption key unavailable" {
		t.Fatalf("wrong MFA key did not fail closed: %v", err)
	}

	var ciphertext []byte
	var storedStep int64
	if err = pool.QueryRow(ctx, `
		SELECT totp_secret_ciphertext, last_used_step
		FROM user_mfa_credentials WHERE user_id=$1::uuid`, owner.ID,
	).Scan(&ciphertext, &storedStep); err != nil {
		t.Fatal(err)
	}
	defer clear(ciphertext)
	if len(ciphertext) != 48 || bytes.Contains(ciphertext, secret) || storedStep != step {
		t.Fatal("MFA enrollment was not stored as authenticated ciphertext with replay step")
	}

	if _, err = store.InitializeOwner(
		ctx, "second-owner", passwordHash, "Second Owner", secret, key, step, now,
	); !errors.Is(err, auth.ErrOwnerAlreadyInitialized) {
		t.Fatalf("a second bootstrap succeeded: %v", err)
	}
	if _, err = pool.Exec(ctx, `
		INSERT INTO users (username, password_hash, display_name, role, status)
		VALUES ('second-owner', 'argon-placeholder', 'Second Owner', 'owner', 'active')`); err == nil {
		t.Fatal("a second active Owner was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.Code != "23505" {
			t.Fatalf("second active Owner failed for an unexpected reason: %v", err)
		}
	}

	ordinaryUser, err := store.CreateUser(ctx, "user", "argon-placeholder", "Ordinary User")
	if err != nil || ordinaryUser.Role != "user" {
		t.Fatalf("ordinary account did not remain a User: role=%q err=%v", ordinaryUser.Role, err)
	}

	for _, operation := range []struct {
		name string
		sql  string
	}{
		{name: "suspend", sql: "UPDATE users SET status='suspended' WHERE id=$1::uuid"},
		{name: "demote", sql: "UPDATE users SET role='user' WHERE id=$1::uuid"},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if _, operationErr := pool.Exec(ctx, operation.sql, owner.ID); operationErr == nil {
				t.Fatal("last active Owner mutation was accepted")
			} else {
				var postgresError *pgconn.PgError
				if !errors.As(operationErr, &postgresError) ||
					postgresError.Code != "23514" ||
					postgresError.ConstraintName != "users_exactly_one_active_owner" {
					t.Fatalf("last active Owner mutation failed for an unexpected reason: %v", operationErr)
				}
			}
			var stillActive bool
			if scanErr := pool.QueryRow(ctx,
				"SELECT status='active' AND role='owner' FROM users WHERE id=$1::uuid", owner.ID,
			).Scan(&stillActive); scanErr != nil || !stillActive {
				t.Fatalf("rejected mutation changed the Owner: active=%v err=%v", stillActive, scanErr)
			}
		})
	}

	if _, err = pool.Exec(ctx,
		"DELETE FROM user_mfa_credentials WHERE user_id=$1::uuid", owner.ID,
	); err == nil {
		t.Fatal("removing the active Owner MFA credential was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) ||
			postgresError.Code != "23514" ||
			postgresError.ConstraintName != "active_owner_mfa_required" {
			t.Fatalf("MFA removal failed for an unexpected reason: %v", err)
		}
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("rejected MFA removal altered the Owner credential: %v", err)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "DELETE FROM user_mfa_credentials WHERE user_id=$1::uuid", owner.ID); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "DELETE FROM users WHERE id=$1::uuid", owner.ID); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err == nil {
		t.Fatal("deleting the last active Owner was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) ||
			postgresError.Code != "23514" ||
			postgresError.ConstraintName != "users_exactly_one_active_owner" {
			t.Fatalf("last Owner deletion failed for an unexpected reason: %v", err)
		}
	}

	if _, err = pool.Exec(ctx, `
		UPDATE owner_bootstrap_state
		SET initialized_at=NULL WHERE singleton=true`); err == nil {
		t.Fatal("Owner bootstrap state reset was accepted")
	} else {
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) ||
			postgresError.ConstraintName != "owner_bootstrap_state_immutable" {
			t.Fatalf("bootstrap reset failed for an unexpected reason: %v", err)
		}
	}
	// Migration 018 refuses to roll back while email-less accounts exist;
	// give the synthetic rows a legacy email as an operator would.
	if _, err = pool.Exec(ctx, `
		UPDATE users SET email = username::text || '@example.invalid' WHERE email IS NULL`); err != nil {
		t.Fatal(err)
	}
	// M1/M2/M3/M4/M5 add migrations after the admin-session migration;
	// roll them back first so this assertion still targets migration 004.
	for range len(migrationFiles) - 4 {
		if err = store.Migrate(ctx, true); err != nil {
			t.Fatalf("M1 migration rollback should succeed before migration004: %v", err)
		}
	}
	if err = store.Migrate(ctx, true); err != nil {
		t.Fatalf("migration004 rollback should retain Owner MFA: %v", err)
	}
	var adminSessionsMissing bool
	if err = pool.QueryRow(ctx,
		"SELECT to_regclass(current_schema() || '.admin_sessions') IS NULL",
	).Scan(&adminSessionsMissing); err != nil || !adminSessionsMissing {
		t.Fatalf("migration004 rollback retained admin session table: missing=%v err=%v", adminSessionsMissing, err)
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("migration004 rollback altered the Owner MFA credential: %v", err)
	}
	if err = store.Migrate(ctx, true); err == nil {
		t.Fatal("migration rollback removed MFA protections after Owner initialization")
	}
	if err = store.ValidateMFAEncryptionKey(ctx, key); err != nil {
		t.Fatalf("rejected rollback altered the Owner MFA credential: %v", err)
	}
	var schemaVersion int
	if err = pool.QueryRow(ctx, "SELECT max(version) FROM schema_migrations").Scan(&schemaVersion); err != nil || schemaVersion != 3 {
		t.Fatalf("rejected rollback changed migration version: version=%d err=%v", schemaVersion, err)
	}
}

func TestOwnerBootstrapMigrationRejectsAnUnenrolledExistingOwnerIntegration(t *testing.T) {
	dsn := os.Getenv("ORBIT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ORBIT_TEST_DATABASE_URL missing: isolated disposable PostGIS integration database required")
	}
	store, pool, ctx := isolatedAuthPool(t)
	if _, err := pool.Exec(ctx, "CREATE TABLE schema_migrations (version integer PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	for _, file := range migrationFiles[:2] {
		sql, err := migrations.ReadFile(file.upFile)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", file.version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (email, password_hash, display_name, role, status)
		VALUES ('legacy-owner@example.invalid', 'argon-placeholder', 'Legacy Owner', 'owner', 'active')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, false); err == nil {
		t.Fatal("Owner without enrolled MFA passed the RBAC-01 migration")
	}
	var currentVersion int
	if err := pool.QueryRow(ctx, "SELECT max(version) FROM schema_migrations").Scan(&currentVersion); err != nil || currentVersion != 2 {
		t.Fatalf("failed migration changed schema version: version=%d err=%v", currentVersion, err)
	}
	var bootstrapTableMissing bool
	if err := pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.owner_bootstrap_state') IS NULL`,
	).Scan(&bootstrapTableMissing); err != nil || !bootstrapTableMissing {
		t.Fatalf("failed migration partially created bootstrap state: missing=%v err=%v", bootstrapTableMissing, err)
	}
}
