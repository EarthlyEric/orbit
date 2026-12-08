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
	"example.com/orbit/backend/internal/invitation"
)

type fakeInvitationService struct {
	createErr    error
	createCalls  int
	policy       auth.RegistrationPolicy
	policyReads  int
	setCalls     int
	setPrincipal auth.AdminMutationPrincipal
	setPolicy    auth.RegistrationPolicy
	setReason    string
	setErr       error
}

func (f *fakeInvitationService) Create(context.Context, auth.Principal, invitation.CreateInput) (invitation.Created, error) {
	f.createCalls++
	if f.createErr != nil {
		return invitation.Created{}, f.createErr
	}
	return invitation.Created{Code: "SyntheticInviteCode_Ab"}, nil
}

func (f *fakeInvitationService) List(context.Context, auth.Principal, int) ([]invitation.Invitation, error) {
	return []invitation.Invitation{}, nil
}

func (f *fakeInvitationService) Revoke(context.Context, auth.Principal, string) error { return nil }

func (f *fakeInvitationService) SetPermission(context.Context, auth.AdminMutationPrincipal, string, bool, string, string) error {
	return nil
}

func (f *fakeInvitationService) Policy(context.Context) (auth.RegistrationPolicy, error) {
	f.policyReads++
	return f.policy, nil
}

func (f *fakeInvitationService) SetPolicy(
	_ context.Context,
	principal auth.AdminMutationPrincipal,
	next auth.RegistrationPolicy,
	reason, _ string,
) (auth.RegistrationPolicy, error) {
	f.setCalls++
	f.setPrincipal = principal
	f.setPolicy = next
	f.setReason = reason
	if f.setErr != nil {
		return auth.RegistrationPolicy{}, f.setErr
	}
	return next, nil
}

func invitationTestRouter(service AuthService, invitations InvitationService) http.Handler {
	ok := func(context.Context) error { return nil }
	return newRouterWithM5Services(
		"/orbit", "63c33fc7-fd12-41ca-9a1d-c3ff1885af80", "https://console.example.invalid", "",
		nil, nil, nil, nil, nil, nil, nil, M5Services{Invitations: invitations}, nil,
		ok, ok, slog.New(slog.NewTextHandler(httptest.NewRecorder(), nil)), service,
	)
}

