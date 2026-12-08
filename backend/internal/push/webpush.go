package push

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"example.com/orbit/backend/internal/notification"
	webpush "github.com/SherClockHolmes/webpush-go"
)

var ErrInvalidConfiguration = errors.New("invalid UnifiedPush configuration")

type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// SubscriptionSource is deliberately narrower than the database. It allows
// the delivery adapter to be tested without exposing persistence details.
type SubscriptionSource interface {
	ListPushSubscriptions(context.Context, string) ([]Subscription, error)
	DeletePushSubscription(context.Context, string, string) error
}

type Config struct {
	Subscriber      string
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	TTLSeconds      int
}

type Adapter struct {
	source SubscriptionSource
	config Config
	client webpush.HTTPClient
}

func NewWebPushAdapter(source SubscriptionSource, config Config, client webpush.HTTPClient) (*Adapter, error) {
	if source == nil || !validSubscriber(config.Subscriber) ||
		!validVAPIDKey(config.VAPIDPublicKey, 65) ||
		!validVAPIDKey(config.VAPIDPrivateKey, 32) {
		return nil, ErrInvalidConfiguration
	}
	if config.TTLSeconds == 0 {
		config.TTLSeconds = 30
	}
	if config.TTLSeconds < 1 || config.TTLSeconds > 86400 {
		return nil, ErrInvalidConfiguration
	}
	if client == nil {
		// Never fall back to http.DefaultClient: endpoints are user-supplied.
		client = NewDeliveryHTTPClient()
	}
	return &Adapter{source: source, config: config, client: client}, nil
}

func (a *Adapter) ProviderName() string {
	return "unifiedpush"
}

func (a *Adapter) SendNotificationID(ctx context.Context, recipientID, notificationID string) error {
	payload, err := notification.MarshalPushPayload(notificationID)
	if err != nil || !validUUID(recipientID) {
		return notification.ErrInvalidInput
	}
	subscriptions, err := a.source.ListPushSubscriptions(ctx, strings.ToLower(recipientID))
	if err != nil {
		return errors.New("push subscription lookup failed")
	}
	var deliveryErr error
	for _, subscription := range subscriptions {
		if !validEndpoint(subscription.Endpoint) || subscription.P256dh == "" || subscription.Auth == "" {
			deliveryErr = errors.Join(deliveryErr, errors.New("invalid push subscription"))
			continue
		}
		response, sendErr := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
			Endpoint: subscription.Endpoint,
			Keys: webpush.Keys{
				P256dh: subscription.P256dh,
				Auth:   subscription.Auth,
			},
		}, &webpush.Options{
			HTTPClient:      a.client,
			Subscriber:      a.config.Subscriber,
			VAPIDPublicKey:  a.config.VAPIDPublicKey,
			VAPIDPrivateKey: a.config.VAPIDPrivateKey,
			TTL:             a.config.TTLSeconds,
		})
		if sendErr != nil {
			deliveryErr = errors.Join(deliveryErr, errors.New("push delivery failed"))
			continue
		}
		if response == nil {
			deliveryErr = errors.Join(deliveryErr, errors.New("push delivery failed"))
			continue
		}
		status := response.StatusCode
		_ = response.Body.Close()
		if status == 404 || status == 410 {
			// Expired subscriptions are removed without logging their endpoint.
			if deleteErr := a.source.DeletePushSubscription(ctx, strings.ToLower(recipientID), subscription.Endpoint); deleteErr != nil {
				deliveryErr = errors.Join(deliveryErr, errors.New("push subscription cleanup failed"))
			}
			continue
		}
		if status < 200 || status >= 300 {
			deliveryErr = errors.Join(deliveryErr, errors.New("push delivery failed"))
		}
	}
	return deliveryErr
}

func validSubscriber(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(raw, "mailto:") {
		address := strings.TrimPrefix(raw, "mailto:")
		return strings.Count(address, "@") == 1 && !strings.HasPrefix(address, "@") && !strings.HasSuffix(address, "@")
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" &&
		parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" && parsed.String() == raw
}

func validEndpoint(raw string) bool {
	if raw == "" || len(raw) > 1000 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" &&
		parsed.User == nil && parsed.Opaque == "" && parsed.String() == raw
}

func validVAPIDKey(raw string, expectedBytes int) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	return err == nil && len(decoded) == expectedBytes
}

func validUUID(raw string) bool {
	raw = strings.ToLower(raw)
	if len(raw) != 36 {
		return false
	}
	for i, char := range raw {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}
