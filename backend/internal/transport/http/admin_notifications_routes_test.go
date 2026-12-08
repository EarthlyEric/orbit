package httptransport

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/orbit/backend/internal/admin"
)

func TestAdminNotificationsHealthRequiresCapabilityAndOmitsMessageContent(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
	)
	service := &fakeAdminSettingsConsoleService{
		fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
	}
	handler := newRouter(
		"/orbit", instanceID, origin, "", nil, nil, nil, nil, nil, nil,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		service,
	)

	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/notifications", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous notification health = %d, want 401", anonymous.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/notifications", nil)
	request.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin notification health = %d, Cache-Control %q; want 200/no-store: %s",
			response.Code, response.Header().Get("Cache-Control"), response.Body.String())
	}
	var snapshot admin.PushHealth
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Provider != "not_configured" || snapshot.QueueDepth != 0 || snapshot.Failed5m != 0 ||
		snapshot.GeneratedAt.IsZero() || snapshot.GeneratedAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("unexpected notification health response: %s", response.Body.String())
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
	userRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/notifications", nil)
	userRequest.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-user-session"})
	userResponse := httptest.NewRecorder()
	userHandler.ServeHTTP(userResponse, userRequest)
	if userResponse.Code != http.StatusForbidden {
		t.Fatalf("User notification health = %d, want 403: %s", userResponse.Code, userResponse.Body.String())
	}
}
