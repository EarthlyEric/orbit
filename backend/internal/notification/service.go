package notification

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid notification input")
	ErrNotFound     = errors.New("notification not found")
	ErrForbidden    = errors.New("notification access forbidden")
	ErrRateLimited  = errors.New("notification rate limited")
)

const (
	DefaultPageSize  = 20
	MaxPageSize      = 50
	MaxSOSRecipients = 10
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type MessageKey string

// Kinds written by a password reset (ADR 0030 §5). They carry no location,
// Place or message data.
const (
	KindPasswordReset             = "password_reset"
	KindViewerPasswordReset       = "viewer_password_reset"
	KindViewerPasswordResetPaused = "viewer_password_reset_paused"
)

const (
	MessageNeedHelp   MessageKey = "need_help"
	MessagePleaseCall MessageKey = "please_call"
	MessageOnMyWay    MessageKey = "on_my_way"
	MessageAreYouOK   MessageKey = "are_you_ok"
)

type Item struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	PlaceAlias string     `json:"place_alias,omitempty"`
	MessageKey MessageKey `json:"message_key,omitempty"`
	// SubjectUserID is the friend who reset their password; set only for
	// viewer_password_reset and viewer_password_reset_paused (ADR 0030 §5),
	// so the sharer can stop or resume that grant.
	SubjectUserID string     `json:"subject_user_id,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ReadAt        *time.Time `json:"read_at,omitempty"`
}

type Page struct {
	Items []Item `json:"items"`
}

type SOSInput struct {
	RecipientIDs []string   `json:"recipient_ids"`
	MessageKey   MessageKey `json:"message_key"`
	Confirmed    bool       `json:"confirmed"`
}

type SOSRecipient struct {
	UserID string `json:"user_id"`
	Status string `json:"status"`
}

type SOSReceipt struct {
	ID         string         `json:"id"`
	Status     string         `json:"status"`
	Recipients []SOSRecipient `json:"recipients"`
	// NotificationIDs is an internal delivery map and is never serialized.
	NotificationIDs map[string]string `json:"-"`
}

type QuickMessageInput struct {
	MessageKey MessageKey `json:"message_key"`
	Confirmed  bool       `json:"confirmed"`
}

type Repository interface {
	ListNotifications(context.Context, string, int) (Page, error)
	MarkNotificationRead(context.Context, string, string, time.Time) (Item, error)
	CreateSOS(context.Context, string, SOSInput, time.Time) (SOSReceipt, error)
	GetSOSStatus(context.Context, string, string) (SOSReceipt, error)
	SendQuickMessage(context.Context, string, string, QuickMessageInput, time.Time) (Item, error)
	CleanupExpiredNotifications(context.Context, time.Time) error
}

type DeliveryAcknowledger interface {
	AcknowledgeNotification(context.Context, string, string, time.Time) error
}

// PushAdapter implementations may send only the opaque notification identifier.
// No location, Place name, alias, or arbitrary message is accepted by this API.
type PushAdapter interface {
	SendNotificationID(context.Context, string, string) error
}

type PushDelivery struct {
	NotificationID string
	RecipientID    string
	Attempts       int
	ExpiresAt      time.Time
}

// PushDeliveryQueue is backed by PostgreSQL in production. A queue row is
// keyed by notification_id, so retries cannot create duplicate deliveries.
// The queue stores identifiers and timing only; it never stores notification
// content, location, Place data, or endpoint material.
type PushDeliveryQueue interface {
	EnqueuePushDelivery(context.Context, string, string, time.Time) error
	ClaimPushDeliveries(context.Context, time.Time, time.Time, int) ([]PushDelivery, error)
	CompletePushDelivery(context.Context, string, time.Time) error
	ReleasePushDelivery(context.Context, string, time.Time, bool) error
	CleanupPushDeliveries(context.Context, time.Time) error
	PushQueueDepth(context.Context, time.Time) (int, error)
}

type Service struct {
	repository Repository
	queue      PushDeliveryQueue
	now        func() time.Time
	push       PushAdapter
	pushMu     sync.Mutex
	pushFailed []time.Time
}

func NewService(repository Repository, now func() time.Time, push PushAdapter) *Service {
	if now == nil {
		now = time.Now
	}
	queue, _ := repository.(PushDeliveryQueue)
	return &Service{repository: repository, queue: queue, now: now, push: push}
}

// MarshalPushPayload returns the only payload permitted for external push.
// It deliberately excludes notification content, location, Place and identity.
func MarshalPushPayload(notificationID string) ([]byte, error) {
	notificationID = strings.ToLower(notificationID)
	if !validUUID(notificationID) {
		return nil, ErrInvalidInput
	}
	return json.Marshal(struct {
		NotificationID string `json:"notification_id"`
	}{NotificationID: notificationID})
}

// PushProvider, PushQueueDepth and PushFailed5m are aggregate-only health
// accessors used by the admin Console. They never expose endpoint or user data.
func (s *Service) PushProvider() string {
	if s.push == nil {
		return "not_configured"
	}
	if provider, ok := s.push.(interface{ ProviderName() string }); ok && provider.ProviderName() != "" {
		return provider.ProviderName()
	}
	return "configured"
}

func (s *Service) PushQueueDepth() int {
	if s.queue != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		depth, err := s.queue.PushQueueDepth(ctx, s.now().UTC())
		if err == nil && depth >= 0 {
			return depth
		}
	}
	return 0
}

func (s *Service) PushFailed5m() int {
	cutoff := s.now().UTC().Add(-5 * time.Minute)
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	first := 0
	for first < len(s.pushFailed) && s.pushFailed[first].Before(cutoff) {
		first++
	}
	if first > 0 {
		s.pushFailed = append([]time.Time(nil), s.pushFailed[first:]...)
	}
	return len(s.pushFailed)
}

func (s *Service) List(ctx context.Context, recipientID string, limit int) (Page, error) {
	if s.repository == nil || !validUUID(recipientID) {
		return Page{}, ErrInvalidInput
	}
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		return Page{}, ErrInvalidInput
	}
	return s.repository.ListNotifications(ctx, strings.ToLower(recipientID), limit)
}

func (s *Service) MarkRead(ctx context.Context, recipientID, notificationID string) (Item, error) {
	if s.repository == nil || !validUUID(recipientID) || !validUUID(notificationID) {
		return Item{}, ErrInvalidInput
	}
	return s.repository.MarkNotificationRead(ctx, strings.ToLower(recipientID), strings.ToLower(notificationID), s.now().UTC())
}

func (s *Service) Acknowledge(ctx context.Context, recipientID, notificationID string) error {
	if s.repository == nil || !validUUID(recipientID) || !validUUID(notificationID) {
		return ErrInvalidInput
	}
	acknowledger, ok := s.repository.(DeliveryAcknowledger)
	if !ok {
		return ErrNotFound
	}
	return acknowledger.AcknowledgeNotification(
		ctx,
		strings.ToLower(recipientID),
		strings.ToLower(notificationID),
		s.now().UTC(),
	)
}

func (s *Service) SendSOS(ctx context.Context, ownerID string, input SOSInput) (SOSReceipt, error) {
	if s.repository == nil || !validUUID(ownerID) || !input.Confirmed ||
		(input.MessageKey != MessageNeedHelp && input.MessageKey != MessagePleaseCall) ||
		len(input.RecipientIDs) == 0 || len(input.RecipientIDs) > MaxSOSRecipients {
		return SOSReceipt{}, ErrInvalidInput
	}
	seen := make(map[string]struct{}, len(input.RecipientIDs))
	for i, id := range input.RecipientIDs {
		id = strings.ToLower(id)
		if !validUUID(id) || id == strings.ToLower(ownerID) {
			return SOSReceipt{}, ErrInvalidInput
		}
		if _, ok := seen[id]; ok {
			return SOSReceipt{}, ErrInvalidInput
		}
		seen[id] = struct{}{}
		input.RecipientIDs[i] = id
	}
	receipt, err := s.repository.CreateSOS(ctx, strings.ToLower(ownerID), input, s.now().UTC())
	if err != nil {
		return SOSReceipt{}, err
	}
	for recipientID, notificationID := range receipt.NotificationIDs {
		s.dispatchPush(ctx, recipientID, notificationID)
	}
	return receipt, nil
}

func (s *Service) SOSStatus(ctx context.Context, ownerID, sosID string) (SOSReceipt, error) {
	if s.repository == nil || !validUUID(ownerID) || !validUUID(sosID) {
		return SOSReceipt{}, ErrInvalidInput
	}
	return s.repository.GetSOSStatus(ctx, strings.ToLower(ownerID), strings.ToLower(sosID))
}

func (s *Service) SendQuickMessage(ctx context.Context, senderID, recipientID string, input QuickMessageInput) (Item, error) {
	if s.repository == nil || !validUUID(senderID) || !validUUID(recipientID) ||
		strings.EqualFold(senderID, recipientID) || !validQuickMessage(input.MessageKey) ||
		!input.Confirmed {
		return Item{}, ErrInvalidInput
	}
	item, err := s.repository.SendQuickMessage(
		ctx, strings.ToLower(senderID), strings.ToLower(recipientID), input, s.now().UTC(),
	)
	if err != nil {
		return Item{}, err
	}
	s.dispatchPush(ctx, strings.ToLower(recipientID), item.ID)
	return item, nil
}

func (s *Service) CleanupExpired(ctx context.Context) error {
	if s.repository == nil {
		return errors.New("notification repository unavailable")
	}
	return s.repository.CleanupExpiredNotifications(ctx, s.now().UTC())
}

func validQuickMessage(key MessageKey) bool {
	switch key {
	case MessageNeedHelp, MessagePleaseCall, MessageOnMyWay, MessageAreYouOK:
		return true
	default:
		return false
	}
}

func validUUID(value string) bool {
	return uuidPattern.MatchString(strings.ToLower(value))
}

func (s *Service) dispatchPush(ctx context.Context, recipientID, notificationID string) {
	if s.push == nil {
		return
	}
	if s.queue != nil {
		if err := s.queue.EnqueuePushDelivery(ctx, recipientID, notificationID, s.now().UTC()); err != nil {
			s.RecordPushFailure()
		}
		return
	}
	if err := s.push.SendNotificationID(ctx, recipientID, notificationID); err != nil {
		// Inbox persistence and realtime delivery are canonical. External push is
		// best effort and must not change the successful API response.
		s.RecordPushFailure()
	}
}

func (s *Service) RecordPushFailure() {
	s.pushMu.Lock()
	s.pushFailed = append(s.pushFailed, s.now().UTC())
	s.pushMu.Unlock()
}