func TestRegistrationPolicyRoutesRequireAdminSessionOriginAndCSRF(t *testing.T) {
	const origin = "https://console.example.invalid"
	invitations := &fakeInvitationService{policy: auth.RegistrationPolicy{
		RegistrationMode: auth.RegistrationInviteOnly, InvitationCreators: auth.InvitationCreatorsAllowlist,
	}}
	handler := invitationTestRouter(&fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}, invitations)
	type options struct {
		origin, csrfHeader string
		session, csrf      bool
		bearer             string
	}
	send := func(method, body string, o options) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/orbit/api/v1/admin/registration-policy", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if o.origin != "" {
			req.Header.Set("Origin", o.origin)
		}
		if o.session {
			req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
		}
		if o.csrf {
			req.AddCookie(&http.Cookie{Name: adminCSRFCookie, Value: "synthetic-admin-csrf"})
		}
		if o.csrfHeader != "" {
			req.Header.Set("X-CSRF-Token", o.csrfHeader)
		}
		if o.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+o.bearer)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	body := `{"registration_mode":"invite_only","invitation_creators":"all_users","reason":"Let members invite"}`
	valid := options{origin: origin, session: true, csrf: true, csrfHeader: "synthetic-admin-csrf"}

	if got := send(http.MethodGet, "", options{}); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous GET=%d, want 401", got.Code)
	}
	if invitations.policyReads != 0 {
		t.Fatal("policy read before authentication")
	}
	got := send(http.MethodGet, "", options{origin: origin, session: true})
	var policy auth.RegistrationPolicy
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &policy) != nil ||
		policy.InvitationCreators != auth.InvitationCreatorsAllowlist {
		t.Fatalf("admin GET=%d %s", got.Code, got.Body.String())
	}

	denied := []struct {
		name string
		o    options
		want int
	}{
		{"anonymous", options{origin: origin}, http.StatusUnauthorized},
		{"wrong origin", options{origin: "https://attacker.example.invalid", session: true, csrf: true, csrfHeader: "synthetic-admin-csrf"}, http.StatusForbidden},
		{"missing CSRF header", options{origin: origin, session: true, csrf: true}, http.StatusForbidden},
		{"mismatched CSRF", options{origin: origin, session: true, csrf: true, csrfHeader: "other"}, http.StatusForbidden},
		{"ordinary bearer token", options{bearer: "synthetic-access-token"}, http.StatusUnauthorized},
	}
	for _, tc := range denied {
		if got := send(http.MethodPut, body, tc.o); got.Code != tc.want {
			t.Errorf("%s PUT=%d, want %d", tc.name, got.Code, tc.want)
		}
	}
	if invitations.setCalls != 0 {
		t.Fatal("rejected request reached the policy service")
	}

	if got := send(http.MethodPut, `{"registration_mode":"open","invitation_creators":"all_users","reason":"ok reason","role":"owner"}`, valid); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown field PUT=%d, want 400", got.Code)
	}
	got = send(http.MethodPut, body, valid)
	if got.Code != http.StatusOK || invitations.setCalls != 1 ||
		invitations.setPolicy.InvitationCreators != auth.InvitationCreatorsAllUsers ||
		invitations.setReason != "Let members invite" ||
		invitations.setPrincipal.InstanceID != "63c33fc7-fd12-41ca-9a1d-c3ff1885af80" {
		t.Fatalf("valid PUT=%d %s calls=%d", got.Code, got.Body.String(), invitations.setCalls)
	}

	invitations.setErr = auth.ErrForbidden
	if got := send(http.MethodPut, body, valid); got.Code != http.StatusForbidden {
		t.Fatalf("service forbidden PUT=%d, want 403", got.Code)
	}
	invitations.setErr = invitation.ErrInvalidInput
	if got := send(http.MethodPut, body, valid); got.Code != http.StatusBadRequest {
		t.Fatalf("invalid policy PUT=%d, want 400", got.Code)
	}
}

func TestRegistrationPolicyRoutesRejectUserRole(t *testing.T) {
	invitations := &fakeInvitationService{}
	handler := invitationTestRouter(
		fakeUserAdminAuthService{fakeAdminAuthService: &fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}},
		invitations,
	)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		req := httptest.NewRequest(method, "/orbit/api/v1/admin/registration-policy",
			strings.NewReader(`{"registration_mode":"open","invitation_creators":"all_users","reason":"Open it up"}`))
		req.Header.Set("Origin", "https://console.example.invalid")
		req.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: "synthetic-admin-session"})
		req.AddCookie(&http.Cookie{Name: adminCSRFCookie, Value: "synthetic-admin-csrf"})
		req.Header.Set("X-CSRF-Token", "synthetic-admin-csrf")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("User %s=%d, want 403", method, w.Code)
		}
	}
	if invitations.policyReads != 0 || invitations.setCalls != 0 {
		t.Fatal("User reached the registration policy service")
	}
}

func TestInvitationCreateMapsPolicyErrors(t *testing.T) {
	cases := []struct {
		err  error
		want int
		code string
	}{
		{invitation.ErrForbidden, http.StatusForbidden, "FORBIDDEN"},
		{invitation.ErrNotInviteOnly, http.StatusConflict, "REGISTRATION_NOT_INVITE_ONLY"},
	}
	for _, tc := range cases {
		invitations := &fakeInvitationService{createErr: tc.err}
		handler := invitationTestRouter(&fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}, invitations)
		req := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/registration-invitations", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer synthetic-access-token")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.code) || invitations.createCalls != 1 {
			t.Fatalf("err=%v status=%d body=%s", tc.err, w.Code, w.Body.String())
		}
	}
	unauthenticated := &fakeInvitationService{}
	handler := invitationTestRouter(&fakeAdminAuthService{fakeAuthService: &fakeAuthService{}}, unauthenticated)
	req := httptest.NewRequest(http.MethodPost, "/orbit/api/v1/registration-invitations", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer wrong-token")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || unauthenticated.createCalls != 0 {
		t.Fatalf("invalid bearer create=%d calls=%d", w.Code, unauthenticated.createCalls)
	}
}
