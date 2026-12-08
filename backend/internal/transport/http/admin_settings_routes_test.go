package httptransport

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orbit/backend/internal/auth"
)

type fakeAdminSettingsConsoleService struct {
	*fakeAdminAuthService
	snapshot auth.AdminSettingsSnapshot
	calls    int
}

type fakeUserAdminSettingsConsoleService struct {
	fakeUserAdminAuthService
	calls int
}

func (f *fakeAdminSettingsConsoleService) AdminSettingsSnapshot() auth.AdminSettingsSnapshot {
	f.calls++
	return f.snapshot
}

func (f *fakeUserAdminSettingsConsoleService) AdminSettingsSnapshot() auth.AdminSettingsSnapshot {
	f.calls++
	return auth.AdminSettingsSnapshot{RegistrationMode: auth.RegistrationDisabled}
}

func TestAdminSettingsRoutesAreCapabilityGatedAndRedeployExplicit(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
	)
	service := &fakeAdminSettingsConsoleService{
		fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
		snapshot: auth.AdminSettingsSnapshot{
			RegistrationMode:                 auth.RegistrationInviteOnly,
			RegistrationInviteCodeConfigured: true,
			HistoryRetentionMaxDays:          30,
			HistoryRetentionEnabled:          false,
			PushProviderConfigured:           false,
			RequiresRedeploy:                 true,
		},
	}
	handler := newRouter(
		"/orbit", instanceID, origin, "", nil, nil, nil, nil, nil, nil,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		service,
	)
	request := func(method, body, requestOrigin string, withSession bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/orbit/api/v1/admin/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if withSession {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
			if method == http.MethodPatch {
				req.AddCookie(&http.Cookie{Name: adminCSRFCookie, Value: "synthetic-admin-csrf"})
				req.Header.Set("X-CSRF-Token", "synthetic-admin-csrf")
			}
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	if got := request(http.MethodGet, "", "", false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous settings GET status = %d, want 401", got.Code)
	}
	if service.calls != 0 {
		t.Fatal("settings snapshot was read before authentication")
	}
	got := request(http.MethodGet, "", origin, true)
	if got.Code != http.StatusOK {
		t.Fatalf("admin settings GET status = %d, want 200: %s", got.Code, got.Body.String())
	}
	var snapshot auth.AdminSettingsSnapshot
	if err := json.Unmarshal(got.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.RegistrationInviteCodeConfigured || snapshot.RegistrationMode != auth.RegistrationInviteOnly ||
		!snapshot.RequiresRedeploy || strings.Contains(got.Body.String(), "synthetic-invite") {
		t.Fatalf("unexpected or secret-bearing settings response: %s", got.Body.String())
	}

	patchResponse := request(http.MethodPatch, `{"registration_mode":"disabled"}`, origin, true)
	if patchResponse.Code != http.StatusConflict {
		t.Fatalf("environment-managed settings PATCH status = %d, want 409: %s",
			patchResponse.Code, patchResponse.Body.String())
	}
	if !strings.Contains(patchResponse.Body.String(), "REDEPLOY_REQUIRED") {
		t.Fatalf("PATCH did not explain redeployment requirement: %s", patchResponse.Body.String())
	}
	if got := request(http.MethodPatch, `{"unknown":"value"}`, origin, true); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown settings field status = %d, want 400", got.Code)
	}
	for _, body := range []string{
		`{"registration_mode":"administrator"}`,
		`{"history_retention_max_days":0}`,
		`{"map_style_url":"http://map.example.invalid/style.json"}`,
	} {
		if got := request(http.MethodPatch, body, origin, true); got.Code != http.StatusBadRequest {
			t.Errorf("invalid settings patch %s status = %d, want 400", body, got.Code)
		}
	}
	if got := request(http.MethodPatch, `{"registration_mode":"disabled"}`, "https://attacker.example.invalid", true); got.Code != http.StatusForbidden {
		t.Fatalf("wrong-Origin settings PATCH status = %d, want 403", got.Code)
	}

	userService := &fakeUserAdminSettingsConsoleService{
		fakeUserAdminAuthService: fakeUserAdminAuthService{
			fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
		},
	}
	userHandler := newRouter(
		"/orbit", instanceID, origin, "", nil, nil, nil, nil, nil, nil,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		userService,
	)
	userRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/settings", nil)
	userRequest.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	userResponse := httptest.NewRecorder()
	userHandler.ServeHTTP(userResponse, userRequest)
	if userResponse.Code != http.StatusForbidden || userService.calls != 0 {
		t.Fatalf("User settings access = status %d, snapshot calls %d; want 403 and no read",
			userResponse.Code, userService.calls)
	}
}
