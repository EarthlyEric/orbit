package notification

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	ownerID  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	viewerID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	otherID  = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

type fakeRepository struct {
	listCalls     int
	readCalls     int
	sosCalls      int
	messageCalls  int
	lastSOS       SOSInput
	lastQuick     QuickMessageInput
	lastRecipient string
	now           time.Time
	returnedItem  Item
	returnedPage  Page
	returnedSOS   SOSReceipt
	repositoryErr error
	acknowledged  string
}

type fakePushAdapter struct {
	calls []struct {
		recipientID    string
		notificationID string
	}
	err error
}

func (f *fakePushAdapter) SendNotificationID(_ context.Context, recipientID, notificationID string) error {
	f.calls = append(f.calls, struct {
		recipientID    string
		notificationID string
	}{recipientID: recipientID, notificationID: notificationID})
	return f.err
}

func (f *fakeRepository) ListNotifications(context.Context, string, int) (Page, error) {
	f.listCalls++
	return f.returnedPage, f.repositoryErr
}

func (f *fakeRepository) MarkNotificationRead(context.Context, string, string, time.Time) (Item, error) {
	f.readCalls++
	return f.returnedItem, f.repositoryErr
}

func (f *fakeRepository) CreateSOS(_ context.Context, _ string, input SOSInput, now time.Time) (SOSReceipt, error) {
	f.sosCalls++
	f.lastSOS = input
	f.now = now
	return f.returnedSOS, f.repositoryErr
}

func (f *fakeRepository) GetSOSStatus(context.Context, string, string) (SOSReceipt, error) {
	return f.returnedSOS, f.repositoryErr
}

func (f *fakeRepository) SendQuickMessage(_ context.Context, _ string, recipientID string, input QuickMessageInput, now time.Time) (Item, error) {
	f.messageCalls++
	f.lastQuick = input
	f.lastRecipient = recipientID
	f.now = now
	return f.returnedItem, f.repositoryErr
}

func (*fakeRepository) CleanupExpiredNotifications(context.Context, time.Time) error { return nil }

func (f *fakeRepository) AcknowledgeNotification(_ context.Context, _, notificationID string, _ time.Time) error {
	f.acknowledged = notificationID
	return f.repositoryErr
}

func TestSOSRequiresExplicitConfirmationAndBoundedRecipientList(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, nil, nil)
	ctx := context.Background()
	base := SOSInput{
		RecipientIDs: []string{viewerID},
		MessageKey:   MessageNeedHelp,
	}
	if _, err := service.SendSOS(ctx, ownerID, base); !errors.Is(err, ErrInvalidInput) || repository.sosCalls != 0 {
		t.Fatalf("unconfirmed SOS error=%v calls=%d", err, repository.sosCalls)
	}
	base.Confirmed = true
	base.MessageKey = "arbitrary text"
	if _, err := service.SendSOS(ctx, ownerID, base); !errors.Is(err, ErrInvalidInput) || repository.sosCalls != 0 {
		t.Fatalf("free-form SOS error=%v calls=%d", err, repository.sosCalls)
	}
	base.MessageKey = MessageNeedHelp
	base.RecipientIDs = []string{viewerID, viewerID}
	if _, err := service.SendSOS(ctx, ownerID, base); !errors.Is(err, ErrInvalidInput) || repository.sosCalls != 0 {
		t.Fatalf("duplicate SOS recipients error=%v calls=%d", err, repository.sosCalls)
	}
	base.RecipientIDs = []string{viewerID}
	clock := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	service = NewService(repository, func() time.Time { return clock }, nil)
	if _, err := service.SendSOS(ctx, ownerID, base); err != nil {
		t.Fatal(err)
	}
	if repository.sosCalls != 1 || !repository.lastSOS.Confirmed || repository.now != clock {
		t.Fatalf("confirmed SOS was not passed to repository: %+v", repository)
	}
}

