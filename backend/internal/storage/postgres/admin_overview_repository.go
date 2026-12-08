package postgres

import (
	"context"
	"time"

	"example.com/orbit/backend/internal/admin"
)

// AdminOverviewCounts returns only aggregate counts; it never selects location data.
func (s Store) AdminOverviewCounts(
	ctx context.Context,
	onlineSince, ingestSince time.Time,
) (admin.OverviewCounts, error) {
	var counts admin.OverviewCounts
	err := s.Pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM devices
			 WHERE status='active' AND last_seen_at >= $1),
			(SELECT count(*) FROM location_ingest_dedup
			 WHERE received_at >= $2)`,
		onlineSince.UTC(), ingestSince.UTC(),
	).Scan(&counts.ActiveDevices, &counts.LocationIngest5m)
	if err != nil {
		return admin.OverviewCounts{}, err
	}
	return counts, nil
}
