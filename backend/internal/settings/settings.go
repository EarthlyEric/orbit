package settings

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

const (
	RegistrationInviteOnly = "invite_only"
	RegistrationOpen       = "open"
	RegistrationDisabled   = "disabled"
)

type ServerSettings struct {
	InstanceID                string
	ConsoleOrigin             string
	RegistrationMode          string
	MapStyleURL               string
	HistoryRetentionMaxDays   int
	GeofenceCooldownSeconds   int
	UnifiedPushSubscriber     string
	UnifiedPushVAPIDPublicKey string
}

func Default() ServerSettings {
	return ServerSettings{
		RegistrationMode:        RegistrationInviteOnly,
		HistoryRetentionMaxDays: 30,
		GeofenceCooldownSeconds: 300,
	}
}

func (s ServerSettings) Validate() error {
	if s.ConsoleOrigin != "" && !validHTTPSOrigin(s.ConsoleOrigin) {
		return errors.New("invalid server settings")
	}
	if s.RegistrationMode != RegistrationInviteOnly &&
		s.RegistrationMode != RegistrationOpen &&
		s.RegistrationMode != RegistrationDisabled {
		return errors.New("invalid server settings")
	}
	if s.MapStyleURL != "" && !validHTTPSURL(s.MapStyleURL, true) {
		return errors.New("invalid server settings")
	}
	if s.HistoryRetentionMaxDays < 1 || s.HistoryRetentionMaxDays > 90 ||
		s.GeofenceCooldownSeconds < 30 || s.GeofenceCooldownSeconds > 3600 {
		return errors.New("invalid server settings")
	}
	if !validSubscriber(s.UnifiedPushSubscriber) ||
		!validVAPIDKey(s.UnifiedPushVAPIDPublicKey, 65) {
		return errors.New("invalid server settings")
	}
	return nil
}

func validSubscriber(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(raw, "mailto:") {
		address := strings.TrimPrefix(raw, "mailto:")
		return strings.Count(address, "@") == 1 &&
			!strings.HasPrefix(address, "@") &&
			!strings.HasSuffix(address, "@")
	}
	return validHTTPSURL(raw, true)
}

func validHTTPSOrigin(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil &&
		parsed.Scheme == "https" &&
		parsed.Host != "" &&
		parsed.User == nil &&
		parsed.Path == "" &&
		parsed.RawQuery == "" &&
		parsed.Fragment == "" &&
		parsed.String() == raw
}

func validHTTPSURL(raw string, allowPath bool) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" ||
		parsed.User != nil || strings.Contains(parsed.Host, "*") ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.String() != raw {
		return false
	}
	return allowPath || parsed.Path == ""
}

func validVAPIDKey(raw string, size int) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	return err == nil && len(decoded) == size
}
