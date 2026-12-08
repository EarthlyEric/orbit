package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"example.com/orbit/backend/internal/buildinfo"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/device"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/observability"
	"example.com/orbit/backend/internal/social"
)

type fakeAuthService struct {
	registerCalls int
	loginCalls    int
	refreshCalls  int
	profileCalls  int
	logoutCalls   int
	deviceID      *string
	registerErr   error
}

type fakeAdminAuthService struct {
	*fakeAuthService
	beginErr          error
	completeErr       error
	principalErr      error
	logoutErr         error
	stepUpErr         error
	beginCalls        int
	completeCalls     int
	authenticateCalls int
	logoutAdminCalls  int
	stepUpCalls       int
	stepUpInstanceID  string
}

func (f *fakeAdminAuthService) BeginAdminLogin(context.Context, string, string) (auth.AdminLoginChallenge, error) {
	f.beginCalls++
	if f.beginErr != nil {
		return auth.AdminLoginChallenge{}, f.beginErr
	}
	return auth.AdminLoginChallenge{
		Token:     "synthetic-admin-challenge",
		ExpiresAt: time.Now().Add(2 * time.Minute),
	}, nil
}

func (f *fakeAdminAuthService) CompleteAdminLogin(context.Context, string, string) (auth.AdminLoginSession, error) {
	f.completeCalls++
	if f.completeErr != nil {
		return auth.AdminLoginSession{}, f.completeErr
	}
	return auth.AdminLoginSession{
		Token:     "synthetic-admin-session",
		CSRFToken: "synthetic-admin-csrf",
		ExpiresAt: time.Now().Add(8 * time.Hour),
	}, nil
}

func (f *fakeAdminAuthService) AuthenticateAdminSession(context.Context, string) (auth.AdminSessionPrincipal, error) {
	f.authenticateCalls++
	if f.principalErr != nil {
		return auth.AdminSessionPrincipal{}, f.principalErr
	}
	return auth.AdminSessionPrincipal{SessionID: "synthetic-admin-session-id", UserID: "synthetic-admin-user"}, nil
}

func (f *fakeAdminAuthService) AdminAccess(_ context.Context, _ auth.AdminSessionPrincipal, instanceID string) (auth.AdminAccessInfo, error) {
	return auth.AdminAccessInfo{
		InstanceID:   instanceID,
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}, nil
}

func (f *fakeAdminAuthService) LogoutAdminSession(context.Context, auth.AdminSessionPrincipal, string) error {
	f.logoutAdminCalls++
	return f.logoutErr
}

func (f *fakeAdminAuthService) StepUpAdmin(_ context.Context, _ auth.Principal, _, _, instanceID string) (auth.AdminElevation, error) {
	f.stepUpCalls++
	f.stepUpInstanceID = instanceID
	return auth.AdminElevation{Token: "synthetic-elevation", ExpiresAt: time.Now().Add(5 * time.Minute)}, f.stepUpErr
}

func (f *fakeAdminAuthService) AuthenticateAdminElevation(context.Context, string) (auth.ElevationPrincipal, error) {
	return auth.ElevationPrincipal{}, auth.ErrUnauthenticated
}

func (f *fakeAdminAuthService) AdminAccessForElevation(context.Context, auth.ElevationPrincipal, string) (auth.AdminAccessInfo, error) {
	return auth.AdminAccessInfo{}, auth.ErrUnauthenticated
}

type fakeSocialService struct {
	calls int
}

type fakeDeviceService struct {
	calls           int
	principal       auth.Principal
	registeredInput device.RegisterInput
	updatedInput    device.UpdateInput
}

type fakeLocationService struct {
	calls       int
	ingestOwner string
	ingestInput location.IngestInput
	own         *location.VisibleLocation
	friends     []location.VisibleLocation
	err         error
}

type fakeLocationHistoryService struct {
	*fakeLocationService
	preferencesOwner string
	tripsViewer      string
	tripsOwner       string
	routeViewer      string
	routeOwner       string
	routePage        location.HistoryRoutePage
	tripsErr         error
	routeErr         error
}

func (f *fakeLocationService) Ingest(_ context.Context, ownerID string, input location.IngestInput) (location.IngestReceipt, error) {
	f.calls++
	f.ingestOwner = ownerID
	f.ingestInput = input
	return location.IngestReceipt{EventID: input.ClientEventID, ReceivedAt: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}, f.err
}

func (f *fakeLocationService) LatestForOwner(context.Context, string) (*location.VisibleLocation, error) {
	f.calls++
	return f.own, f.err
}

func (f *fakeLocationService) LatestForFriends(context.Context, string) ([]location.VisibleLocation, error) {
	f.calls++
	return f.friends, f.err
}

func (f *fakeLocationHistoryService) HistoryPreferences(_ context.Context, ownerID string) (location.HistoryPreferences, error) {
	f.preferencesOwner = ownerID
	return location.HistoryPreferences{Enabled: false, RetentionDays: 30, MaxRetentionDays: 30}, nil
}

func (*fakeLocationHistoryService) SetHistoryPreferences(_ context.Context, _ string, update location.HistoryPreferenceUpdate) (location.HistoryPreferences, error) {
	return location.HistoryPreferences{Enabled: update.Enabled, RetentionDays: update.RetentionDays, MaxRetentionDays: 30}, nil
}

