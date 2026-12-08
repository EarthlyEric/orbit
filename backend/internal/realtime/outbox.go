package realtime

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"
)

var ErrOutboxLeaseLost = errors.New("realtime outbox lease lost")

type OutboxEvent struct {
	EventID        string    `json:"event_id"`
	EventType      string    `json:"event_type"`
	OwnerID        string    `json:"owner_id"`
	ViewerID       *string   `json:"viewer_id,omitempty"`
	NotificationID string    `json:"notification_id,omitempty"`
	GrantRevision  *int64    `json:"grant_revision,omitempty"`
	InstanceID     string    `json:"instance_id"`
	CreatedAt      time.Time `json:"created_at"`
	Attempts       int       `json:"-"`
}

type OutboxRepository interface {
	ClaimRealtimeOutbox(context.Context, time.Time, time.Time, int) ([]OutboxEvent, error)
	MarkRealtimeOutboxPublished(context.Context, string, time.Time) error
	ReleaseRealtimeOutbox(context.Context, string, time.Time) error
	CleanupRealtimeData(context.Context, time.Time) error
}

type Publisher interface {
	Publish(context.Context, OutboxEvent) error
}

type OutboxWorker struct {
	repository OutboxRepository
	publisher  Publisher
	instanceID string
	logger     *slog.Logger
	now        func() time.Time
}

func NewOutboxWorker(repository OutboxRepository, publisher Publisher, instanceID string, logger *slog.Logger, now func() time.Time) *OutboxWorker {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &OutboxWorker{repository: repository, publisher: publisher, instanceID: instanceID, logger: logger, now: now}
}

func (w *OutboxWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	cleanup := time.NewTicker(time.Hour)
	defer ticker.Stop()
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.ProcessOnce(ctx); err != nil {
				w.logger.Warn("realtime outbox processing failed")
			}
		case <-cleanup.C:
			if err := w.repository.CleanupRealtimeData(ctx, w.now().UTC()); err != nil {
				w.logger.Warn("realtime cleanup failed")
			}
		}
	}
}

func (w *OutboxWorker) ProcessOnce(ctx context.Context) error {
	if w.repository == nil || w.publisher == nil {
		return ErrUnavailable
	}
	now := w.now().UTC()
	events, err := w.repository.ClaimRealtimeOutbox(ctx, now, now.Add(30*time.Second), 64)
	if err != nil {
		return err
	}
	var firstErr error
	for _, event := range events {
		event.InstanceID = w.instanceID
		if err = w.publisher.Publish(ctx, event); err != nil {
			attempt := event.Attempts
			if attempt < 1 {
				attempt = 1
			}
			delay := time.Duration(math.Min(float64(time.Minute), float64(time.Second)*math.Pow(2, float64(min(attempt, 6)))))
			if releaseErr := w.repository.ReleaseRealtimeOutbox(ctx, event.EventID, now.Add(delay)); releaseErr != nil && firstErr == nil {
				firstErr = releaseErr
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err = w.repository.MarkRealtimeOutboxPublished(ctx, event.EventID, w.now().UTC()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
