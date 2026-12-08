package postgres

import (
	"context"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAdminOverviewCountsUseOnlineAndFiveMinuteWindowsIntegration(t *testing.T) {
	store, pool, ctx := isolatedAuthStore(t)
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
	})
	defer service.Close()
	user, _ := testAccount(t, service, ctx, "overview")
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	onlineDevice := insertAdminOverviewDevice(t, pool, ctx, user.ID, now.Add(-time.Minute), "active")
	insertAdminOverviewDevice(t, pool, ctx, user.ID, now.Add(-3*time.Minute), "active")
	insertAdminOverviewDevice(t, pool, ctx, user.ID, now, "revoked")
	for _, receivedAt := range []time.Time{
		now.Add(-time.Minute),
		now.Add(-4 * time.Minute),
		now.Add(-6 * time.Minute),
	} {
		if _, err := pool.Exec(ctx, `
			INSERT INTO location_ingest_dedup
				(device_id, owner_id, client_event_id, recorded_at, received_at)
			VALUES ($1::uuid, $2::uuid, gen_random_uuid(), $3, $4)`,
			onlineDevice, user.ID, receivedAt, receivedAt,
		); err != nil {
			t.Fatal(err)
		}
	}

	got, err := store.AdminOverviewCounts(ctx, now.Add(-2*time.Minute), now.Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.ActiveDevices != 1 || got.LocationIngest5m != 2 {
		t.Fatalf("aggregate counts = %+v, want online=1 ingest=2", got)
	}
}

func insertAdminOverviewDevice(
	t *testing.T,
	pool *pgxpool.Pool,
	ctx context.Context,
	userID string,
	lastSeen time.Time,
	status string,
) string {
	t.Helper()
	var deviceID string
	err := pool.QueryRow(ctx, `
		INSERT INTO devices (user_id, name, platform, status, last_seen_at)
		VALUES ($1::uuid, 'Synthetic overview device', 'android', $2, $3)
		RETURNING id::text`,
		userID, status, lastSeen,
	).Scan(&deviceID)
	if err != nil {
		t.Fatal(err)
	}
	return deviceID
}
