package notification

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"
)

const (
	pushDeliveryBatchSize = 64
	pushDeliveryLease     = 30 * time.Second
	pushDeliveryMaxTries  = 5
)

type PushWorker struct {
	queue         PushDeliveryQueue
	adapter       PushAdapter
	recordFailure func()
	logger        *slog.Logger
	now           func() time.Time
}

func NewPushWorker(
	queue PushDeliveryQueue,
	adapter PushAdapter,
	recordFailure func(),
	logger *slog.Logger,
	now func() time.Time,
) *PushWorker {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &PushWorker{
		queue:         queue,
		adapter:       adapter,
		recordFailure: recordFailure,
		logger:        logger,
		now:           now,
	}
}

func (w *PushWorker) Run(ctx context.Context) {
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
				w.logger.Warn("push delivery processing failed")
			}
		case <-cleanup.C:
			if w.queue != nil {
				if err := w.queue.CleanupPushDeliveries(ctx, w.now().UTC()); err != nil {
					w.logger.Warn("push delivery cleanup failed")
				}
			}
		}
	}
}

func (w *PushWorker) ProcessOnce(ctx context.Context) error {
	if w.queue == nil || w.adapter == nil {
		return errors.New("push delivery worker unavailable")
	}
	now := w.now().UTC()
	deliveries, err := w.queue.ClaimPushDeliveries(ctx, now, now.Add(pushDeliveryLease), pushDeliveryBatchSize)
	if err != nil {
		return err
	}
	var firstErr error
	for _, delivery := range deliveries {
		sendErr := w.adapter.SendNotificationID(ctx, delivery.RecipientID, delivery.NotificationID)
		if sendErr != nil {
			if w.recordFailure != nil {
				w.recordFailure()
			}
			terminal, next := nextPushAttempt(now, delivery)
			if releaseErr := w.queue.ReleasePushDelivery(ctx, delivery.NotificationID, next, terminal); releaseErr != nil && firstErr == nil {
				firstErr = releaseErr
			}
			if firstErr == nil {
				firstErr = sendErr
			}
			continue
		}
		if completeErr := w.queue.CompletePushDelivery(ctx, delivery.NotificationID, now); completeErr != nil && firstErr == nil {
			firstErr = completeErr
		}
	}
	return firstErr
}

func nextPushAttempt(now time.Time, delivery PushDelivery) (bool, time.Time) {
	if delivery.Attempts < 1 {
		delivery.Attempts = 1
	}
	if delivery.Attempts >= pushDeliveryMaxTries || !delivery.ExpiresAt.After(now) {
		return true, now
	}
	seconds := math.Pow(2, float64(delivery.Attempts-1))
	delay := time.Duration(seconds * float64(time.Second))
	if delay > time.Minute {
		delay = time.Minute
	}
	next := now.Add(delay)
	if !next.Before(delivery.ExpiresAt) {
		return true, now
	}
	return false, next
}