func (*fakeLocationHistoryService) ClearHistory(context.Context, string) error {
	return nil
}

func (f *fakeLocationHistoryService) ListHistoryTrips(_ context.Context, viewerID, ownerID string, _ location.HistoryTripQuery) (location.HistoryTripPage, error) {
	f.tripsViewer, f.tripsOwner = viewerID, ownerID
	return location.HistoryTripPage{}, f.tripsErr
}

func (f *fakeLocationHistoryService) ListHistoryRoute(_ context.Context, viewerID, ownerID string, _ location.HistoryRouteQuery) (location.HistoryRoutePage, error) {
	f.routeViewer, f.routeOwner = viewerID, ownerID
	return f.routePage, f.routeErr
}

func (f *fakeDeviceService) List(_ context.Context, principal auth.Principal) ([]device.Device, error) {
	f.calls++
	f.principal = principal
	return []device.Device{}, nil
}

func (f *fakeDeviceService) Register(_ context.Context, principal auth.Principal, input device.RegisterInput) (device.Device, error) {
	f.calls++
	f.principal = principal
	f.registeredInput = input
	return device.Device{
		ID: input.ID, Name: input.Name, Platform: input.Platform, Status: "active",
	}, nil
}

func (f *fakeDeviceService) Update(_ context.Context, principal auth.Principal, _ string, input device.UpdateInput) (device.Device, error) {
	f.calls++
	f.principal = principal
	f.updatedInput = input
	return device.Device{ID: "00000000-0000-4000-8000-000000000003", Status: "active"}, nil
}

func (f *fakeDeviceService) Revoke(_ context.Context, principal auth.Principal, _ string) error {
	f.calls++
	f.principal = principal
	return nil
}

func (f *fakeSocialService) ListFriends(context.Context, string) ([]social.Friendship, error) {
	f.calls++
	return nil, nil
}

func (f *fakeSocialService) Invite(context.Context, string, string) (social.Friendship, error) {
	f.calls++
	return social.Friendship{}, nil
}

func (f *fakeSocialService) AcceptInvitation(context.Context, string, string) (social.Friendship, error) {
	f.calls++
	return social.Friendship{}, nil
}

func (f *fakeSocialService) DeclineInvitation(context.Context, string, string) (social.Friendship, error) {
	f.calls++
	return social.Friendship{}, nil
}

func (f *fakeSocialService) BlockFriend(context.Context, string, string) (social.Friendship, error) {
	f.calls++
	return social.Friendship{}, nil
}

func (f *fakeSocialService) RemoveFriend(context.Context, string, string) error {
	f.calls++
	return nil
}

func (f *fakeSocialService) ListGrants(context.Context, string) ([]social.Grant, error) {
	f.calls++
	return nil, nil
}

func (f *fakeSocialService) PutGrant(context.Context, string, string, social.GrantInput) (social.Grant, error) {
	f.calls++
	return social.Grant{}, nil
}

func (f *fakeSocialService) RevokeGrant(context.Context, string, string) error {
	f.calls++
	return nil
}

func (f *fakeAuthService) Register(_ context.Context, _, _, displayName, _ string) (auth.User, error) {
	f.registerCalls++
	if f.registerErr != nil {
		return auth.User{}, f.registerErr
	}
	return auth.User{ID: "synthetic-user", DisplayName: displayName, Status: "active", Role: "user"}, nil
}

func (f *fakeAuthService) Login(context.Context, string, string) (auth.TokenPair, error) {
	f.loginCalls++
	return auth.TokenPair{AccessToken: "synthetic-access-token", RefreshToken: "synthetic-refresh-token", TokenType: "Bearer", ExpiresIn: 900}, nil
}

func (f *fakeAuthService) Refresh(context.Context, string) (auth.TokenPair, error) {
	f.refreshCalls++
	return auth.TokenPair{AccessToken: "next-access", RefreshToken: "next-refresh", TokenType: "Bearer", ExpiresIn: 900}, nil
}

