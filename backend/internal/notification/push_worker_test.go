package notification

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakePushQueue struct {
	deliveries []PushDelivery
	released   []struct {
		id     string
		next   time.Time
		failed bool
	}
	completed []string
	enqueued  []struct {
		recipientID    string
		notificationID string
	}
}

func (q *fakePushQueue) EnqueuePushDelivery(_ context.Context, recipientID, notificationID string, _ time.Time) error {
	q.enqueued = append(q.enqueued, struct {
		recipientID    string
		notificationID string
	}{recipientID: recipientID, notificationID: notificationID})
	return nil
}

func (q *fakePushQueue) ClaimPushDeliveries(context.Context, time.Time, time.Time, int) ([]PushDelivery, error) {
	deliveries := q.deliveries
	q.deliveries = nil
	return deliveries, nil
}

func (q *fakePushQueue) CompletePushDelivery(_ context.Context, notificationID string, _ time.Time) error {
	q.completed = append(q.completed, notificationID)
	return nil
}

func (q *fakePushQueue) ReleasePushDelivery(_ context.Context, notificationID string, next time.Time, failed bool) error {
	q.released = append(q.released, struct {
		id     string
		next   time.Time
		failed bool
	}{id: notificationID, next: next, failed: failed})
	return nil
}

func (*fakePushQueue) CleanupPushDeliveries(context.Context, time.Time) error { return nil }

func (*fakePushQueue) PushQueueDepth(context.Context, time.Time) (int, error) { return 0, nil }

func TestPushWorkerRetriesWithBoundedBackoff(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	queue := &fakePushQueue{deliveries: []PushDelivery{{
		NotificationID: "c72afe01-00b0-4000-8000-000000000002",
		RecipientID:    viewerID,
		Attempts:       1,
		ExpiresAt:      now.Add(time.Hour),
	}}}
	adapter := &fakePushAdapter{err: errors.New("temporary provider failure")}
	failures := 0
	worker := NewPushWorker(queue, adapter, func() { failures++ }, nil, func() time.Time { return now })

	err := worker.ProcessOnce(context.Background())
	if !errors.Is(err, adapter.err) {
		t.Fatalf("ProcessOnce error=%v, want provider failure", err)
	}
	if failures != 1 || len(queue.released) != 1 {
		t.Fatalf("failure accounting: failures=%d releases=%d", failures, len(queue.released))
	}
	if queue.released[0].failed || !queue.released[0].next.Equal(now.Add(time.Second)) {
		t.Fatalf("unexpected retry release: %+v", queue.released[0])
	}
}

func TestPushWorkerMarksFinalAttempt(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	queue := &fakePushQueue{deliveries: []PushDelivery{{
		NotificationID: "c72afe01-00b0-4000-8000-000000000003",
		RecipientID:    viewerID,
		Attempts:       pushDeliveryMaxTries,
		ExpiresAt:      now.Add(time.Hour),
	}}}
	worker := NewPushWorker(queue, &fakePushAdapter{err: errors.New("permanent provider failure")}, nil, nil, func() time.Time { return now })

	if err := worker.ProcessOnce(context.Background()); err == nil {
		t.Fatal("ProcessOnce unexpectedly succeeded")
	}
	if len(queue.released) != 1 || !queue.released[0].failed {
		t.Fatalf("final attempt was not terminal: %+v", queue.released)
	}
}

func TestServiceQueuesPushDeliveryAndDeduplicatesAtQueueBoundary(t *testing.T) {
	repository := &fakeQueuedRepository{
		fakeRepository: fakeRepository{returnedItem: Item{ID: "c72afe01-00b0-4000-8000-000000000004"}},
	}
	service := NewService(repository, nil, &fakePushAdapter{})

	_, err := service.SendQuickMessage(context.Background(), ownerID, viewerID, QuickMessageInput{
		MessageKey: MessageAreYouOK,
		Confirmed:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(repository.enqueued) != 1 || repository.enqueued[0].recipientID != viewerID ||
		repository.enqueued[0].notificationID != "c72afe01-00b0-4000-8000-000000000004" {
		t.Fatalf("notification was not queued opaquely: %+v", repository.enqueued)
	}
}

type fakeQueuedRepository struct {
	fakeRepository
	fakePushQueue
}
