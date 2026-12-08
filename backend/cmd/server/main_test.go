package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/observability"
)

func TestRetentionCleanupLoopRecordsBoundedFailureAndStops(t *testing.T) {
	var logOutput bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logOutput, nil))
	metrics := observability.NewMetrics()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0

	runRetentionCleanupLoop(
		ctx,
		"location_records",
		time.Millisecond,
		time.Second,
		func(context.Context) error {
			calls++
			cancel()
			return errors.New("synthetic-secret-dsn")
		},
		metrics,
		logger,
	)

	if calls != 1 {
		t.Fatalf("cleanup calls = %d, want 1", calls)
	}
	if got := metrics.PrometheusText(); !strings.Contains(
		got,
		`orbit_retention_cleanup_total{cleanup_job="location_records",result="failure"} 1`,
	) {
		t.Fatalf("failure counter missing:\n%s", got)
	}
	if strings.Contains(logOutput.String(), "synthetic-secret-dsn") {
		t.Fatalf("cleanup logged raw error: %s", logOutput.String())
	}
	if !strings.Contains(logOutput.String(), `"job":"location_records"`) ||
		!strings.Contains(logOutput.String(), `"result":"failure"`) {
		t.Fatalf("bounded cleanup log fields missing: %s", logOutput.String())
	}
}

func TestRetentionCleanupOnceRecordsSuccess(t *testing.T) {
	metrics := observability.NewMetrics()
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	runRetentionCleanupOnce(
		context.Background(),
		"sessions",
		time.Second,
		func(context.Context) error { return nil },
		metrics,
		logger,
	)
	if got := metrics.PrometheusText(); !strings.Contains(
		got,
		`orbit_retention_cleanup_total{cleanup_job="sessions",result="success"} 1`,
	) {
		t.Fatalf("success counter missing:\n%s", got)
	}
}