func (f *fakeAuthService) Authenticate(_ context.Context, token string) (auth.Principal, error) {
	if token != "synthetic-access-token" {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	return auth.Principal{SessionID: "synthetic-session", UserID: "synthetic-user", DeviceID: f.deviceID}, nil
}

func (f *fakeAuthService) Profile(_ context.Context, principal auth.Principal) (auth.UserProfile, error) {
	f.profileCalls++
	if principal.UserID != "synthetic-user" {
		return auth.UserProfile{}, auth.ErrUnauthenticated
	}
	return auth.UserProfile{
		User:         auth.User{ID: principal.UserID, DisplayName: "Synthetic Person", Status: "active", Role: auth.RoleUser},
		Capabilities: auth.CapabilitiesForRole(auth.RoleUser),
	}, nil
}

func (f *fakeAuthService) Logout(context.Context, auth.Principal) error {
	f.logoutCalls++
	return nil
}

func TestDiscoveryPrefixContract(t *testing.T) {
	for _, prefix := range []string{"", "/orbit", "/services/orbit"} {
		t.Run(prefix, func(t *testing.T) {
			var logs bytes.Buffer
			ok := func(context.Context) error { return nil }
			h := NewRouter(prefix, "c72afe01-00b0-4000-8000-000000000001", ok, ok, slog.New(slog.NewJSONHandler(&logs, nil)))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", prefix+"/.well-known/orbit?token=never-log-this", nil))
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			var d map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
			// Unstamped test binaries are debug builds: no build_commit is advertised.
			if len(d) != 7 {
				t.Fatalf("discovery leaks unexpected fields: %s", w.Body.String())
			}
			var discovery Discovery
			_ = json.Unmarshal(w.Body.Bytes(), &discovery)
			if discovery.BuildChannel != "debug" || discovery.BuildCommit != "" || discovery.ServerVersion != "0.0.0-debug" {
				t.Fatalf("unexpected build identity: %+v", discovery)
			}
			if discovery.Product != "orbit" || discovery.APIBasePath != "/api/v1" || discovery.InstanceID != "c72afe01-00b0-4000-8000-000000000001" || len(discovery.APIVersions) != 1 || discovery.APIVersions[0] != 1 || len(discovery.AuthModes) != 1 || discovery.AuthModes[0] != "password" {
				t.Fatal(discovery)
			}
			if strings.Contains(logs.String(), "never-log-this") || strings.Contains(logs.String(), ".well-known") {
				t.Fatal("sensitive request data logged")
			}
			if prefix != "" {
				w = httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest("GET", "/.well-known/orbit", nil))
				if w.Code != 404 {
					t.Fatal("prefix bypass")
				}
			}
		})
	}
}

func TestDiscoveryAdvertisesOnlyConfiguredMapStyleURL(t *testing.T) {
	ok := func(context.Context) error { return nil }
	h := NewRouterWithRealtimeAndMapStyle(
		"", "c72afe01-00b0-4000-8000-000000000001", "", "https://tiles.example.invalid/orbit/style.json",
		ok, ok, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
		nil, nil, nil, nil, nil,
	)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/orbit", nil))
	var discovery Discovery
	if err := json.Unmarshal(w.Body.Bytes(), &discovery); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || discovery.MapStyleURL != "https://tiles.example.invalid/orbit/style.json" ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected discovery response: %d %s", w.Code, w.Body.String())
	}
}

type registrationModeAuthService struct {
	*fakeAuthService
	mode string
}

func (s registrationModeAuthService) RegistrationMode(context.Context) string { return s.mode }

func TestDiscoveryAdvertisesServerRegistrationModeHint(t *testing.T) {
	ok := func(context.Context) error { return nil }
	for _, mode := range []string{"invite_only", "open", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			h := NewRouter("", "c72afe01-00b0-4000-8000-000000000001", ok, ok,
				slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)),
				registrationModeAuthService{fakeAuthService: &fakeAuthService{}, mode: mode})
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/orbit", nil))
			var discovery Discovery
			if err := json.Unmarshal(w.Body.Bytes(), &discovery); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || discovery.RegistrationMode != mode {
				t.Fatalf("unexpected discovery: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestMeReturnsEffectiveInvitePermissionHint(t *testing.T) {
	ok := func(context.Context) error { return nil }
	h := NewRouter("", "synthetic-instance", ok, ok, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), &fakeAuthService{})
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer synthetic-access-token")
	h.ServeHTTP(w, req)
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || string(body["can_invite_users"]) != "false" {
		t.Fatalf("unexpected /me: %d %s", w.Code, w.Body.String())
	}
}

func TestAuthRoutesRejectRoleInjectionAndDoNotLogCredentials(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeAuthService{}
	ok := func(context.Context) error { return nil }
	h := NewRouter("/orbit", "synthetic-instance", ok, ok, slog.New(slog.NewJSONHandler(&logs, nil)), service)

	roleInjection := `{"username":"synthetic-person-login","password":"synthetic-password","display_name":"Synthetic Person","role":"owner"}`
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/register", strings.NewReader(roleInjection)))
	if w.Code != http.StatusBadRequest || service.registerCalls != 0 {
		t.Fatalf("role injection reached registration: status=%d calls=%d", w.Code, service.registerCalls)
	}

	registerBody := `{"username":"synthetic-person-login","password":"synthetic-password","display_name":"Synthetic Person","invite_code":"synthetic-invite"}`
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/register", strings.NewReader(registerBody)))
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"role":"user"`) {
		t.Fatalf("register response: %d %s", w.Code, w.Body.String())
	}

	loginBody := `{"username":"synthetic-person-login","password":"synthetic-password"}`
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/login", strings.NewReader(loginBody)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "synthetic-access-token") {
		t.Fatalf("login response: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"synthetic-refresh-token"}`)))
	if w.Code != http.StatusOK || service.refreshCalls != 1 {
		t.Fatalf("refresh response: %d %s", w.Code, w.Body.String())
	}

	profileRequest := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/me", nil)
	profileRequest.Header.Set("Authorization", "Bearer synthetic-access-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, profileRequest)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":"synthetic-user"`) ||
		!strings.Contains(w.Body.String(), `"role":"user"`) ||
		!strings.Contains(w.Body.String(), `"capabilities":[]`) ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("profile response: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/orbit/api/v1/me", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("profile without bearer must be denied: %d", w.Code)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/logout", nil)
	logoutRequest.Header.Set("Authorization", "Bearer synthetic-access-token")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, logoutRequest)
	if w.Code != http.StatusNoContent || service.logoutCalls != 1 {
		t.Fatalf("logout response: %d calls=%d", w.Code, service.logoutCalls)
	}

	unauthenticated := httptest.NewRecorder()
	h.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodPost, "/orbit/api/v1/auth/logout", nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("logout without bearer must be denied: %d", unauthenticated.Code)
	}
	for _, secret := range []string{"synthetic-password", "synthetic-invite", "synthetic-access-token", "synthetic-refresh-token", "synthetic-person-login"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("request secret %q leaked into logs: %s", secret, logs.String())
		}
	}
}

func TestAuthRequestRejectsOversizeAndTrailingJSON(t *testing.T) {
	service := &fakeAuthService{}
	ok := func(context.Context) error { return nil }
	h := NewRouter("", "synthetic-instance", ok, ok, slog.Default(), service)
	for _, body := range []string{
		`{"username":"synthetic-person-login","password":"long enough password","display_name":"Name"} {}`,
		`{"username":"synthetic-person-login","password":"` + strings.Repeat("x", 9000) + `","display_name":"Name"}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("malformed/oversize body status=%d", w.Code)
		}
	}
	if service.registerCalls != 0 {
		t.Fatalf("invalid bodies reached service: %d", service.registerCalls)
	}
}

