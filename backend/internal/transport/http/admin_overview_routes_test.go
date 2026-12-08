package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/admin"
	"example.com/orbit/backend/internal/auth"
)

type fakeAdminOverviewService struct {
	overview admin.Overview
	err      error
}

func (f fakeAdminOverviewService) Overview(context.Context) (admin.Overview, error) {
	return f.overview, f.err
}

type fakeAdminUserManagementService struct {
	page             auth.AdminUserPage
	auditPage        auth.AdminAuditPage
	listErr          error
	auditErr         error
	statusErr        error
	listCalls        int
	auditListCalls   int
	statusChangeCall int
	listPrincipal    auth.AdminMutationPrincipal
	auditPrincipal   auth.AdminMutationPrincipal
	lastStatus       string
}

func (f *fakeAdminUserManagementService) ListAdminUsers(
	_ context.Context,
	principal auth.AdminMutationPrincipal,
	_ int,
	_ string,
) (auth.AdminUserPage, error) {
	f.listCalls++
	f.listPrincipal = principal
	return f.page, f.listErr
}

func (f *fakeAdminUserManagementService) ListAdminAuditEvents(
	_ context.Context,
	principal auth.AdminMutationPrincipal,
	_ int,
	_ string,
) (auth.AdminAuditPage, error) {
	f.auditListCalls++
	f.auditPrincipal = principal
	return f.auditPage, f.auditErr
}

func (f *fakeAdminUserManagementService) ChangeAdminUserStatus(
	_ context.Context,
	_ auth.AdminMutationPrincipal,
	_, status, _, _ string,
) error {
	f.statusChangeCall++
	f.lastStatus = status
	return f.statusErr
}

type fakeOverviewElevationAuthService struct {
	*fakeAdminAuthService
	role string
}

func (f fakeOverviewElevationAuthService) AuthenticateAdminElevation(
	context.Context,
	string,
) (auth.ElevationPrincipal, error) {
	return auth.ElevationPrincipal{
		ElevationID: "synthetic-elevation-id",
		SessionID:   "synthetic-session-id",
		UserID:      "synthetic-admin-user",
		InstanceID:  "63c33fc7-fd12-41ca-9a1d-c3ff1885af80",
	}, nil
}

func (f fakeOverviewElevationAuthService) AdminAccessForElevation(
	_ context.Context,
	_ auth.ElevationPrincipal,
	instanceID string,
) (auth.AdminAccessInfo, error) {
	return auth.AdminAccessInfo{
		InstanceID:   instanceID,
		Role:         f.role,
		Capabilities: auth.CapabilitiesForRole(f.role),
	}, nil
}

type fakeAdminUsersConsoleService struct {
	*fakeAdminAuthService
	*fakeAdminUserManagementService
}

type fakeAdminUsersElevationService struct {
	fakeOverviewElevationAuthService
	*fakeAdminUserManagementService
}

type fakeUserAdminAuthService struct {
	*fakeAdminAuthService
}

type fakeUserAdminManagementService struct {
	*fakeAdminUsersConsoleService
}

