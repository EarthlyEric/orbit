package config

import (
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"strings"
)

type Config struct {
	ListenAddr              string
	BasePath                string
	DatabaseURL             string
	RedisURL                string
	MFAEncryptionKey        []byte
	BootstrapToken          string
	UnifiedPushVAPIDPrivate string
}

func Load(getenv func(string) string) (Config, error) {
	c := Config{
		ListenAddr:              getenv("ORBIT_LISTEN_ADDR"),
		BasePath:                getenv("ORBIT_BASE_PATH"),
		DatabaseURL:             getenv("DATABASE_URL"),
		RedisURL:                getenv("REDIS_URL"),
		BootstrapToken:          getenv("ORBIT_BOOTSTRAP_TOKEN"),
		UnifiedPushVAPIDPrivate: getenv("ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY"),
	}
	mfaKey, err := parseMFAEncryptionKey(getenv("ORBIT_MFA_ENCRYPTION_KEY"))
	if err != nil {
		return Config{}, err
	}
	c.MFAEncryptionKey = mfaKey
	if c.BootstrapToken != "" && !validBootstrapToken(c.BootstrapToken) {
		return Config{}, errors.New("invalid bootstrap configuration")
	}
	if c.ListenAddr == "" {
		c.ListenAddr = ":8080"
	}
	if c.UnifiedPushVAPIDPrivate != "" && !validVAPIDKey(c.UnifiedPushVAPIDPrivate, 32) {
		return Config{}, errors.New("invalid UnifiedPush configuration")
	}
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return Config{}, errors.New("invalid listen address")
	}
	if c.BasePath != "" {
		if !strings.HasPrefix(c.BasePath, "/") || strings.HasSuffix(c.BasePath, "/") || strings.ContainsAny(c.BasePath, "?#%\\{}* \t\r\n") || strings.Contains(c.BasePath, "//") {
			return Config{}, errors.New("invalid base path")
		}
		for _, part := range strings.Split(c.BasePath, "/") {
			if part == "." || part == ".." {
				return Config{}, errors.New("invalid base path")
			}
		}
	}
	if !validDatabaseURL(c.DatabaseURL) {
		return Config{}, errors.New("invalid database configuration")
	}
	redis, err := url.Parse(c.RedisURL)
	if err != nil || redis.Host == "" || (redis.Scheme != "redis" && redis.Scheme != "rediss") {
		return Config{}, errors.New("invalid redis configuration")
	}
	return c, nil
}

func LoadDatabaseURL(getenv func(string) string) (string, error) {
	databaseURL := getenv("DATABASE_URL")
	if !validDatabaseURL(databaseURL) {
		return "", errors.New("invalid database configuration")
	}
	return databaseURL, nil
}

func LoadMFAEncryptionKey(getenv func(string) string) ([]byte, error) {
	return parseMFAEncryptionKey(getenv("ORBIT_MFA_ENCRYPTION_KEY"))
}

func LoadBootstrapToken(getenv func(string) string) (string, error) {
	token := getenv("ORBIT_BOOTSTRAP_TOKEN")
	if token != "" && !validBootstrapToken(token) {
		return "", errors.New("invalid bootstrap configuration")
	}
	return token, nil
}

// ValidMapStyleURL reports whether raw is a syntactically safe HTTPS style URL.
// The server never dereferences the URL; clients load the configured style.
func ValidMapStyleURL(raw string) bool {
	return validMapStyleURL(raw)
}

func parseMFAEncryptionKey(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		clear(key)
		return nil, errors.New("invalid MFA encryption configuration")
	}
	return key, nil
}

func validBootstrapToken(encoded string) bool {
	token, err := base64.StdEncoding.DecodeString(encoded)
	return err == nil && len(token) == 32
}

func validDatabaseURL(raw string) bool {
	db, err := url.Parse(raw)
	return err == nil && db.Host != "" && (db.Scheme == "postgres" || db.Scheme == "postgresql")
}

func validConsoleOrigin(raw string) bool {
	origin, err := url.Parse(raw)
	return err == nil &&
		origin.Scheme == "https" &&
		origin.Host != "" &&
		origin.User == nil &&
		origin.Opaque == "" &&
		!strings.Contains(origin.Host, "*") &&
		origin.Path == "" &&
		origin.RawPath == "" &&
		origin.RawQuery == "" &&
		origin.Fragment == "" &&
		origin.String() == raw
}

func validMapStyleURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 2_048 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	style, err := url.Parse(raw)
	return err == nil &&
		style.Scheme == "https" &&
		style.Host != "" &&
		style.User == nil &&
		style.Opaque == "" &&
		!strings.Contains(style.Host, "*") &&
		style.RawQuery == "" &&
		style.Fragment == "" &&
		style.String() == raw
}

func ValidUnifiedPushPrivateKey(raw string) bool {
	return validVAPIDKey(raw, 32)
}

func validVAPIDKey(raw string, expectedBytes int) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	return err == nil && len(decoded) == expectedBytes
}