func TestAdminAuthUsesMFAChallengeAndSecureCookieSession(t *testing.T) {
	service := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	ok := func(context.Context) error { return nil }
	h := NewRouterWithConsoleOrigin(
		"/orbit", "synthetic-instance", "https://console.example", ok, ok, slog.Default(), service,
	)
	origin := "https://console.example"

	login := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/admin/auth/login",
		strings.NewReader(`{"username":"admin","password":"synthetic-admin-password"}`))
	login.Header.Set("Origin", origin)
	loginResponse := httptest.NewRecorder()
	h.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK || loginResponse.Body.String() != "{\"mfa_required\":true}\n" ||
		loginResponse.Header().Get("Cache-Control") != "no-store" ||
		strings.Contains(loginResponse.Body.String(), "synthetic-admin-challenge") {
		t.Fatalf("admin login response leaked a challenge or omitted no-store: %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	challengeCookie := findCookie(t, loginResponse.Result().Cookies(), adminMFAChallengeCookie)
	assertSecureAdminCookie(t, challengeCookie, true)
	if service.beginCalls != 1 {
		t.Fatalf("admin login service calls=%d", service.beginCalls)
	}

	verify := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/admin/auth/mfa/verify",
		strings.NewReader(`{"code":"123456"}`))
	verify.Header.Set("Origin", origin)
	verify.AddCookie(challengeCookie)
	verifyResponse := httptest.NewRecorder()
	h.ServeHTTP(verifyResponse, verify)
	if verifyResponse.Code != http.StatusNoContent || verifyResponse.Body.Len() != 0 {
		t.Fatalf("MFA verification must return an empty 204: %d %q", verifyResponse.Code, verifyResponse.Body.String())
	}
	sessionCookie := findCookie(t, verifyResponse.Result().Cookies(), adminSessionCookie)
	csrfCookie := findCookie(t, verifyResponse.Result().Cookies(), adminCSRFCookie)
	assertSecureAdminCookie(t, sessionCookie, true)
	assertSecureAdminCookie(t, csrfCookie, false)
	if service.completeCalls != 1 {
		t.Fatalf("MFA completion calls=%d", service.completeCalls)
	}

	access := httptest.NewRequest(http.MethodGet, "/orbit/api/v1/admin/access/me", nil)
	access.AddCookie(sessionCookie)
	accessResponse := httptest.NewRecorder()
	h.ServeHTTP(accessResponse, access)
	if accessResponse.Code != http.StatusOK ||
		!strings.Contains(accessResponse.Body.String(), `"instance_id":"synthetic-instance"`) ||
		!strings.Contains(accessResponse.Body.String(), `"role":"admin"`) ||
		strings.Contains(accessResponse.Body.String(), sessionCookie.Value) {
		t.Fatalf("Admin access response is invalid or leaked its cookie: %d %s", accessResponse.Code, accessResponse.Body.String())
	}

	crossOriginLogout := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/admin/auth/logout", nil)
	crossOriginLogout.Header.Set("Origin", "https://attacker.example")
	crossOriginLogout.Header.Set("X-CSRF-Token", csrfCookie.Value)
	crossOriginLogout.AddCookie(sessionCookie)
	crossOriginLogout.AddCookie(csrfCookie)
	crossOriginResponse := httptest.NewRecorder()
	h.ServeHTTP(crossOriginResponse, crossOriginLogout)
	if crossOriginResponse.Code != http.StatusForbidden || service.logoutAdminCalls != 0 {
		t.Fatalf("cross-origin logout was not rejected before service: status=%d calls=%d", crossOriginResponse.Code, service.logoutAdminCalls)
	}

	logout := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/admin/auth/logout", nil)
	logout.Header.Set("Origin", origin)
	logout.Header.Set("X-CSRF-Token", csrfCookie.Value)
	logout.AddCookie(sessionCookie)
	logout.AddCookie(csrfCookie)
	logoutResponse := httptest.NewRecorder()
	h.ServeHTTP(logoutResponse, logout)
	if logoutResponse.Code != http.StatusNoContent || service.logoutAdminCalls != 1 {
		t.Fatalf("same-origin CSRF-protected logout failed: status=%d calls=%d", logoutResponse.Code, service.logoutAdminCalls)
	}
	if clearCookie := findCookie(t, logoutResponse.Result().Cookies(), adminSessionCookie); clearCookie.MaxAge != -1 {
		t.Fatal("logout did not clear the admin session cookie")
	}
}

