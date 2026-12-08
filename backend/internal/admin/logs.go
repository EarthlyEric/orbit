package admin

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultAdminLogCapacity = 500

var ErrInvalidAdminLogsQuery = errors.New("invalid admin logs query")

var safeLogEventCodes = map[string]string{
	"Orbit Server started":                      "server.started",
	"request completed":                         "http.request.completed",
	"invalid configuration":                     "server.startup.failed",
	"database initialization failed":            "server.startup.failed",
	"migration failed":                          "server.startup.failed",
	"Owner bootstrap state unavailable":         "server.startup.failed",
	"Console origin unavailable":                "server.startup.failed",
	"MFA encryption key unavailable":            "server.startup.failed",
	"instance identity unavailable":             "server.startup.failed",
	"invalid redis configuration":               "server.startup.failed",
	"realtime broker configuration unavailable": "server.startup.failed",
	"expired session cleanup failed":            "auth.session_cleanup.failed",
	"realtime outbox processing failed":         "realtime.outbox.failed",
	"realtime cleanup failed":                   "realtime.cleanup.failed",
	"server stopped unexpectedly":               "server.stopped_unexpectedly",
	"shutdown failed":                           "server.shutdown.failed",
}

// LogEntry deliberately exposes an event code instead of the original message
// or attributes. Raw slog records remain available only to the deployment's
// stdout sink.
type LogEntry struct {
	ID         string    `json:"id"`
	EventCode  string    `json:"event_code"`
	Level      string    `json:"level"`
	OccurredAt time.Time `json:"occurred_at"`
	DurationMS *int64    `json:"duration_ms,omitempty"`
	sequence   uint64
}

type LogsPage struct {
	Status     string     `json:"status"`
	Items      []LogEntry `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

type storedLogEntry struct {
	sequence uint64
	entry    LogEntry
}

// LogStore retains only a bounded, allowlisted event feed in process memory.
// Entries are lost on restart and must not be treated as durable monitoring.
type LogStore struct {
	mu       sync.RWMutex
	capacity int
	nextID   uint64
	entries  []storedLogEntry
}

func NewLogStore(capacity int) *LogStore {
	if capacity < 1 {
		capacity = 1
	}
	return &LogStore{capacity: capacity}
}

func (s *LogStore) record(record slog.Record) {
	eventCode, allowed := safeLogEventCodes[record.Message]
	if !allowed {
		return
	}
	at := record.Time
	if at.IsZero() {
		at = time.Now()
	}
	entry := LogEntry{
		EventCode:  eventCode,
		Level:      safeLevel(record.Level),
		OccurredAt: at.UTC(),
	}
	if eventCode == "http.request.completed" {
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "duration_ms" && attr.Value.Kind() == slog.KindInt64 {
				value := attr.Value.Int64()
				if value >= 0 && value <= 600_000 {
					entry.DurationMS = &value
				}
			}
			return true
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	entry.ID = strconv.FormatUint(s.nextID, 10)
	entry.sequence = s.nextID
	s.entries = append(s.entries, storedLogEntry{sequence: s.nextID, entry: entry})
	if len(s.entries) > s.capacity {
		copy(s.entries, s.entries[len(s.entries)-s.capacity:])
		s.entries = s.entries[:s.capacity]
	}
}

func safeLevel(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return "error"
	case level >= slog.LevelWarn:
		return "warn"
	case level >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}

// SafeLogHandler tees ordinary structured logs to the configured deployment
// sink and stores only explicitly allowlisted event codes in the admin feed.
type SafeLogHandler struct {
	next  slog.Handler
	store *LogStore
}

func NewSafeLogHandler(next slog.Handler, store *LogStore) *SafeLogHandler {
	if next == nil {
		next = slog.NewJSONHandler(io.Discard, nil)
	}
	if store == nil {
		store = NewLogStore(DefaultAdminLogCapacity)
	}
	return &SafeLogHandler{next: next, store: store}
}

func (h *SafeLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *SafeLogHandler) Handle(ctx context.Context, record slog.Record) error {
	err := h.next.Handle(ctx, record)
	h.store.record(record)
	return err
}

func (h *SafeLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &SafeLogHandler{next: h.next.WithAttrs(attrs), store: h.store}
}

func (h *SafeLogHandler) WithGroup(name string) slog.Handler {
	return &SafeLogHandler{next: h.next.WithGroup(name), store: h.store}
}

// AdminLogStore exposes the sanitized in-memory store to the HTTP router.
func (h *SafeLogHandler) AdminLogStore() *LogStore {
	return h.store
}

type LogsService struct {
	store *LogStore
}

func NewLogsService(store *LogStore) *LogsService {
	return &LogsService{store: store}
}

func (s *LogsService) List(ctx context.Context, limit int, cursor string) (LogsPage, error) {
	if err := ctx.Err(); err != nil {
		return LogsPage{}, err
	}
	if limit < 1 || limit > 100 || !validAdminLogsCursor(cursor) {
		return LogsPage{}, ErrInvalidAdminLogsQuery
	}
	if s == nil || s.store == nil {
		return LogsPage{Status: "not_configured", Items: []LogEntry{}, NextCursor: nil}, nil
	}

	before := uint64(0)
	if cursor != "" {
		before, _ = strconv.ParseUint(cursor, 10, 64)
	}
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()

	items := make([]LogEntry, 0, limit)
	hasMore := false
	for index := len(s.store.entries) - 1; index >= 0; index-- {
		stored := s.store.entries[index]
		if cursor != "" && stored.sequence >= before {
			continue
		}
		if len(items) == limit {
			hasMore = true
			break
		}
		items = append(items, stored.entry)
	}
	var nextCursor *string
	if hasMore && len(items) > 0 {
		value := items[len(items)-1].ID
		nextCursor = &value
	}
	return LogsPage{Status: "configured", Items: items, NextCursor: nextCursor}, nil
}

func validAdminLogsCursor(cursor string) bool {
	if cursor == "" {
		return true
	}
	if cursor[0] == '0' || strings.Trim(cursor, "0123456789") != "" {
		return false
	}
	value, err := strconv.ParseUint(cursor, 10, 64)
	return err == nil && value > 0
}
