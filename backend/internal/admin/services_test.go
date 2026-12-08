package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestServicesSnapshotReportsDependencyStatusWithoutProbeErrors(t *testing.T) {
	checkedAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	service := NewServicesService(
		func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				return errors.New("database probe has no bounded deadline")
			}
			return nil
		},
		func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				return errors.New("Redis probe has no bounded deadline")
			}
			return errors.New("redis://private:password@synthetic-host")
		},
		func() time.Time { return checkedAt },
	)

	snapshot := service.Snapshot(context.Background())
	if len(snapshot.Items) != 3 {
		t.Fatalf("service count=%d, want API, Postgres and Redis", len(snapshot.Items))
	}
	want := []ServiceStatus{
		{Name: "api", Status: "healthy", UpdatedAt: checkedAt},
		{Name: "postgres", Status: "healthy", UpdatedAt: checkedAt},
		{Name: "redis", Status: "down", UpdatedAt: checkedAt},
	}
	for index := range want {
		if snapshot.Items[index] != want[index] {
			t.Fatalf("service status[%d]=%+v, want %+v", index, snapshot.Items[index], want[index])
		}
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "password") {
		t.Fatalf("snapshot exposed dependency error: %s", encoded)
	}
}

func TestServicesSnapshotTreatsMissingProbesAsDown(t *testing.T) {
	snapshot := NewServicesService(nil, nil, nil).Snapshot(context.Background())
	if len(snapshot.Items) != 3 ||
		snapshot.Items[0].Status != "healthy" ||
		snapshot.Items[1].Status != "down" ||
		snapshot.Items[2].Status != "down" {
		t.Fatalf("nil probe statuses=%+v", snapshot.Items)
	}
}
