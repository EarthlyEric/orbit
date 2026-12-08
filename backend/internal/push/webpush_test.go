package push

import (
	"context"
	"encoding/base64"
	"testing"
)

type fakeSubscriptionSource struct{}

func (fakeSubscriptionSource) ListPushSubscriptions(context.Context, string) ([]Subscription, error) {
	return nil, nil
}

func (fakeSubscriptionSource) DeletePushSubscription(context.Context, string, string) error {
	return nil
}

func TestWebPushAdapterRequiresProviderConfigurationAndSource(t *testing.T) {
	publicKey := base64.RawURLEncoding.EncodeToString(make([]byte, 65))
	privateKey := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	if _, err := NewWebPushAdapter(nil, Config{
		Subscriber:      "mailto:orbit@example.invalid",
		VAPIDPublicKey:  publicKey,
		VAPIDPrivateKey: privateKey,
	}, nil); err == nil {
		t.Fatal("nil subscription source accepted")
	}
	adapter, err := NewWebPushAdapter(fakeSubscriptionSource{}, Config{
		Subscriber:      "mailto:orbit@example.invalid",
		VAPIDPublicKey:  publicKey,
		VAPIDPrivateKey: privateKey,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.ProviderName() != "unifiedpush" {
		t.Fatalf("provider=%q", adapter.ProviderName())
	}
}
