package config

import (
	"encoding/base64"
	"testing"
)

func TestLoad(t *testing.T) {
	base := testBase()
	for _, path := range []string{"", "/orbit", "/services/orbit"} {
		base["ORBIT_BASE_PATH"] = path
		if c, err := Load(func(k string) string { return base[k] }); err != nil || c.BasePath != path {
			t.Fatalf("path %q: %v", path, err)
		}
	}
}

func TestLoadDoesNotReadDatabaseBackedSettingsFromEnvironment(t *testing.T) {
	base := testBase()
	base["ORBIT_CONSOLE_ORIGIN"] = "http://invalid.example.invalid"
	base["ORBIT_MAP_STYLE_URL"] = "http://invalid.example.invalid/style.json"
	base["ORBIT_REGISTRATION_MODE"] = "unrestricted"
	base["ORBIT_REGISTRATION_INVITE_CODE"] = "legacy-static-code"
	base["ORBIT_HISTORY_RETENTION_MAX_DAYS"] = "0"
	base["ORBIT_GEOFENCE_COOLDOWN_SECONDS"] = "0"
	if _, err := Load(func(k string) string { return base[k] }); err != nil {
		t.Fatalf("database-backed settings must not be loaded from environment: %v", err)
	}
	for _, path := range []string{"orbit", "/", "/orbit/", "/../orbit", "/a//b", "/a?b", "/%2e", "/a{b}"} {
		base["ORBIT_BASE_PATH"] = path
		if _, err := Load(func(k string) string { return base[k] }); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
	base["ORBIT_BASE_PATH"] = ""
	base["DATABASE_URL"] = "secret-password"
	if _, err := Load(func(k string) string { return base[k] }); err == nil || err.Error() != "invalid database configuration" {
		t.Fatal("configuration error must be generic")
	}
}

func TestMFAEncryptionKeyConfiguration(t *testing.T) {
	base := testBase()
	key := make([]byte, 32)
	encoded := base64.StdEncoding.EncodeToString(key)
	base["ORBIT_MFA_ENCRYPTION_KEY"] = encoded
	configured, err := Load(func(name string) string { return base[name] })
	if err != nil || len(configured.MFAEncryptionKey) != 32 {
		t.Fatalf("valid MFA key rejected: key-len=%d err=%v", len(configured.MFAEncryptionKey), err)
	}
	for _, invalid := range []string{"not-base64", base64.StdEncoding.EncodeToString(key[:31])} {
		base["ORBIT_MFA_ENCRYPTION_KEY"] = invalid
		if _, err = Load(func(name string) string { return base[name] }); err == nil || err.Error() != "invalid MFA encryption configuration" {
			t.Fatalf("invalid MFA key accepted or leaked configuration: %v", err)
		}
	}
	delete(base, "ORBIT_MFA_ENCRYPTION_KEY")
	if _, err = Load(func(name string) string { return base[name] }); err != nil {
		t.Fatalf("MFA key must remain optional before Owner initialization: %v", err)
	}
}

func TestBootstrapTokenConfiguration(t *testing.T) {
	base := testBase()
	token := make([]byte, 32)
	encoded := base64.StdEncoding.EncodeToString(token)
	base["ORBIT_BOOTSTRAP_TOKEN"] = encoded
	configured, err := Load(func(name string) string { return base[name] })
	if err != nil || configured.BootstrapToken != encoded {
		t.Fatalf("valid bootstrap token rejected: configured=%t err=%v", configured.BootstrapToken != "", err)
	}
	for _, invalid := range []string{"not-base64", base64.StdEncoding.EncodeToString(token[:31])} {
		base["ORBIT_BOOTSTRAP_TOKEN"] = invalid
		if _, err = Load(func(name string) string { return base[name] }); err == nil || err.Error() != "invalid bootstrap configuration" {
			t.Fatalf("invalid bootstrap token accepted or leaked configuration: %v", err)
		}
	}
	delete(base, "ORBIT_BOOTSTRAP_TOKEN")
	if configuredToken, err := LoadBootstrapToken(func(string) string { return "" }); err != nil || configuredToken != "" {
		t.Fatalf("optional bootstrap token rejected: %q %v", configuredToken, err)
	}
}

func TestLoadDatabaseURLDoesNotRequireRedis(t *testing.T) {
	url, err := LoadDatabaseURL(func(name string) string {
		if name == "DATABASE_URL" {
			return "postgres://localhost/orbit"
		}
		return ""
	})
	if err != nil || url != "postgres://localhost/orbit" {
		t.Fatalf("database-only config rejected: %q %v", url, err)
	}
}

func TestConsoleOriginMustBeAnExactHTTPSOrigin(t *testing.T) {
	base := testBase()
	for _, origin := range []string{
		"https://console.example.invalid",
		"https://console.example.invalid:8443",
	} {
		base["ORBIT_CONSOLE_ORIGIN"] = origin
		if !validConsoleOrigin(origin) {
			t.Fatalf("valid HTTPS origin rejected: %q", origin)
		}
	}
	for _, origin := range []string{
		"http://console.example.invalid",
		"https://console.example.invalid/",
		"https://user@console.example.invalid",
		"https://console.example.invalid?next=https://attacker.invalid",
		"https://*.example.invalid",
	} {
		if validConsoleOrigin(origin) {
			t.Fatalf("invalid Console origin accepted: %q", origin)
		}
	}
}

func TestMapStyleURLIsOptionalAndMustBePublicHTTPSWithoutCredentialsOrQuery(t *testing.T) {
	for _, raw := range []string{
		"https://tiles.example.invalid/style.json",
		"https://tiles.example.invalid:8443/styles/orbit.json",
	} {
		if !ValidMapStyleURL(raw) {
			t.Fatalf("valid map style rejected: %q", raw)
		}
	}
	for _, raw := range []string{
		"http://tiles.example.invalid/style.json",
		"https://user@tiles.example.invalid/style.json",
		"https://tiles.example.invalid/style.json?token=secret",
		"https://tiles.example.invalid/style.json#fragment",
		"https://*.example.invalid/style.json",
		"https://tiles.example.invalid/style with spaces.json",
	} {
		if ValidMapStyleURL(raw) {
			t.Fatalf("unsafe map style URL accepted: %q", raw)
		}
	}
}

func TestPushPrivateKeyIsValidatedWhilePublicSettingsStayInDatabase(t *testing.T) {
	base := testBase()
	privateKey := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	base["ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY"] = privateKey
	configured, err := Load(func(name string) string { return base[name] })
	if err != nil || configured.UnifiedPushVAPIDPrivate == "" {
		t.Fatalf("valid UnifiedPush configuration rejected: %+v %v", configured, err)
	}

	for _, value := range []string{"not-a-key", base64.RawURLEncoding.EncodeToString(make([]byte, 31))} {
		base["ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY"] = value
		if _, err := Load(func(name string) string { return base[name] }); err == nil || err.Error() != "invalid UnifiedPush configuration" {
			t.Fatalf("invalid push private key accepted: %v", err)
		}
	}
}

func testBase() map[string]string {
	privateKey := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	return map[string]string{
		"DATABASE_URL":                        "postgres://localhost/orbit",
		"REDIS_URL":                           "redis://localhost:6379",
		"ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY": privateKey,
	}
}
