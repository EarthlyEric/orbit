package admin

import (
	"context"
	"sync"
	"time"
)

const serviceProbeTimeout = 2 * time.Second

type DependencyProbe func(context.Context) error

type ServiceStatus struct {
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ServicesSnapshot struct {
	Items []ServiceStatus `json:"items"`
}

type ServicesService struct {
	database DependencyProbe
	redis    DependencyProbe
	now      func() time.Time
}

func NewServicesService(database, redis DependencyProbe, now func() time.Time) *ServicesService {
	if now == nil {
		now = time.Now
	}
	return &ServicesService{database: database, redis: redis, now: now}
}

func (s *ServicesService) Snapshot(ctx context.Context) ServicesSnapshot {
	checkedAt := s.now().UTC()
	items := []ServiceStatus{
		{Name: "api", Status: "healthy", UpdatedAt: checkedAt},
		{Name: "postgres", Status: "down", UpdatedAt: checkedAt},
		{Name: "redis", Status: "down", UpdatedAt: checkedAt},
	}

	probes := []struct {
		index int
		check DependencyProbe
	}{
		{index: 1, check: s.database},
		{index: 2, check: s.redis},
	}
	probeCtx, cancel := context.WithTimeout(ctx, serviceProbeTimeout)
	defer cancel()

	type result struct {
		index   int
		healthy bool
	}
	results := make(chan result, len(probes))
	var workers sync.WaitGroup
	for _, probe := range probes {
		workers.Add(1)
		go func(index int, check DependencyProbe) {
			defer workers.Done()
			if check == nil {
				results <- result{index: index, healthy: false}
				return
			}
			results <- result{index: index, healthy: check(probeCtx) == nil}
		}(probe.index, probe.check)
	}
	workers.Wait()
	close(results)
	for result := range results {
		if result.healthy {
			items[result.index].Status = "healthy"
		}
	}

	return ServicesSnapshot{Items: items}
}
