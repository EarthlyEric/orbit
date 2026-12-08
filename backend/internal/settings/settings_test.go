package settings

import (
	"encoding/base64"
	"testing"
)

func TestConfiguredSettingsAreValidWithUnifiedPushPublicConfiguration(t *testing.T) {
	settings := Default()
	settings.UnifiedPushSubscriber = "mailto:orbit@example.invalid"
	settings.UnifiedPushVAPIDPublicKey = validKey(65)
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultSettingsRequireUnifiedPushPublicConfiguration(t *testing.T) {
	if err := Default().Validate(); err == nil {
		t.Fatal("default settings accepted without UnifiedPush public configuration")
	}
}

func TestSettingsRejectUnsafeValues(t *testing.T) {
	settings := Default()
	settings.ConsoleOrigin = "http://console.example.invalid"
	if err := settings.Validate(); err == nil {
		t.Fatal("http Console origin accepted")
	}
}

func TestSettingsAllowPublicMapStylePath(t *testing.T) {
	settings := Default()
	settings.MapStyleURL = "https://tiles.example.invalid/styles/orbit.json"
	settings.UnifiedPushSubscriber = "mailto:orbit@example.invalid"
	settings.UnifiedPushVAPIDPublicKey = validKey(65)
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
}

func validKey(size int) string {
	return base64.RawURLEncoding.EncodeToString(make([]byte, size))
}