func TestAdminAuthRejectsWrongOriginAndUserWithGenericCredentials(t *testing.T) {
	ok := func(context.Context) error { return nil }
	service := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	h := NewRouterWithConsoleOrigin("", "synthetic-instance", "https://console.example", ok, ok, slog.Default(), service)
	loginBody := `{"username":"synthetic-person-login","password":"synthetic-password"}`

	wrongOrigin := httptest.NewRequest(http.MethodPost, "/api/v1/admin/auth/login", strings.NewReader(loginBody))
	wrongOrigin.Header.Set("Origin", "https://attacker.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, wrongOrigin)
	if w.Code != http.StatusForbidden || service.beginCalls != 0 {
		t.Fatalf("untrusted Origin reached admin login: status=%d calls=%d", w.Code, service.beginCalls)
	}

	service.beginErr = auth.ErrInvalidCredentials
	userAttempt := httptest.NewRequest(http.MethodPost, "/api/v1/admin/auth/login", strings.NewReader(loginBody))
	userAttempt.Header.Set("Origin", "https://console.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, userAttempt)
	if w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Body.String(), "Invalid credentials") ||
		strings.Contains(strings.ToLower(w.Body.String()), "user") {
		t.Fatalf("User denial was not generic: %d %s", w.Code, w.Body.String())
	}
}

func TestSocialAndAdminStepUpRoutesRequireBearer(t *testing.T) {
	ok := func(context.Context) error { return nil }
	service := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	socialService := &fakeSocialService{}
	h := NewRouterWithSocial("", "synthetic-instance", "https://console.example", ok, ok, slog.Default(), socialService, service)
	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/friends", ""},
		{http.MethodPost, "/api/v1/friends/invitations", `{"addressee_id":"00000000-0000-4000-8000-000000000002"}`},
		{http.MethodPut, "/api/v1/sharing/grants/00000000-0000-4000-8000-000000000002", `{"can_view_latest":true}`},
		{http.MethodDelete, "/api/v1/sharing/grants/00000000-0000-4000-8000-000000000002", ""},
		{http.MethodPost, "/api/v1/admin/access/step-up", `{"password":"synthetic password","mfa_code":"123456"}`},
	}
	for _, test := range requests {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without bearer: status=%d body=%s", test.method, test.path, w.Code, w.Body.String())
		}
	}
	if socialService.calls != 0 || service.stepUpCalls != 0 {
		t.Fatalf("unauthenticated requests reached protected services: social=%d step-up=%d", socialService.calls, service.stepUpCalls)
	}
}

