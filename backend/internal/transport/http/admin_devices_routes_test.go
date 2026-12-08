package httptransport

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
)

type fakeAdminDeviceManagementService struct {
	page      auth.AdminDevicePage
	calls     int
	principal auth.AdminMutationPrincipal
	limit     int
	cursor    string
}

func (f *fakeAdminDeviceManagementService) ListAdminDevices(
	_ context.Context,
	principal auth.AdminMutationPrincipal,
	limit int,
	cursor string,
) (auth.AdminDevicePage, error) {
	f.calls++
	f.principal = principal
	f.limit = limit
	f.cursor = cursor
	return f.page, nil
}

type fakeAdminDevicesConsoleService struct {
	*fakeAdminAuthService
	*fakeAdminDeviceManagementService
}

type fakeUserAdminDevicesConsoleService struct {
	*fakeAdminDevicesConsoleService
}

func (fakeUserAdminDevicesConsoleService) AdminAccess(
	_ context.Context,
	_ auth.AdminSessionPrincipal,
	instanceID string,
) (auth.AdminAccessInfo, error) {
	return auth.AdminAccessInfo{
		InstanceID:   instanceID,
		Role:         auth.RoleUser,
		Capabilities: auth.CapabilitiesForRole(auth.RoleUser),
	}, nil
}

func TestAdminDeviceRouteRequiresCapabilityAndReturnsMinimalPagedFields(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
		deviceRef  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	lastSeen := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	appVersion := "0.4.0"
	devices := &fakeAdminDeviceManagementService{
		page: auth.AdminDevicePage{
			Items: []auth.AdminDeviceSummary{{
				DeviceRef: deviceRef, Platform: "android", AppVersion: &appVersion,
				Status: "active", LastSeenAt: &lastSeen,
			}},
		},
	}
	authService := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	service := &fakeAdminDevicesConsoleService{
		fakeAdminAuthService:             authService,
		fakeAdminDeviceManagementService: devices,
	}
	handler := NewRouterWithConsoleOrigin(
		"/orbit", instanceID, origin,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.Default(), service,
	)
	request := func(requestOrigin string, withSession bool, query string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/devices"+query, nil)
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if withSession {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	if response := request(origin, false, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous device list status=%d body=%s", response.Code, response.Body)
	}
	if response := request("https://attacker.example", true, ""); response.Code != http.StatusForbidden {
		t.Fatalf("wrong-origin device list status=%d body=%s", response.Code, response.Body)
	}
	if devices.calls != 0 {
		t.Fatalf("unauthorized device list reached service %d times", devices.calls)
	}

	response := request(origin, true, "?limit=25&cursor="+deviceRef)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin device list status=%d headers=%v body=%s", response.Code, response.Header(), response.Body)
	}
	if devices.calls != 1 || devices.limit != 25 || devices.cursor != deviceRef ||
		devices.principal.InstanceID != instanceID ||
		devices.principal.UserID != "synthetic-admin-user" ||
		devices.principal.SessionID != "synthetic-admin-session-id" {
		t.Fatalf("device query was not bound to authenticated principal/page: %+v %+v",
			devices.principal, devices)
	}
	var page auth.AdminDevicePage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].DeviceRef != deviceRef {
		t.Fatalf("unexpected device page: %+v", page)
	}
	for _, forbidden := range []string{
		`"id"`, `"name"`, `"user_id"`, `"email"`, `"battery_shared"`,
		`"lat"`, `"lon"`, `"speed_kph"`, `"current_place"`,
	} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("device summary leaked %s: %s", forbidden, response.Body)
		}
	}

	userService := &fakeAdminDevicesConsoleService{
		fakeAdminAuthService:             &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
		fakeAdminDeviceManagementService: &fakeAdminDeviceManagementService{},
	}
	userHandler := NewRouterWithConsoleOrigin(
		"/orbit", instanceID, origin,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.Default(), fakeUserAdminDevicesConsoleService{userService},
	)
	if response = requestWithHandler(userHandler, origin, true); response.Code != http.StatusForbidden {
		t.Fatalf("User device list status=%d body=%s", response.Code, response.Body)
	}
	if userService.calls != 0 {
		t.Fatalf("User request reached device service %d times", userService.calls)
	}
}

func requestWithHandler(handler http.Handler, origin string, withSession bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/devices", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if withSession {
		req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}
