package admin

import (
	"context"
	"time"
)

// PushHealth contains aggregate delivery health only. Provider credentials,
// endpoints, notification content and identities never enter this snapshot.
type PushHealth struct {
	Provider    string    `json:"provider"`
	QueueDepth  int       `json:"queue_depth"`
	Failed5m    int       `json:"failed_5m"`
	GeneratedAt time.Time `json:"generated_at"`
}

type PushHealthSource interface {
	PushProvider() string
	PushQueueDepth() int
	PushFailed5m() int
}

type NotificationsService struct {
	now    func() time.Time
	source PushHealthSource
}

func NewNotificationsService(now func() time.Time, sources ...PushHealthSource) *NotificationsService {
	if now == nil {
		now = time.Now
	}
	var source PushHealthSource
	if len(sources) > 0 {
		source = sources[0]
	}
	return &NotificationsService{now: now, source: source}
}

func (s *NotificationsService) Snapshot(_ context.Context) PushHealth {
	provider := "not_configured"
	queueDepth, failed5m := 0, 0
	if s.source != nil {
		provider = s.source.PushProvider()
		queueDepth = s.source.PushQueueDepth()
		failed5m = s.source.PushFailed5m()
	}
	return PushHealth{
		Provider:    provider,
		QueueDepth:  queueDepth,
		Failed5m:    failed5m,
		GeneratedAt: s.now().UTC(),
	}
}