func TestDeviceRoutesRequireBearerAndBindOwnerFromPrincipal(t *testing.T) {
	ok := func(context.Context) error { return nil }
	authService := &fakeAuthService{}
	deviceService := &fakeDeviceService{}
	h := NewRouterWithDevices(
		"", "synthetic-instance", "https://console.example", ok, ok, slog.Default(),
		nil, deviceService, authService,
	)
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/devices", ""},
		{http.MethodPost, "/api/v1/devices", `{"device_id":"00000000-0000-4000-8000-000000000003","name":"Phone","platform":"android"}`},
		{http.MethodPatch, "/api/v1/devices/00000000-0000-4000-8000-000000000003", `{"battery_shared":true}`},
		{http.MethodDelete, "/api/v1/devices/00000000-0000-4000-8000-000000000003", ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without bearer: status=%d", test.method, test.path, w.Code)
		}
	}
	if deviceService.calls != 0 {
		t.Fatalf("unauthenticated calls reached device service: %d", deviceService.calls)
	}

	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer synthetic-access-token")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	const deviceID = "00000000-0000-4000-8000-000000000003"
	created := request(http.MethodPost, "/api/v1/devices",
		`{"device_id":"`+deviceID+`","name":"Phone","platform":"android"}`)
	if created.Code != http.StatusCreated || deviceService.registeredInput.ID != deviceID ||
		deviceService.principal.UserID != "synthetic-user" {
		t.Fatalf("device registration did not use authenticated principal: status=%d input=%+v principal=%+v body=%s",
			created.Code, deviceService.registeredInput, deviceService.principal, created.Body.String())
	}
	if strings.Contains(created.Body.String(), "owner_id") || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("device response leaked an owner input or was cacheable: %s", created.Body.String())
	}
	if response := request(http.MethodPost, "/api/v1/devices",
		`{"device_id":"`+deviceID+`","name":"Phone","platform":"android","owner_id":"attacker"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("client-supplied owner was not rejected: status=%d body=%s", response.Code, response.Body.String())
	}
	patched := request(http.MethodPatch, "/api/v1/devices/"+deviceID, `{"battery_shared":true}`)
	if patched.Code != http.StatusOK || deviceService.updatedInput.BatteryShared == nil ||
		!*deviceService.updatedInput.BatteryShared {
		t.Fatalf("battery preference patch status=%d input=%+v", patched.Code, deviceService.updatedInput)
	}
	if response := request(http.MethodPatch, "/api/v1/devices/"+deviceID, `{}`); response.Code != http.StatusBadRequest {
		t.Fatalf("empty patch status=%d, want 400", response.Code)
	}
	if response := request(http.MethodDelete, "/api/v1/devices/"+deviceID, ""); response.Code != http.StatusNoContent {
		t.Fatalf("device revocation status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestHistorySettingsBindOwnerAndDeniedFriendRouteReturnsNoLocationOrPlace(t *testing.T) {
	ok := func(context.Context) error { return nil }
	authService := &fakeAuthService{}
	ownerID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	tripID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	historyService := &fakeLocationHistoryService{
		fakeLocationService: &fakeLocationService{},
		routePage: location.HistoryRoutePage{
			TripID: tripID,
			Points: []location.HistoryPoint{{Latitude: 25.033, Longitude: 121.5654}},
		},
		routeErr: location.ErrHistoryForbidden,
	}
	handler := NewRouterWithLocations(
		"", "synthetic-instance", "", ok, ok, slog.Default(),
		nil, nil, historyService, authService,
	)

	preferences := httptest.NewRequest(http.MethodGet, "/api/v1/me/location-history/preferences", nil)
	preferences.Header.Set("Authorization", "Bearer synthetic-access-token")
	preferencesResponse := httptest.NewRecorder()
	handler.ServeHTTP(preferencesResponse, preferences)
	if preferencesResponse.Code != http.StatusOK || historyService.preferencesOwner != "synthetic-user" {
		t.Fatalf("settings were not bound to authenticated owner: status=%d owner=%q body=%s",
			preferencesResponse.Code, historyService.preferencesOwner, preferencesResponse.Body.String())
	}

	route := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/users/"+ownerID+"/location-history/"+tripID+"/route?limit=1",
		nil,
	)
	route.Header.Set("Authorization", "Bearer synthetic-access-token")
	routeResponse := httptest.NewRecorder()
	handler.ServeHTTP(routeResponse, route)
	body := strings.ToLower(routeResponse.Body.String())
	if routeResponse.Code != http.StatusNotFound ||
		historyService.routeViewer != "synthetic-user" || historyService.routeOwner != ownerID ||
		strings.Contains(body, "25.033") || strings.Contains(body, "121.5654") ||
		strings.Contains(body, `"lat"`) || strings.Contains(body, `"lon"`) ||
		strings.Contains(body, "place") || strings.Contains(body, "route") {
		t.Fatalf("denied history route leaked location/place or wrong identities: status=%d viewer=%q owner=%q body=%s",
			routeResponse.Code, historyService.routeViewer, historyService.routeOwner, routeResponse.Body.String())
	}
}

func TestLocationRoutesRequireBearerAndBindIngestToSessionDevice(t *testing.T) {
	ok := func(context.Context) error { return nil }
	const deviceID = "00000000-0000-4000-8000-000000000003"
	sessionDeviceID := deviceID
	authService := &fakeAuthService{deviceID: &sessionDeviceID}
	locationService := &fakeLocationService{
		friends: []location.VisibleLocation{},
	}
	metrics := observability.NewMetrics()
	h := newRouterWithMetrics(
		"", "synthetic-instance", "https://console.example", "",
		nil, nil, locationService, nil, nil, nil, metrics,
		ok, ok, slog.Default(), authService,
	)

	unauthenticated := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/locations", `{}`},
		{http.MethodGet, "/api/v1/locations/me/latest", ""},
		{http.MethodGet, "/api/v1/locations/friends/latest", ""},
	}
	for _, test := range unauthenticated {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without bearer status=%d body=%s", test.method, test.path, response.Code, response.Body.String())
		}
	}
	if locationService.calls != 0 {
		t.Fatalf("unauthenticated request reached location service: %d", locationService.calls)
	}

	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer synthetic-access-token")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		return response
	}
	const eventID = "11111111-1111-4111-8111-111111111111"
	validBody := `{"client_event_id":"` + eventID + `","device_id":"` + deviceID +
		`","recorded_at":"2026-11-24T12:00:00Z","lat":25.033,"lon":121.5654,` +
		`"accuracy_m":8,"battery_pct":62,"is_charging":true,"speed_mps":4,` +
		`"speed_accuracy_mps":0.5}`
	mismatch := strings.Replace(validBody, deviceID, "00000000-0000-4000-8000-000000000004", 1)
	if response := request(http.MethodPost, "/api/v1/locations", mismatch); response.Code != http.StatusForbidden {
		t.Fatalf("foreign session device status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPost, "/api/v1/locations",
		strings.TrimSuffix(validBody, "}")+`,"owner_id":"attacker"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("client-supplied owner status=%d body=%s", response.Code, response.Body.String())
	}
	if locationService.calls != 0 {
		t.Fatalf("rejected location uploads reached service: %d", locationService.calls)
	}

	accepted := request(http.MethodPost, "/api/v1/locations", validBody)
	if accepted.Code != http.StatusAccepted || accepted.Header().Get("Cache-Control") != "no-store" ||
		locationService.calls != 1 || locationService.ingestOwner != "synthetic-user" ||
		locationService.ingestInput.DeviceID != deviceID ||
		locationService.ingestInput.ClientEventID != eventID ||
		locationService.ingestInput.IsCharging == nil || !*locationService.ingestInput.IsCharging ||
		locationService.ingestInput.SpeedMPS == nil || *locationService.ingestInput.SpeedMPS != 4 {
		t.Fatalf("authenticated location upload not bound/decoded: status=%d calls=%d owner=%q input=%+v body=%s",
			accepted.Code, locationService.calls, locationService.ingestOwner, locationService.ingestInput, accepted.Body.String())
	}
	if response := request(http.MethodGet, "/api/v1/locations/me/latest", ""); response.Code != http.StatusOK || response.Body.String() != "null\n" {
		t.Fatalf("empty own latest response status=%d body=%q", response.Code, response.Body.String())
	}
	if response := request(http.MethodGet, "/api/v1/locations/friends/latest", ""); response.Code != http.StatusOK ||
		response.Body.String() != "{\"items\":[]}\n" {
		t.Fatalf("empty friends latest response status=%d body=%q", response.Code, response.Body.String())
	}
	metricsResponse := httptest.NewRecorder()
	h.ServeHTTP(metricsResponse, httptest.NewRequest(http.MethodGet, "/internal/metrics", nil))
	metricsText := metricsResponse.Body.String()
	if !strings.Contains(metricsText, `orbit_location_ingest_total{result="accepted"} 1`) ||
		!strings.Contains(metricsText, `orbit_location_ingest_total{result="rejected"} 3`) {
		t.Fatalf("location ingest metrics did not count accepted/rejected requests:\n%s", metricsText)
	}
}

func TestAdminStepUpResponseMatchesContractAndUsesServerInstance(t *testing.T) {
	ok := func(context.Context) error { return nil }
	service := &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}
	h := NewRouterWithConsoleOrigin(
		"", "00000000-0000-4000-8000-000000000099", "https://console.example",
		ok, ok, slog.Default(), service,
	)
	req := httptest.NewRequest(
		http.MethodPost, "/api/v1/admin/access/step-up",
		strings.NewReader(`{"password":"synthetic password","mfa_code":"123456"}`),
	)
	req.Header.Set("Authorization", "Bearer synthetic-access-token")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || service.stepUpCalls != 1 ||
		service.stepUpInstanceID != "00000000-0000-4000-8000-000000000099" {
		t.Fatalf("step-up did not use authenticated server instance: status=%d calls=%d instance=%q body=%s",
			w.Code, service.stepUpCalls, service.stepUpInstanceID, w.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 3 || body["elevation_token"] == nil || body["expires_at"] == nil ||
		body["token_type"] == nil || body["instance_id"] != nil {
		t.Fatalf("step-up response does not match AdminStepUpToken contract: %s", w.Body.String())
	}
}

func TestRouterDoesNotEnableCrossOriginCORS(t *testing.T) {
	ok := func(context.Context) error { return nil }
	handler := NewRouterWithConsoleOrigin(
		"", "00000000-0000-4000-8000-000000000099", "https://console.example",
		ok, ok, slog.Default(),
	)
	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/.well-known/orbit", nil)
			req.Header.Set("Origin", "https://attacker.example")
			req.Header.Set("Access-Control-Request-Method", http.MethodGet)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, req)

			for _, name := range []string{
				"Access-Control-Allow-Origin",
				"Access-Control-Allow-Credentials",
				"Access-Control-Allow-Methods",
				"Access-Control-Allow-Headers",
			} {
				if value := response.Header().Get(name); value != "" {
					t.Errorf("cross-origin response unexpectedly set %s=%q", name, value)
				}
			}
		})
	}
}

func TestRouterDoesNotGrantCrossOriginCORS(t *testing.T) {
	ok := func(context.Context) error { return nil }
	h := NewRouterWithConsoleOrigin(
		"/orbit", "00000000-0000-4000-8000-000000000099",
		"https://console.example", ok, ok, slog.Default(),
	)

	for _, request := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/orbit/.well-known/orbit"},
		{method: http.MethodOptions, path: "/orbit/api/v1/admin/users"},
	} {
		req := httptest.NewRequest(request.method, request.path, nil)
		req.Header.Set("Origin", "https://attacker.example")
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)

		for _, header := range []string{
			"Access-Control-Allow-Origin",
			"Access-Control-Allow-Credentials",
			"Access-Control-Allow-Methods",
			"Access-Control-Allow-Headers",
		} {
			if value := response.Header().Get(header); value != "" {
				t.Fatalf("%s %s emitted cross-origin CORS header %s=%q",
					request.method, request.path, header, value)
			}
		}
	}
}

func TestMetricsAndStructuredHTTPLogsExcludeRequestData(t *testing.T) {
	check := func(context.Context) error { return nil }
	var logOutput bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logOutput, nil))
	handler := NewRouterWithConsoleOrigin(
		"/orbit",
		"synthetic-instance",
		"https://console.example.invalid",
		check,
		check,
		logger,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/orbit/.well-known/orbit?lat=51.5074&token=synthetic-secret",
		nil,
	)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("discovery status = %d, want 200", response.Code)
	}
	privateRequest := httptest.NewRequest(
		http.MethodGet,
		"/orbit/api/v1/users/synthetic-user-123?email=private%40example.invalid&token=another-secret",
		nil,
	)
	privateResponse := httptest.NewRecorder()
	handler.ServeHTTP(privateResponse, privateRequest)
	if privateResponse.Code != http.StatusNotFound {
		t.Fatalf("unmatched synthetic user route status = %d, want 404", privateResponse.Code)
	}

	metricsResponse := httptest.NewRecorder()
	handler.ServeHTTP(metricsResponse, httptest.NewRequest(
		http.MethodGet,
		"/internal/metrics",
		nil,
	))
	if metricsResponse.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want 200", metricsResponse.Code)
	}
	metricsText := metricsResponse.Body.String()
	if !strings.Contains(metricsText, `route="public_discovery"`) {
		t.Fatalf("metrics did not use the safe route label:\n%s", metricsText)
	}
	for _, forbidden := range []string{
		"synthetic-secret", "another-secret", "51.5074", "private@example.invalid",
		"synthetic-user-123", "/orbit/.well-known/orbit?",
	} {
		if strings.Contains(metricsText, forbidden) {
			t.Fatalf("metrics leaked request data %q:\n%s", forbidden, metricsText)
		}
	}

	logText := logOutput.String()
	if !strings.Contains(logText, `"route":"public_discovery"`) ||
		!strings.Contains(logText, `"method":"GET"`) ||
		!strings.Contains(logText, `"status":200`) {
		t.Fatalf("structured safe request fields missing from log: %s", logText)
	}
	for _, forbidden := range []string{
		"synthetic-secret", "another-secret", "51.5074", "private@example.invalid",
		"synthetic-user-123", "/orbit/.well-known/orbit?",
	} {
		if strings.Contains(logText, forbidden) {
			t.Fatalf("structured log leaked request data %q: %s", forbidden, logText)
		}
	}
}

func findCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("cookie %q missing", name)
	return nil
}

func assertSecureAdminCookie(t *testing.T, cookie *http.Cookie, httpOnly bool) {
	t.Helper()
	if !cookie.Secure || cookie.HttpOnly != httpOnly ||
		cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatalf("unsafe cookie attributes: %+v", cookie)
	}
}

func TestHealthAndUnimplementedSensitiveEndpoints(t *testing.T) {
	ok := func(context.Context) error { return nil }
	fail := func(context.Context) error { return errors.New("secret connection string") }
	for _, checks := range [][2]Check{{ok, ok}, {fail, ok}, {ok, fail}, {fail, fail}} {
		h := NewRouter("", "id", checks[0], checks[1], slog.Default())
		for _, path := range []string{"/health/live", "/health/ready", "/api/v1/admin/overview", "/api/v1/locations/friends/latest", "/api/v1/places", "/api/v1/ws"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			expected := 404
			if path == "/health/live" {
				expected = 200
			}
			if path == "/health/ready" {
				expected = 200
				if checks[0](context.Background()) != nil || checks[1](context.Background()) != nil {
					expected = 503
				}
			}
			if w.Code != expected {
				t.Fatalf("%s got %d want %d", path, w.Code, expected)
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatal("internal error leaked")
			}
		}
	}
}

func TestDiscoveryAdvertisesStampedBuildIdentity(t *testing.T) {
	const commit = "0123456789abcdef0123456789abcdef01234567"
	oldChannel, oldBase, oldCommit := buildinfo.Channel, buildinfo.BaseVersion, buildinfo.Commit
	buildinfo.Channel, buildinfo.BaseVersion, buildinfo.Commit = buildinfo.ChannelNightly, "0.4.0", commit
	defer func() { buildinfo.Channel, buildinfo.BaseVersion, buildinfo.Commit = oldChannel, oldBase, oldCommit }()
	ok := func(context.Context) error { return nil }
	h := NewRouter("", "c72afe01-00b0-4000-8000-000000000001", ok, ok, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/orbit", nil))
	var discovery Discovery
	if err := json.Unmarshal(w.Body.Bytes(), &discovery); err != nil {
		t.Fatal(err)
	}
	if discovery.ServerVersion != "0.4.0-nightly-0123456" || discovery.BuildChannel != "nightly" || discovery.BuildCommit != commit {
		t.Fatalf("unexpected build identity: %+v", discovery)
	}
}

func TestRegisterMapsRegistrationBackpressureToTooManyRequests(t *testing.T) {
	service := &fakeAuthService{registerErr: auth.ErrRateLimited}
	ok := func(context.Context) error { return nil }
	h := NewRouter("", "synthetic-instance", ok, ok, slog.Default(), service)
	body := `{"username":"synthetic-person-login","password":"long synthetic password","display_name":"Person","invite_code":"synthetic-invite"}`
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body)))
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "RATE_LIMITED") {
		t.Fatalf("register backpressure status=%d body=%s", w.Code, w.Body.String())
	}
}