func (f fakeUserAdminManagementService) AdminAccess(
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

func (fakeUserAdminAuthService) AdminAccess(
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

func TestAdminOverviewRequiresAdminSessionAndReturnsAggregatesOnly(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
	)
	service := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	overview := fakeAdminOverviewService{overview: admin.Overview{
		ActiveDevices:    2,
		WSConnections:    1,
		LocationIngest5m: 7,
		GeneratedAt:      time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
	}}
	handler := newRouter(
		"/orbit", instanceID, origin, "",
		nil, nil, nil, nil, nil, overview,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		service,
	)

	request := func(requestOrigin string, withCookie bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/overview", nil)
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if withCookie {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	if got := request("", false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous overview status = %d, want 401", got.Code)
	}
	if got := request("https://attacker.example", true); got.Code != http.StatusForbidden {
		t.Fatalf("cross-origin overview status = %d, want 403", got.Code)
	}
	response := request(origin, true)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Admin overview response status=%d headers=%v body=%s", response.Code, response.Header(), response.Body)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	expectedKeys := []string{"active_devices", "generated_at", "location_ingest_5m", "ws_connections"}
	actualKeys := make([]string, 0, len(payload))
	for key := range payload {
		actualKeys = append(actualKeys, key)
	}
	sort.Strings(actualKeys)
	if !reflect.DeepEqual(actualKeys, expectedKeys) {
		t.Fatalf("overview keys = %v, want %v", actualKeys, expectedKeys)
	}

	userHandler := newRouter(
		"/orbit", instanceID, origin, "",
		nil, nil, nil, nil, nil, overview,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		&fakeUserAdminAuthService{fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}},
	)
	userRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/overview", nil)
	userRequest.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
	userResponse := httptest.NewRecorder()
	userHandler.ServeHTTP(userResponse, userRequest)
	if userResponse.Code != http.StatusForbidden {
		t.Fatalf("User admin overview status = %d, want 403", userResponse.Code)
	}

	elevationAuth := fakeOverviewElevationAuthService{
		fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
		role:                 auth.RoleAdmin,
	}
	elevationHandler := newRouter(
		"/orbit", instanceID, origin, "",
		nil, nil, nil, nil, nil, overview,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
		elevationAuth,
	)
	elevationRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/overview", nil)
	elevationRequest.Header.Set("Authorization", "Bearer synthetic-elevation-token")
	elevationResponse := httptest.NewRecorder()
	elevationHandler.ServeHTTP(elevationResponse, elevationRequest)
	if elevationResponse.Code != http.StatusOK {
		t.Fatalf("Android elevation overview status = %d, body=%s", elevationResponse.Code, elevationResponse.Body)
	}
}

func TestAdminUserRoutesRequireCapabilityAndKeepResponsesMinimal(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
		userID     = "8f9d8c80-2e08-4e28-a3af-186ddc271834"
	)
	users := &fakeAdminUserManagementService{
		page: auth.AdminUserPage{
			Items: []auth.AdminUserSummary{{
				ID: userID, DisplayName: "Synthetic User", Status: "active",
				CreatedAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
			}},
		},
		auditPage: auth.AdminAuditPage{
			Items: []auth.AdminAuditEvent{{
				ID: "42", ActorID: userID, Action: "admin.user.suspended",
				TargetType: "user", TargetID: userID, Result: "success",
				RequestID:  "request-42",
				OccurredAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
			}},
		},
	}
	adminService := &fakeAdminUsersConsoleService{
		fakeAdminAuthService:           &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
		fakeAdminUserManagementService: users,
	}
	newHandler := func(service AuthService) http.Handler {
		return newRouter(
			"/orbit", instanceID, origin, "",
			nil, nil, nil, nil, nil, nil,
			func(context.Context) error { return nil },
			func(context.Context) error { return nil },
			slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)),
			service,
		)
	}
	request := func(handler http.Handler, method, path, requestOrigin string, withAuth bool) *httptest.ResponseRecorder {
		t.Helper()
		var body io.Reader
		if method == http.MethodPost {
			body = bytes.NewReader([]byte(`{"reason":"Approved for synthetic test"}`))
		}
		req := httptest.NewRequest(method, path, body)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if withAuth {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
			req.AddCookie(&http.Cookie{Name: adminCSRFCookie, Value: "synthetic-admin-csrf"})
			req.Header.Set("X-CSRF-Token", "synthetic-admin-csrf")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	handler := newHandler(adminService)
	if got := request(handler, http.MethodGet, "/orbit/api/v1/admin/users", "", false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list status=%d want 401", got.Code)
	}
	if users.listCalls != 0 {
		t.Fatal("anonymous user list reached the service")
	}
	if got := request(handler, http.MethodGet, "/orbit/api/v1/admin/audit-events", "", false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous audit list status=%d want 401", got.Code)
	}
	if users.auditListCalls != 0 {
		t.Fatal("anonymous audit list reached the service")
	}
	if got := request(handler, http.MethodGet, "/orbit/api/v1/admin/users", "https://attacker.example", true); got.Code != http.StatusForbidden {
		t.Fatalf("cross-origin list status=%d want 403", got.Code)
	}
	if got := request(handler, http.MethodGet, "/orbit/api/v1/admin/audit-events", "https://attacker.example", true); got.Code != http.StatusForbidden {
		t.Fatalf("cross-origin audit list status=%d want 403", got.Code)
	}
	response := request(handler, http.MethodGet, "/orbit/api/v1/admin/users?limit=1", origin, true)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Admin list status=%d headers=%v body=%s", response.Code, response.Header(), response.Body)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload) != 2 || payload["items"] == nil || payload["next_cursor"] == nil {
		t.Fatalf("user list top-level fields = %v", payload)
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(payload["items"], &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || len(items[0]) != 5 {
		t.Fatalf("user summary fields = %v", items)
	}
	if users.listPrincipal.SessionID != "synthetic-admin-session-id" ||
		users.listPrincipal.UserID != "synthetic-admin-user" ||
		users.listPrincipal.InstanceID != instanceID ||
		users.listPrincipal.ElevationID != "" {
		t.Fatalf("Console principal not bound to list query: %+v", users.listPrincipal)
	}
	for _, forbidden := range []string{"email", "lat", "lon", "speed_kph", "current_place"} {
		if _, exists := items[0][forbidden]; exists {
			t.Fatalf("user summary exposed forbidden field %q", forbidden)
		}
	}
	auditResponse := request(
		handler, http.MethodGet, "/orbit/api/v1/admin/audit-events?limit=10", origin, true,
	)
	if auditResponse.Code != http.StatusOK ||
		auditResponse.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Admin audit list status=%d headers=%v body=%s",
			auditResponse.Code, auditResponse.Header(), auditResponse.Body)
	}
	var auditPayload map[string]json.RawMessage
	if err := json.Unmarshal(auditResponse.Body.Bytes(), &auditPayload); err != nil {
		t.Fatal(err)
	}
	if len(auditPayload) != 2 ||
		auditPayload["items"] == nil || auditPayload["next_cursor"] == nil {
		t.Fatalf("audit list top-level fields = %v", auditPayload)
	}
	var auditItems []map[string]json.RawMessage
	if err := json.Unmarshal(auditPayload["items"], &auditItems); err != nil {
		t.Fatal(err)
	}
	if len(auditItems) != 1 || len(auditItems[0]) != 8 {
		t.Fatalf("audit event fields = %v", auditItems)
	}
	for _, forbidden := range []string{
		"reason", "metadata", "email", "lat", "lon", "speed_kph", "current_place", "token",
	} {
		if _, exists := auditItems[0][forbidden]; exists {
			t.Fatalf("audit event exposed forbidden field %q", forbidden)
		}
	}
	if users.auditPrincipal.SessionID != "synthetic-admin-session-id" ||
		users.auditPrincipal.UserID != "synthetic-admin-user" ||
		users.auditPrincipal.InstanceID != instanceID ||
		users.auditPrincipal.ElevationID != "" {
		t.Fatalf("Console principal not bound to audit query: %+v", users.auditPrincipal)
	}

	userService := &fakeUserAdminManagementService{
		fakeAdminUsersConsoleService: adminService,
	}
	userHandler := newHandler(userService)
	if got := request(userHandler, http.MethodGet, "/orbit/api/v1/admin/users", origin, true); got.Code != http.StatusForbidden {
		t.Fatalf("User list status=%d want 403", got.Code)
	}
	if users.listCalls != 1 {
		t.Fatalf("User list reached service; list calls=%d", users.listCalls)
	}
	if got := request(userHandler, http.MethodGet, "/orbit/api/v1/admin/audit-events", origin, true); got.Code != http.StatusForbidden {
		t.Fatalf("User audit list status=%d want 403", got.Code)
	}
	if users.auditListCalls != 1 {
		t.Fatalf("User audit list reached service; audit calls=%d", users.auditListCalls)
	}
	if got := request(handler, http.MethodPost, "/orbit/api/v1/admin/users/"+userID+"/suspend", origin, true); got.Code != http.StatusNoContent {
		t.Fatalf("Admin suspend status=%d body=%s", got.Code, got.Body)
	}
	if users.statusChangeCall != 1 || users.lastStatus != "suspended" {
		t.Fatalf("suspend service call=%d status=%q", users.statusChangeCall, users.lastStatus)
	}
	if got := request(handler, http.MethodPost, "/orbit/api/v1/admin/users/"+userID+"/reactivate", origin, true); got.Code != http.StatusNoContent {
		t.Fatalf("Admin reactivate status=%d body=%s", got.Code, got.Body)
	}
	if users.statusChangeCall != 2 || users.lastStatus != "active" {
		t.Fatalf("reactivate service call=%d status=%q", users.statusChangeCall, users.lastStatus)
	}

	elevationUsers := &fakeAdminUserManagementService{
		page:      users.page,
		auditPage: users.auditPage,
	}
	elevationService := fakeAdminUsersElevationService{
		fakeOverviewElevationAuthService: fakeOverviewElevationAuthService{
			fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
			role:                 auth.RoleAdmin,
		},
		fakeAdminUserManagementService: elevationUsers,
	}
	elevationHandler := newHandler(elevationService)
	elevationRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/users", nil)
	elevationRequest.Header.Set("Authorization", "Bearer synthetic-elevation-token")
	elevationResponse := httptest.NewRecorder()
	elevationHandler.ServeHTTP(elevationResponse, elevationRequest)
	if elevationResponse.Code != http.StatusOK || elevationUsers.listCalls != 1 {
		t.Fatalf("Android elevation list status=%d body=%s calls=%d", elevationResponse.Code, elevationResponse.Body, elevationUsers.listCalls)
	}
	if elevationUsers.listPrincipal.SessionID != "synthetic-session-id" ||
		elevationUsers.listPrincipal.UserID != "synthetic-admin-user" ||
		elevationUsers.listPrincipal.ElevationID != "synthetic-elevation-id" ||
		elevationUsers.listPrincipal.InstanceID != instanceID {
		t.Fatalf("Android principal not bound to list query: %+v", elevationUsers.listPrincipal)
	}
	elevationAuditRequest := httptest.NewRequest(
		http.MethodGet, "/orbit/api/v1/admin/audit-events", nil,
	)
	elevationAuditRequest.Header.Set("Authorization", "Bearer synthetic-elevation-token")
	elevationAuditResponse := httptest.NewRecorder()
	elevationHandler.ServeHTTP(elevationAuditResponse, elevationAuditRequest)
	if elevationAuditResponse.Code != http.StatusOK || elevationUsers.auditListCalls != 1 {
		t.Fatalf("Android elevation audit status=%d body=%s calls=%d",
			elevationAuditResponse.Code, elevationAuditResponse.Body, elevationUsers.auditListCalls)
	}
	if elevationUsers.auditPrincipal.SessionID != "synthetic-session-id" ||
		elevationUsers.auditPrincipal.UserID != "synthetic-admin-user" ||
		elevationUsers.auditPrincipal.ElevationID != "synthetic-elevation-id" ||
		elevationUsers.auditPrincipal.InstanceID != instanceID {
		t.Fatalf("Android audit principal not bound to query: %+v", elevationUsers.auditPrincipal)
	}
}

