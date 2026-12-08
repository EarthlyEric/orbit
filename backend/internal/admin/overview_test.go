package admin

import (
	"context"
	"testing"
	"time"
)

type fakeOverviewRepository struct {
	counts      OverviewCounts
	onlineSince time.Time
	ingestSince time.Time
	err         error
}

func (r *fakeOverviewRepository) AdminOverviewCounts(
	_ context.Context,
	onlineSince, ingestSince time.Time,
) (OverviewCounts, error) {
	r.onlineSince = onlineSince
	r.ingestSince = ingestSince
	return r.counts, r.err
}

func TestOverviewUsesBoundedAggregateWindowsAndReportsGeneratedTime(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.FixedZone("test", 3600))
	repository := &fakeOverviewRepository{
		counts: OverviewCounts{ActiveDevices: 3, LocationIngest5m: 17},
	}
	service := NewOverviewService(repository, func() int { return 2 }, func() time.Time { return now })

	got, err := service.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	expectedNow := now.UTC()
	if !got.GeneratedAt.Equal(expectedNow) ||
		got.ActiveDevices != 3 || got.WSConnections != 2 || got.LocationIngest5m != 17 {
		t.Fatalf("overview = %+v", got)
	}
	if !repository.onlineSince.Equal(expectedNow.Add(-OnlineDeviceWindow)) ||
		!repository.ingestSince.Equal(expectedNow.Add(-LocationCountWindow)) {
		t.Fatalf("aggregate windows = online:%s ingest:%s", repository.onlineSince, repository.ingestSince)
	}
}
