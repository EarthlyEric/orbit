package postgres

import (
	"context"
	"embed"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct{ Pool *pgxpool.Pool }

type migration struct {
	version  int
	upFile   string
	downFile string
}

var migrationFiles = []migration{
	{version: 1, upFile: "migrations/001_instance.up.sql", downFile: "migrations/001_instance.down.sql"},
	{version: 2, upFile: "migrations/002_auth.up.sql", downFile: "migrations/002_auth.down.sql"},
	{version: 3, upFile: "migrations/003_owner_bootstrap.up.sql", downFile: "migrations/003_owner_bootstrap.down.sql"},
	{version: 4, upFile: "migrations/004_admin_console_sessions.up.sql", downFile: "migrations/004_admin_console_sessions.down.sql"},
	{version: 5, upFile: "migrations/005_social_graph.up.sql", downFile: "migrations/005_social_graph.down.sql"},
	{version: 6, upFile: "migrations/006_admin_elevation.up.sql", downFile: "migrations/006_admin_elevation.down.sql"},
	{version: 7, upFile: "migrations/007_latest_locations.up.sql", downFile: "migrations/007_latest_locations.down.sql"},
	{version: 8, upFile: "migrations/008_realtime_outbox.up.sql", downFile: "migrations/008_realtime_outbox.down.sql"},
	{version: 9, upFile: "migrations/009_admin_audit.up.sql", downFile: "migrations/009_admin_audit.down.sql"},
	{version: 10, upFile: "migrations/010_admin_user_status_audit.up.sql", downFile: "migrations/010_admin_user_status_audit.down.sql"},
	{version: 11, upFile: "migrations/011_location_history.up.sql", downFile: "migrations/011_location_history.down.sql"},
	{version: 12, upFile: "migrations/012_places_notifications.up.sql", downFile: "migrations/012_places_notifications.down.sql"},
	{version: 13, upFile: "migrations/013_push_subscriptions.up.sql", downFile: "migrations/013_push_subscriptions.down.sql"},
	{version: 14, upFile: "migrations/014_server_settings.up.sql", downFile: "migrations/014_server_settings.down.sql"},
	{version: 15, upFile: "migrations/015_registration_invitations.up.sql", downFile: "migrations/015_registration_invitations.down.sql"},
	{version: 16, upFile: "migrations/016_push_delivery_queue.up.sql", downFile: "migrations/016_push_delivery_queue.down.sql"},
	{version: 17, upFile: "migrations/017_registration_policy.up.sql", downFile: "migrations/017_registration_policy.down.sql"},
	{version: 18, upFile: "migrations/018_username_identity.up.sql", downFile: "migrations/018_username_identity.down.sql"},
	{version: 19, upFile: "migrations/019_recovery_codes.up.sql", downFile: "migrations/019_recovery_codes.down.sql"},
	{version: 20, upFile: "migrations/020_password_reset_codes.up.sql", downFile: "migrations/020_password_reset_codes.down.sql"},
	{version: 21, upFile: "migrations/021_owner_host_recovery.up.sql", downFile: "migrations/021_owner_host_recovery.down.sql"},
	{version: 22, upFile: "migrations/022_recovery_protections.up.sql", downFile: "migrations/022_recovery_protections.down.sql"},
	{version: 23, upFile: "migrations/023_device_links.up.sql", downFile: "migrations/023_device_links.down.sql"},
}

func (s Store) Migrate(ctx context.Context, down bool) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024001)"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version integer PRIMARY KEY)"); err != nil {
		return err
	}
	if down {
		var version int
		if err = tx.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version); err != nil {
			return err
		}
		if version == 0 {
			return tx.Commit(ctx)
		}
		file, ok := migrationFor(version)
		if !ok {
			return errors.New("unknown migration version")
		}
		sql, readErr := migrations.ReadFile(file.downFile)
		if readErr != nil {
			return errors.New("migration file unavailable")
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM schema_migrations WHERE version=$1", version); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	var current int
	if err = tx.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil {
		return err
	}
	if current > migrationFiles[len(migrationFiles)-1].version {
		return errors.New("database schema is newer than this server")
	}
	for _, file := range migrationFiles {
		var exists bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)", file.version).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		var laterExists bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version>$1)", file.version).Scan(&laterExists); err != nil {
			return err
		}
		if laterExists {
			return errors.New("database migration history is not sequential")
		}
		sql, readErr := migrations.ReadFile(file.upFile)
		if readErr != nil {
			return errors.New("migration file unavailable")
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", file.version); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func migrationFor(version int) (migration, bool) {
	for _, file := range migrationFiles {
		if file.version == version {
			return file, true
		}
	}
	return migration{}, false
}

func (s Store) InstanceID(ctx context.Context) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, "SELECT instance_id::text FROM server_instance WHERE singleton=true").Scan(&id)
	if err != nil || id == "" {
		return "", errors.New("instance identity unavailable")
	}
	return id, nil
}
