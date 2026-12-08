package push

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

type registrationRepository struct {
	putDevice    string
	putInput     SubscriptionInput
	deleteDevice string
}

func (r *registrationRepository) UpsertPushSubscription(
	_ context.Context,
	_ auth.Principal,
	deviceID string,
	input SubscriptionInput,
	_ time.Time,
) error {
	r.putDevice = deviceID
	r.putInput = input
	return nil
}

func (r *registrationRepository) DeletePushSubscriptionForDevice(
	_ context.Context,
	_ auth.Principal,
	deviceID string,
	_ time.Time,
) error {
	r.deleteDevice = deviceID
	return nil
}

func TestRegistrationServiceValidatesAndScopesSubscription(t *testing.T) {
	repository := &registrationRepository{}
	service := NewRegistrationService(repository, func() time.Time { return time.Unix(100, 0) })
	deviceID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	principal := auth.Principal{
		SessionID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		UserID:    "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		DeviceID:  &deviceID,
	}
	input := SubscriptionInput{
		Endpoint: "https://push.example.invalid/resource",
		P256dh:   base64.RawURLEncoding.EncodeToString(make([]byte, 65)),
		Auth:     base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
	}
	if err := service.Put(context.Background(), principal, deviceID, input); err != nil {
		t.Fatalf("valid subscription rejected: %v", err)
	}
	if repository.putDevice != deviceID || repository.putInput != input {
		t.Fatalf("subscription was not scoped to device: %+v", repository)
	}
	if err := service.Delete(context.Background(), principal, deviceID); err != nil {
		t.Fatalf("subscription delete failed: %v", err)
	}
	if repository.deleteDevice != deviceID {
		t.Fatalf("subscription delete device=%q", repository.deleteDevice)
	}
}

func TestRegistrationServiceRejectsUnscopedOrUnsafeSubscription(t *testing.T) {
	service := NewRegistrationService(&registrationRepository{}, nil)
	deviceID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	principal := auth.Principal{
		SessionID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		UserID:    "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
	}
	err := service.Put(context.Background(), principal, deviceID, SubscriptionInput{
		Endpoint: "https://push.example.invalid/resource",
		P256dh:   "not-a-key",
		Auth:     "not-a-key",
	})
	if err != auth.ErrUnauthenticated {
		t.Fatalf("unbound principal error=%v, want unauthenticated", err)
	}
	principal.DeviceID = &deviceID
	err = service.Put(context.Background(), principal, deviceID, SubscriptionInput{
		Endpoint: "http://push.example.invalid/resource",
		P256dh:   base64.RawURLEncoding.EncodeToString(make([]byte, 65)),
		Auth:     base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
	})
	if err != ErrInvalidSubscription {
		t.Fatalf("unsafe endpoint error=%v, want invalid subscription", err)
	}
}