func TestAdminServicesRouteRequiresCapabilityAndHidesDependencyErrors(t *testing.T) {
	const (
		instanceID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80"
		origin     = "https://console.example.invalid"
	)
	databaseCalls := 0
	redisCalls := 0
	adminAuth := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	handler := NewRouterWithConsoleOrigin(
		"/orbit",
		instanceID,
		origin,
		func(context.Context) error {
			databaseCalls++
			return nil
		},
		func(context.Context) error {
			redisCalls++
			return errors.New("redis://synthetic:private-secret@host")
		},
		slog.Default(),
		adminAuth,
	)
	request := func(handler http.Handler, requestOrigin string, withSession bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/services", nil)
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if withSession {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
			req.AddCookie(&http.Cookie{Name: adminCSRFCookie, Value: "synthetic-admin-csrf"})
			req.Header.Set("X-CSRF-Token", "synthetic-admin-csrf")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	if got := request(handler, origin, false); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous services status=%d want 401", got.Code)
	}
	if got := request(handler, "https://attacker.example", true); got.Code != http.StatusForbidden {
		t.Fatalf("cross-origin services status=%d want 403", got.Code)
	}
	if databaseCalls != 0 || redisCalls != 0 {
		t.Fatalf("unauthorized requests ran dependency probes: db=%d redis=%d", databaseCalls, redisCalls)
	}

	response := request(handler, origin, true)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin services status=%d headers=%v body=%s", response.Code, response.Header(), response.Body)
	}
	var snapshot admin.ServicesSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	want := []admin.ServiceStatus{
		{Name: "api", Status: "healthy"},
		{Name: "postgres", Status: "healthy"},
		{Name: "redis", Status: "down"},
	}
	if len(snapshot.Items) != len(want) {
		t.Fatalf("service items=%+v", snapshot.Items)
	}
	for index := range want {
		if snapshot.Items[index].Name != want[index].Name ||
			snapshot.Items[index].Status != want[index].Status ||
			snapshot.Items[index].UpdatedAt.IsZero() {
			t.Fatalf("service item[%d]=%+v want name/status=%+v with timestamp", index, snapshot.Items[index], want[index])
		}
	}
	if databaseCalls != 1 || redisCalls != 1 {
		t.Fatalf("dependency probes db=%d redis=%d, want one each", databaseCalls, redisCalls)
	}
	if strings.Contains(response.Body.String(), "private-secret") ||
		strings.Contains(response.Body.String(), "redis://") {
		t.Fatalf("response leaked dependency error: %s", response.Body)
	}

	userAuth := fakeUserAdminAuthService{
		fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}},
	}
	userHandler := NewRouterWithConsoleOrigin(
		"/orbit",
		instanceID,
		origin,
		func(context.Context) error {
			databaseCalls++
			return nil
		},
		func(context.Context) error {
			redisCalls++
			return nil
		},
		slog.Default(),
		userAuth,
	)
	if got := request(userHandler, origin, true); got.Code != http.StatusForbidden {
		t.Fatalf("User services status=%d want 403", got.Code)
	}
	if databaseCalls != 1 || redisCalls != 1 {
		t.Fatalf("User request ran dependency probes: db=%d redis=%d", databaseCalls, redisCalls)
	}
}
