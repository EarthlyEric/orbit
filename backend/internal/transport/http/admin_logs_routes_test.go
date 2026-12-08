package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/orbit/backend/internal/admin"
)

func TestAdminLogsRequireCapabilityAndReturnOnlySanitizedInMemoryEvents(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
	)
	store := admin.NewLogStore(8)
	var output bytes.Buffer
	logger := slog.New(admin.NewSafeLogHandler(slog.NewTextHandler(&output, nil), store))
	logger.Info("Orbit Server started", "password", "synthetic-secret")
	logger.Info("request completed", "duration_ms", int64(17), "access_token", "another-secret")
	logger.Error("private raw message with user@example.invalid")

	service := &fakeAdminSettingsConsoleService{
		fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
	}
	handler := newRouter(
		"/orbit", instanceID, origin, "", nil, nil, nil, nil, nil, nil,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		logger,
		service,
	)

	anonymous := httptest.NewRecorder()
	handler.ServeHTTP(anonymous, httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/logs", nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous logs status = %d, want 401", anonymous.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/logs?limit=1&cursor=3", nil)
	request.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Admin logs status = %d, Cache-Control %q; want 200/no-store: %s",
			response.Code, response.Header().Get("Cache-Control"), response.Body.String())
	}
	var page admin.LogsPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Status != "configured" || len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("unexpected Admin logs page: %s", response.Body.String())
	}
	if page.Items[0].EventCode != "http.request.completed" ||
		page.Items[0].DurationMS == nil || *page.Items[0].DurationMS != 17 {
		t.Fatalf("unexpected sanitized log row: %+v", page.Items[0])
	}
	for _, forbidden := range []string{
		"synthetic-secret",
		"another-secret",
		"private raw message",
		"user@example.invalid",
		"password",
		"access_token",
	} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("Admin logs response contains %q: %s", forbidden, response.Body.String())
		}
	}

	invalidCursor := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/logs?cursor=01", nil)
	invalidCursor.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	invalidResponse := httptest.NewRecorder()
	handler.ServeHTTP(invalidResponse, invalidCursor)
	if invalidResponse.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor status = %d, want 400: %s", invalidResponse.Code, invalidResponse.Body.String())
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
		logger,
		userService,
	)
	userRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/logs", nil)
	userRequest.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-user-session"})
	userResponse := httptest.NewRecorder()
	userHandler.ServeHTTP(userResponse, userRequest)
	if userResponse.Code != http.StatusForbidden {
		t.Fatalf("User logs access = %d, want 403: %s", userResponse.Code, userResponse.Body.String())
	}
}

func TestAdminLogsReportNotConfiguredWithoutSafeLogger(t *testing.T) {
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
		slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
		service,
	)
	request := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/logs", nil)
	request.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var page admin.LogsPage
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &page) != nil {
		t.Fatalf("unconfigured Admin logs response = %d %s", response.Code, response.Body.String())
	}
	if page.Status != "not_configured" || page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil {
		t.Fatalf("unexpected unconfigured log page: %s", response.Body.String())
	}
}