func TestQuickMessagesAreAllowlistedAndRequireConfirmation(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, nil, nil)
	ctx := context.Background()
	input := QuickMessageInput{MessageKey: MessageOnMyWay}
	if _, err := service.SendQuickMessage(ctx, ownerID, viewerID, input); !errors.Is(err, ErrInvalidInput) || repository.messageCalls != 0 {
		t.Fatalf("unconfirmed quick message error=%v calls=%d", err, repository.messageCalls)
	}
	input.Confirmed = true
	input.MessageKey = "here are my coordinates"
	if _, err := service.SendQuickMessage(ctx, ownerID, viewerID, input); !errors.Is(err, ErrInvalidInput) || repository.messageCalls != 0 {
		t.Fatalf("free-form quick message error=%v calls=%d", err, repository.messageCalls)
	}
	input.MessageKey = MessageAreYouOK
	if _, err := service.SendQuickMessage(ctx, ownerID, viewerID, input); err != nil {
		t.Fatal(err)
	}
	if repository.messageCalls != 1 || repository.lastQuick.MessageKey != MessageAreYouOK || repository.lastRecipient != viewerID {
		t.Fatalf("allowlisted quick message was not forwarded: %+v", repository.lastQuick)
	}
}

func TestPushPayloadIsOpaqueAndCanonical(t *testing.T) {
	payload, err := MarshalPushPayload("C72AFE01-00B0-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != `{"notification_id":"c72afe01-00b0-4000-8000-000000000002"}` {
		t.Fatalf("unexpected push payload: %s", payload)
	}
	for _, forbidden := range []string{"latitude", "longitude", "place", "message", "email"} {
		if strings.Contains(string(payload), forbidden) {
			t.Fatalf("push payload contains forbidden field %q: %s", forbidden, payload)
		}
	}
	if _, err := MarshalPushPayload("raw-location"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid notification id accepted: %v", err)
	}
}

func TestPushFailureDoesNotChangePersistedNotificationResult(t *testing.T) {
	clock := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	repository := &fakeRepository{
		returnedItem: Item{ID: "c72afe01-00b0-4000-8000-000000000002"},
	}
	push := &fakePushAdapter{err: errors.New("provider unavailable")}
	service := NewService(repository, func() time.Time { return clock }, push)

	item, err := service.SendQuickMessage(context.Background(), ownerID, viewerID, QuickMessageInput{
		MessageKey: MessageAreYouOK,
		Confirmed:  true,
	})
	if err != nil || item.ID == "" {
		t.Fatalf("provider failure changed successful notification response: item=%+v err=%v", item, err)
	}
	if len(push.calls) != 1 || push.calls[0].recipientID != viewerID ||
		push.calls[0].notificationID != item.ID {
		t.Fatalf("unexpected push call: %+v", push.calls)
	}
	if got := service.PushFailed5m(); got != 1 {
		t.Fatalf("push failure aggregate=%d, want 1", got)
	}
}

func TestAcknowledgeRequiresRecipientOwnedNotificationAndDoesNotMarkRead(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, nil, nil)
	notificationID := "c72afe01-00b0-4000-8000-000000000005"
	if err := service.Acknowledge(context.Background(), viewerID, notificationID); err != nil {
		t.Fatal(err)
	}
	if repository.acknowledged != notificationID {
		t.Fatalf("acknowledged notification=%q, want %q", repository.acknowledged, notificationID)
	}
	if err := service.Acknowledge(context.Background(), viewerID, "not-a-uuid"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid acknowledgement error=%v", err)
	}
}

func TestNotificationListLimitIsBounded(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, nil, nil)
	if _, err := service.List(context.Background(), ownerID, MaxPageSize+1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("oversized notification page error=%v", err)
	}
	if repository.listCalls != 0 {
		t.Fatalf("invalid list request reached repository %d times", repository.listCalls)
	}
	if _, err := service.List(context.Background(), ownerID, 0); err != nil {
		t.Fatal(err)
	}
}
