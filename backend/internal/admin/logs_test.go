package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLogsServiceStoresOnlyAllowlistedFieldsAndPaginates(t *testing.T) {
	store := NewLogStore(8)
	var output bytes.Buffer
	logger := slog.New(NewSafeLogHandler(slog.NewTextHandler(&output, nil), store))
	logger.Info("Orbit Server started")
	logger.Info("request completed", "duration_ms", int64(23), "access_token", "synthetic-secret")
	logger.Warn("realtime outbox processing failed", "error", "private database detail")
	logger.Error("unknown message containing private data", "email", "person@example.invalid")

	service := NewLogsService(store)
	page, err := service.List(context.Background(), 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if page.Status != "configured" || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("unexpected first log page: %+v", page)
	}
	if page.Items[0].EventCode != "realtime.outbox.failed" || page.Items[0].Level != "warn" {
		t.Fatalf("unexpected newest log event: %+v", page.Items[0])
	}
	if page.Items[1].EventCode != "http.request.completed" ||
		page.Items[1].DurationMS == nil || *page.Items[1].DurationMS != 23 {
		t.Fatalf("unexpected request log event: %+v", page.Items[1])
	}
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"synthetic-secret",
		"private database detail",
		"unknown message containing private data",
		"person@example.invalid",
		"access_token",
	} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("admin logs response contains %q: %s", forbidden, encoded)
		}
	}

	older, err := service.List(context.Background(), 2, *page.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(older.Items) != 1 || older.Items[0].EventCode != "server.started" || older.NextCursor != nil {
		t.Fatalf("unexpected older log page: %+v", older)
	}
}

func TestLogsServiceIsBoundedAndHonorsContext(t *testing.T) {
	store := NewLogStore(2)
	logger := slog.New(NewSafeLogHandler(slog.NewTextHandler(&bytes.Buffer{}, nil), store))
	logger.Info("Orbit Server started")
	logger.Warn("realtime outbox processing failed")
	logger.Error("shutdown failed")

	page, err := NewLogsService(store).List(context.Background(), 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].EventCode != "server.shutdown.failed" {
		t.Fatalf("bounded log retention failed: %+v", page.Items)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewLogsService(store).List(ctx, 10, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query error = %v, want context.Canceled", err)
	}
}

func TestLogsServiceReportsUnconfiguredWhenNoSafeSinkIsInstalled(t *testing.T) {
	page, err := NewLogsService(nil).List(context.Background(), 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if page.Status != "not_configured" || len(page.Items) != 0 || page.NextCursor != nil {
		t.Fatalf("unexpected unconfigured log response: %+v", page)
	}
	if page.Items == nil {
		t.Fatal("items must be an empty array, not null")
	}
}

func TestLogsServiceRejectsInvalidCursorAndLimit(t *testing.T) {
	service := NewLogsService(NewLogStore(4))
	for _, query := range []struct {
		limit  int
		cursor string
	}{
		{limit: 0},
		{limit: 101},
		{limit: 10, cursor: "0"},
		{limit: 10, cursor: "01"},
		{limit: 10, cursor: "1x"},
		{limit: 10, cursor: "18446744073709551616"},
	} {
		if _, err := service.List(context.Background(), query.limit, query.cursor); !errors.Is(err, ErrInvalidAdminLogsQuery) {
			t.Errorf("List(%d, %q) error = %v, want ErrInvalidAdminLogsQuery", query.limit, query.cursor, err)
		}
	}
}

func TestSafeLogHandlerUsesRecordTimestamp(t *testing.T) {
	store := NewLogStore(2)
	handler := NewSafeLogHandler(slog.NewTextHandler(&bytes.Buffer{}, nil), store)
	record := slog.NewRecord(time.Date(2026, 11, 25, 0, 0, 0, 0, time.FixedZone("local", 3600)), slog.LevelInfo, "Orbit Server started", 0)
	if err := handler.Handle(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	page, err := NewLogsService(store).List(context.Background(), 10, "")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 24, 23, 0, 0, 0, time.UTC)
	if len(page.Items) != 1 || !page.Items[0].OccurredAt.Equal(want) {
		t.Fatalf("stored event time = %+v, want %s", page.Items, want)
	}
}
