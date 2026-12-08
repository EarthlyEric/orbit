package admin

import (
	"context"
	"time"
)

const (
	OnlineDeviceWindow  = 2 * time.Minute
	LocationCountWindow = 5 * time.Minute
)

type OverviewCounts struct {
	ActiveDevices    int64
	LocationIngest5m int64
}

type Overview struct {
	ActiveDevices    int64     `json:"active_devices"`
	WSConnections    int64     `json:"ws_connections"`
	LocationIngest5m int64     `json:"location_ingest_5m"`
	GeneratedAt      time.Time `json:"generated_at"`
}

type OverviewRepository interface {
	AdminOverviewCounts(context.Context, time.Time, time.Time) (OverviewCounts, error)
}

type OverviewService struct {
	repository      OverviewRepository
	connectionCount func() int
	now             func() time.Time
}

func NewOverviewService(
	repository OverviewRepository,
	connectionCount func() int,
	now func() time.Time,
) *OverviewService {
	if connectionCount == nil {
		connectionCount = func() int { return 0 }
	}
	if now == nil {
		now = time.Now
	}
	return &OverviewService{
		repository:      repository,
		connectionCount: connectionCount,
		now:             now,
	}
}

func (s *OverviewService) Overview(ctx context.Context) (Overview, error) {
	now := s.now().UTC()
	counts, err := s.repository.AdminOverviewCounts(
		ctx,
		now.Add(-OnlineDeviceWindow),
		now.Add(-LocationCountWindow),
	)
	if err != nil {
		return Overview{}, err
	}
	connections := s.connectionCount()
	if connections < 0 {
		connections = 0
	}
	return Overview{
		ActiveDevices:    counts.ActiveDevices,
		WSConnections:    int64(connections),
		LocationIngest5m: counts.LocationIngest5m,
		GeneratedAt:      now,
	}, nil
}
