package httptransport

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orbit/backend/internal/bootstrap"
)

type fakeBootstrapAPI struct {
	challengeCalls int
	completeCalls  int
}

func (f *fakeBootstrapAPI) Status(context.Context) (bootstrap.Status, error) {
	return bootstrap.Status{State: bootstrap.StateSetupRequired}, nil
}

func (f *fakeBootstrapAPI) CreateChallenge(_ context.Context, token string, input bootstrap.ChallengeInput) (bootstrap.Challenge, error) {
	f.challengeCalls++
	if token != "synthetic-bootstrap-token" || input.Username == "" {
		return bootstrap.Challenge{}, bootstrap.ErrInvalidToken
	}
	return bootstrap.Challenge{
		Token:           "challenge-token-with-at-least-32-characters",
		ProvisioningURI: "otpauth://totp/Orbit:owner?secret=SYNTHETIC",
	}, nil
}

func (f *fakeBootstrapAPI) Complete(_ context.Context, token, challenge, code string) error {
	f.completeCalls++
	if token != "synthetic-bootstrap-token" || challenge == "" || code != "123456" {
		return bootstrap.ErrInvalidChallenge
	}
	return nil
}

func TestBootstrapRoutesRequireExactOriginAndKeepSetupPublic(t *testing.T) {
	service := &fakeBootstrapAPI{}
	handler := NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5ServicesAndBootstrap(
		"", "c72afe01-00b0-4000-8000-000000000001", "https://console.example.invalid", "",
		func(context.Context) error { return nil }, func(context.Context) error { return nil },
		slog.Default(), nil, nil, nil, nil, nil, nil, nil,
		M5Services{}, service,
	)

	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/bootstrap/status", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.challengeCalls != 0 {
		t.Fatalf("same-origin status=%d calls=%d", response.Code, service.challengeCalls)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/bootstrap/status", nil)
	request.Header.Set("Origin", "https://evil.example.invalid")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("mismatched Origin status=%d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/bootstrap/status", nil)
	request.Header.Set("Origin", "https://console.example.invalid")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"setup_required"`) {
		t.Fatalf("status code=%d body=%s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status Cache-Control=%q", response.Header().Get("Cache-Control"))
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/bootstrap/challenge", strings.NewReader(
		`{"username":"synthetic-owner","display_name":"Owner","password":"sufficiently-long-password","password_confirmation":"sufficiently-long-password","unknown":"rejected"}`,
	))
	request.Header.Set("Origin", "https://console.example.invalid")
	request.Header.Set("X-Orbit-Bootstrap-Token", "synthetic-bootstrap-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || service.challengeCalls != 0 {
		t.Fatalf("unknown field status=%d calls=%d", response.Code, service.challengeCalls)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/bootstrap/challenge", strings.NewReader(
		`{"username":"synthetic-owner","display_name":"Owner","password":"sufficiently-long-password","password_confirmation":"sufficiently-long-password"}`,
	))
	request.Header.Set("Origin", "https://console.example.invalid")
	request.Header.Set("X-Orbit-Bootstrap-Token", "synthetic-bootstrap-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || service.challengeCalls != 1 {
		t.Fatalf("challenge status=%d calls=%d body=%s", response.Code, service.challengeCalls, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/bootstrap/complete", strings.NewReader(
		`{"challenge_token":"challenge-token-with-at-least-32-characters","code":"123456"}`,
	))
	request.Header.Set("Origin", "https://console.example.invalid")
	request.Header.Set("X-Orbit-Bootstrap-Token", "synthetic-bootstrap-token")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || service.completeCalls != 1 {
		t.Fatalf("complete status=%d calls=%d body=%s", response.Code, service.completeCalls, response.Body.String())
	}
}
