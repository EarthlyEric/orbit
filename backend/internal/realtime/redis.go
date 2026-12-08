package realtime

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/redis/go-redis/v9"
)

type RedisBroker struct {
	client     redis.UniversalClient
	channel    string
	instanceID string
}

func NewRedisBroker(client redis.UniversalClient, instanceID string) (*RedisBroker, error) {
	if client == nil || !validUUID(instanceID) {
		return nil, ErrUnavailable
	}
	return &RedisBroker{
		client:     client,
		channel:    "orbit:" + strings.ToLower(instanceID) + ":realtime:v1",
		instanceID: strings.ToLower(instanceID),
	}, nil
}

func (b *RedisBroker) Publish(ctx context.Context, event OutboxEvent) error {
	if b == nil || b.client == nil || !validOutboxEvent(event) {
		return ErrUnavailable
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return ErrUnavailable
	}
	return b.client.Publish(ctx, b.channel, encoded).Err()
}

func (b *RedisBroker) Subscribe(ctx context.Context) (<-chan OutboxEvent, error) {
	if b == nil || b.client == nil {
		return nil, ErrUnavailable
	}
	pubsub := b.client.Subscribe(ctx, b.channel)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, err
	}
	output := make(chan OutboxEvent, 64)
	go func() {
		defer close(output)
		defer pubsub.Close()
		for message := range pubsub.Channel() {
			var event OutboxEvent
			if err := json.Unmarshal([]byte(message.Payload), &event); err != nil ||
				strings.ToLower(event.InstanceID) != b.instanceID ||
				!validOutboxEvent(event) {
				continue
			}
			select {
			case output <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	return output, nil
}

func validOutboxEvent(event OutboxEvent) bool {
	if !validUUID(event.EventID) || !validUUID(event.OwnerID) || !validUUID(event.InstanceID) {
		return false
	}
	switch event.EventType {
	case "location.changed":
		return event.ViewerID == nil && event.GrantRevision == nil && event.NotificationID == ""
	case "sharing.revoked":
		return event.ViewerID != nil && validUUID(*event.ViewerID) &&
			event.GrantRevision != nil && *event.GrantRevision >= 0 && event.NotificationID == ""
	case "notification.created":
		return event.ViewerID != nil && validUUID(*event.ViewerID) &&
			event.NotificationID != "" && validUUID(event.NotificationID) &&
			event.GrantRevision == nil && !strings.EqualFold(*event.ViewerID, event.OwnerID)
	default:
		return false
	}
}
