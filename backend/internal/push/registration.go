package push

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"

	"example.com/orbit/backend/internal/auth"
)

var (
	ErrInvalidSubscription   = errors.New("invalid push subscription")
	ErrSubscriptionForbidden = errors.New("push subscription forbidden")
	ErrSubscriptionNotFound  = errors.New("push subscription not found")
	ErrSubscriptionConflict  = errors.New("push subscription conflict")
)

type SubscriptionInput struct {
	Endpoint string
	P256dh   string
	Auth     string
}

type RegistrationRepository interface {
	UpsertPushSubscription(context.Context, auth.Principal, string, SubscriptionInput, time.Time) error
	DeletePushSubscriptionForDevice(context.Context, auth.Principal, string, time.Time) error
}

type RegistrationService struct {
	repository RegistrationRepository
	now        func() time.Time
}

func NewRegistrationService(repository RegistrationRepository, now func() time.Time) *RegistrationService {
	if now == nil {
		now = time.Now
	}
	return &RegistrationService{repository: repository, now: now}
}

func (s *RegistrationService) Put(
	ctx context.Context,
	principal auth.Principal,
	deviceID string,
	input SubscriptionInput,
) error {
	if s.repository == nil || !validPrincipal(principal) {
		return auth.ErrUnauthenticated
	}
	deviceID = strings.ToLower(strings.TrimSpace(deviceID))
	input.Endpoint = strings.TrimSpace(input.Endpoint)
	input.P256dh = strings.TrimSpace(input.P256dh)
	input.Auth = strings.TrimSpace(input.Auth)
	if !validUUID(deviceID) || !validRegistrationEndpoint(input.Endpoint) ||
		!validKey(input.P256dh, 65) || !validKey(input.Auth, 16) {
		return ErrInvalidSubscription
	}
	return s.repository.UpsertPushSubscription(ctx, principal, deviceID, input, s.now().UTC())
}

func (s *RegistrationService) Delete(
	ctx context.Context,
	principal auth.Principal,
	deviceID string,
) error {
	if s.repository == nil || !validPrincipal(principal) {
		return auth.ErrUnauthenticated
	}
	deviceID = strings.ToLower(strings.TrimSpace(deviceID))
	if !validUUID(deviceID) {
		return ErrInvalidSubscription
	}
	return s.repository.DeletePushSubscriptionForDevice(ctx, principal, deviceID, s.now().UTC())
}

func validPrincipal(principal auth.Principal) bool {
	return validUUID(principal.SessionID) && validUUID(principal.UserID) && principal.DeviceID != nil &&
		validUUID(*principal.DeviceID)
}

func validRegistrationEndpoint(raw string) bool {
	if raw == "" || len(raw) > 1000 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" &&
		parsed.User == nil && parsed.Opaque == "" && parsed.String() == raw
}

func validKey(raw string, expectedBytes int) bool {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
	return err == nil && len(decoded) == expectedBytes
}
