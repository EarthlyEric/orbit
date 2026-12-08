package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run only against an explicitly supplied disposable PostGIS database.
func TestInstanceMigrationPersistenceIntegration(t *testing.T) {
	dsn := os.Getenv("ORBIT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ORBIT_TEST_DATABASE_URL missing: disposable PostGIS integration database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := Store{pool}
	if err = s.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	first, err := s.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	second, err := s.InstanceID(ctx)
	if err != nil || first != second {
		t.Fatalf("repeat migration changed identity: %v", err)
	}
	restarted, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	third, err := (Store{restarted}).InstanceID(ctx)
	if err != nil || first != third {
		t.Fatalf("connection restart changed identity: %v", err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO server_instance(singleton) VALUES(false)"); err == nil {
		t.Fatal("second instance row accepted")
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var deviceLinkSchemaRemoved bool
	if err = pool.QueryRow(ctx,
		"SELECT to_regclass(current_schema() || '.device_link_requests') IS NULL",
	).Scan(&deviceLinkSchemaRemoved); err != nil || !deviceLinkSchemaRemoved {
		t.Fatalf("migration 023 rollback left device_link_requests: removed=%v err=%v", deviceLinkSchemaRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var protectionSchemaRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT NOT EXISTS (
		  SELECT 1 FROM information_schema.columns
		  WHERE table_schema=current_schema()
		    AND ((table_name='users' AND column_name='recovered_at')
		      OR (table_name='sessions' AND column_name='revoked_reason'))
		)`,
	).Scan(&protectionSchemaRemoved); err != nil || !protectionSchemaRemoved {
		t.Fatalf("migration 022 rollback left recovery protection columns: removed=%v err=%v", protectionSchemaRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var mfaResetActionAllowed bool
	if err = pool.QueryRow(ctx, `
		SELECT position('auth.mfa_reset' IN pg_get_constraintdef(c.oid)) > 0
		FROM pg_constraint c
		JOIN pg_class t ON t.oid=c.conrelid
		WHERE t.relname='admin_audit_events' AND t.relnamespace=current_schema()::regnamespace
		  AND c.conname='admin_audit_events_action_check'`,
	).Scan(&mfaResetActionAllowed); err != nil || mfaResetActionAllowed {
		t.Fatalf("migration 021 rollback still allows auth.mfa_reset: allowed=%v err=%v", mfaResetActionAllowed, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var resetSchemaRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.password_reset_codes') IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM information_schema.columns
		     WHERE table_schema=current_schema()
		       AND table_name='sharing_grants' AND column_name='pause_reason'
		   )`,
	).Scan(&resetSchemaRemoved); err != nil || !resetSchemaRemoved {
		t.Fatalf("migration 020 rollback left reset/pause schema: removed=%v err=%v", resetSchemaRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var recoveryTableRemoved bool
	if err = pool.QueryRow(ctx,
		"SELECT to_regclass(current_schema() || '.account_recovery_codes') IS NULL",
	).Scan(&recoveryTableRemoved); err != nil || !recoveryTableRemoved {
		t.Fatalf("migration 019 rollback left recovery codes: removed=%v err=%v", recoveryTableRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var usernameColumnRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT NOT EXISTS (
		  SELECT 1 FROM information_schema.columns
		  WHERE table_schema=current_schema() AND table_name='users' AND column_name='username'
		) AND to_regclass(current_schema() || '.retired_usernames') IS NULL`,
	).Scan(&usernameColumnRemoved); err != nil || !usernameColumnRemoved {
		t.Fatalf("migration 018 rollback left username state: removed=%v err=%v", usernameColumnRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var policyColumnRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT NOT EXISTS (
		  SELECT 1 FROM information_schema.columns
		  WHERE table_schema=current_schema()
		    AND table_name='server_settings'
		    AND column_name='invitation_creators'
		)`,
	).Scan(&policyColumnRemoved); err != nil || !policyColumnRemoved {
		t.Fatalf("migration 017 rollback left registration policy column: removed=%v err=%v", policyColumnRemoved, err)
	}
	// Roll back push delivery queue, invitations, server settings, push subscriptions,
	// M5 Places/notifications, M4 history, M3 user-status/audit, M2 realtime/location,
	// and M1 additions before migration 004.
	for range 12 {
		if err = s.Migrate(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	var settingsRemoved bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass(current_schema() || '.server_settings') IS NULL").Scan(&settingsRemoved); err != nil || !settingsRemoved {
		t.Fatalf("migration 014 rollback left server settings: removed=%v err=%v", settingsRemoved, err)
	}
	var invitationTablesRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.registration_invitations') IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM information_schema.columns
		     WHERE table_schema=current_schema()
		       AND table_name='users'
		       AND column_name='can_invite_users'
		   )`,
	).Scan(&invitationTablesRemoved); err != nil || !invitationTablesRemoved {
		t.Fatalf("migration 015 rollback left invitation schema: removed=%v err=%v", invitationTablesRemoved, err)
	}
	var pushTablesRemoved bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass(current_schema() || '.push_subscriptions') IS NULL").Scan(&pushTablesRemoved); err != nil || !pushTablesRemoved {
		t.Fatalf("migration 013 rollback left push subscription schema: removed=%v err=%v", pushTablesRemoved, err)
	}
	var placeTablesRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.places') IS NULL
		   AND to_regclass(current_schema() || '.place_memberships') IS NULL
		   AND to_regclass(current_schema() || '.geofence_subscriptions') IS NULL
		   AND to_regclass(current_schema() || '.notifications') IS NULL
		   AND to_regclass(current_schema() || '.sos_events') IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM information_schema.columns
		     WHERE table_schema=current_schema()
		       AND table_name='realtime_outbox'
		       AND column_name='notification_id'
		   )`,
	).Scan(&placeTablesRemoved); err != nil || !placeTablesRemoved {
		t.Fatalf("migration 012 rollback left Place/notification schema: removed=%v err=%v", placeTablesRemoved, err)
	}
	var historyTablesRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.location_samples') IS NULL
		   AND to_regclass(current_schema() || '.history_preferences') IS NULL
		   AND to_regclass(current_schema() || '.trips') IS NULL`,
	).Scan(&historyTablesRemoved); err != nil || !historyTablesRemoved {
		t.Fatalf("migration 011 rollback left history tables: removed=%v err=%v", historyTablesRemoved, err)
	}
	var auditTableRemoved bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass(current_schema() || '.admin_audit_events') IS NULL").Scan(&auditTableRemoved); err != nil || !auditTableRemoved {
		t.Fatalf("migration 009 rollback left admin audit table: removed=%v err=%v", auditTableRemoved, err)
	}
	var realtimeTablesRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.realtime_tickets') IS NULL
		   AND to_regclass(current_schema() || '.realtime_outbox') IS NULL
	`).Scan(&realtimeTablesRemoved); err != nil || !realtimeTablesRemoved {
		t.Fatalf("migration 008 rollback left realtime tables: removed=%v err=%v", realtimeTablesRemoved, err)
	}
	var locationTablesRemoved bool
	if err = pool.QueryRow(ctx, `
		SELECT to_regclass(current_schema() || '.latest_locations') IS NULL
		   AND to_regclass(current_schema() || '.location_ingest_dedup') IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM information_schema.columns
		     WHERE table_schema=current_schema()
		       AND table_name='devices'
		       AND column_name='last_location_ingest_at'
		   )`,
	).Scan(&locationTablesRemoved); err != nil || !locationTablesRemoved {
		t.Fatalf("migration 007 rollback left location schema: removed=%v err=%v", locationTablesRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var adminTablesRemoved bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass(current_schema() || '.admin_sessions') IS NULL").Scan(&adminTablesRemoved); err != nil || !adminTablesRemoved {
		t.Fatalf("migration 004 rollback left Console session table: removed=%v err=%v", adminTablesRemoved, err)
	}
	if err = pool.QueryRow(ctx, "SELECT to_regclass(current_schema() || '.user_mfa_credentials') IS NOT NULL").Scan(&adminTablesRemoved); err != nil || !adminTablesRemoved {
		t.Fatalf("migration 004 rollback removed Owner MFA table: present=%v err=%v", adminTablesRemoved, err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	var authTablesRemoved bool
	if err = pool.QueryRow(ctx, "SELECT to_regclass('user_mfa_credentials') IS NULL").Scan(&authTablesRemoved); err != nil || !authTablesRemoved {
		t.Fatalf("migration 003 rollback left MFA table: removed=%v err=%v", authTablesRemoved, err)
	}
	if _, err = s.InstanceID(ctx); err != nil {
		t.Fatalf("rolling back migration 003 removed the M0 instance identity: %v", err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, "SELECT to_regclass('users') IS NULL").Scan(&authTablesRemoved); err != nil || !authTablesRemoved {
		t.Fatalf("migration 002 rollback left auth tables: removed=%v err=%v", authTablesRemoved, err)
	}
	if _, err = s.InstanceID(ctx); err != nil {
		t.Fatalf("rolling back migration 002 removed the M0 instance identity: %v", err)
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.InstanceID(ctx); err == nil {
		t.Fatal("missing identity must fail closed")
	}
	if err = s.Migrate(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	last, err := s.InstanceID(ctx)
	if err != nil || last == first {
		t.Fatal("fresh installation must receive a different identity")
	}
}
