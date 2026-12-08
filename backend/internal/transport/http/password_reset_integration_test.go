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
	"time"

	"example.com/orbit/backend/internal/auth"
)

// ADR 0030 §3 over HTTP: Console MFA + Origin + CSRF + reason, one-time code,
// public redeem with the generic RECOVERY_FAILED error.
func TestAdminPasswordResetHTTPPostgresIntegration(t *testing.T) {
	store, _, ctx, instanceID := isolatedHTTPAuthStore(t)
	origin := "https://console.example.invalid"
	now := time.Now().UTC().Truncate(auth.TOTPPeriod)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x63}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x24}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	ownerPassword := "synthetic owner reset HTTP password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.InitializeOwner(ctx, "owner-reset-http", ownerHash, "Synthetic Owner",
		ownerSecret, key, currentStep-1, now); err != nil {
		t.Fatal(err)
	}
	serviceNow := now
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return serviceNow },
		MFAEncryptionKey: key,
	})
	defer service.Close()
	userPassword := "synthetic user reset HTTP password"
	user, err := service.Register(ctx, "user-reset-http", userPassword, "Synthetic User", "")
	if err != nil {
		t.Fatal(err)
	}
	userPair, err := service.Login(ctx, "user-reset-http", userPassword)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := NewRouterWithConsoleOrigin("", instanceID, origin,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		logger, service)
	type call struct {
		method, path string
		body         any
		cookies      []*http.Cookie
		origin, csrf string
		bearer       string
	}
	do := func(c call) *httptest.ResponseRecorder {
		t.Helper()
		var reader *bytes.Reader
		if c.body != nil {
			encoded, marshalErr := json.Marshal(c.body)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			reader = bytes.NewReader(encoded)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(c.method, c.path, reader)
		if c.body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.csrf != "" {
			req.Header.Set("X-CSRF-Token", c.csrf)
		}
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		for _, cookie := range c.cookies {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s missing Cache-Control: no-store", c.method, c.path)
		}
		return response
	}

	loginResponse := do(call{method: http.MethodPost, path: "/api/v1/admin/auth/login",
		body: map[string]string{"username": "owner-reset-http", "password": ownerPassword}, origin: origin})
	if loginResponse.Code != http.StatusOK {
		t.Fatalf("Owner password step status=%d", loginResponse.Code)
	}
	challenge := findCookie(t, loginResponse.Result().Cookies(), adminMFAChallengeCookie)
	serviceNow = now.Add(auth.TOTPPeriod)
	mfaResponse := do(call{method: http.MethodPost, path: "/api/v1/admin/auth/mfa/verify",
		body:    map[string]string{"code": httpTOTPCode(ownerSecret, currentStep+1)},
		cookies: []*http.Cookie{challenge}, origin: origin})
	if mfaResponse.Code != http.StatusNoContent {
		t.Fatalf("Owner MFA status=%d", mfaResponse.Code)
	}
	session := findCookie(t, mfaResponse.Result().Cookies(), adminSessionCookie)
	csrf := findCookie(t, mfaResponse.Result().Cookies(), adminCSRFCookie)
	cookies := []*http.Cookie{session, csrf}

	issuePath := "/api/v1/admin/users/" + user.ID + "/password-reset-codes"
	reason := map[string]string{"reason": "User lost password and recovery codes"}
	denied := []struct {
		name string
		c    call
		want int
	}{
		{"no session", call{method: http.MethodPost, path: issuePath, body: reason, origin: origin}, http.StatusUnauthorized},
		{"wrong origin", call{method: http.MethodPost, path: issuePath, body: reason, cookies: cookies, origin: "https://attacker.example", csrf: csrf.Value}, http.StatusForbidden},
		{"missing csrf", call{method: http.MethodPost, path: issuePath, body: reason, cookies: cookies, origin: origin}, http.StatusForbidden},
		{"wrong csrf", call{method: http.MethodPost, path: issuePath, body: reason, cookies: cookies, origin: origin, csrf: "mismatch"}, http.StatusForbidden},
		{"user bearer", call{method: http.MethodPost, path: issuePath, body: reason, bearer: userPair.AccessToken}, http.StatusUnauthorized},
		{"missing reason", call{method: http.MethodPost, path: issuePath, body: map[string]string{}, cookies: cookies, origin: origin, csrf: csrf.Value}, http.StatusBadRequest},
		{"unknown field", call{method: http.MethodPost, path: issuePath, body: map[string]string{"reason": reason["reason"], "code": "AAAA-AAAA-AAAA-AAAA"}, cookies: cookies, origin: origin, csrf: csrf.Value}, http.StatusBadRequest},
		{"bad id", call{method: http.MethodPost, path: "/api/v1/admin/users/not-a-uuid/password-reset-codes", body: reason, cookies: cookies, origin: origin, csrf: csrf.Value}, http.StatusBadRequest},
		{"revoke none", call{method: http.MethodDelete, path: issuePath, cookies: cookies, origin: origin, csrf: csrf.Value}, http.StatusNotFound},
		{"revoke without csrf", call{method: http.MethodDelete, path: issuePath, cookies: cookies, origin: origin}, http.StatusForbidden},
	}
	for _, tc := range denied {
		if response := do(tc.c); response.Code != tc.want {
			t.Fatalf("%s: status=%d body=%s, want %d", tc.name, response.Code, response.Body.String(), tc.want)
		}
	}

	issue := func() auth.PasswordResetCode {
		t.Helper()
		response := do(call{method: http.MethodPost, path: issuePath, body: reason, cookies: cookies, origin: origin, csrf: csrf.Value})
		var issued auth.PasswordResetCode
		var raw map[string]any
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &issued) != nil ||
			json.Unmarshal(response.Body.Bytes(), &raw) != nil || len(raw) != 2 || issued.Code == "" {
			t.Fatalf("issue status=%d body=%s", response.Code, response.Body.String())
		}
		return issued
	}
	revoked := issue()
	if response := do(call{method: http.MethodDelete, path: issuePath, cookies: cookies, origin: origin, csrf: csrf.Value}); response.Code != http.StatusNoContent {
		t.Fatalf("revoke status=%d", response.Code)
	}
	issued := issue()

	resetPath := "/api/v1/auth/password-reset"
	newPassword := "replacement password after HTTP reset"
	var firstMessage string
	for i, body := range []map[string]string{
		{"username": "user-reset-http", "code": revoked.Code, "new_password": newPassword},
		{"username": "nobody-here", "code": issued.Code, "new_password": newPassword},
		{"username": "user-reset-http", "code": "0000-0000-0000-0000", "new_password": newPassword},
	} {
		response := do(call{method: http.MethodPost, path: resetPath, body: body})
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &envelope) != nil ||
			envelope.Error.Code != "RECOVERY_FAILED" {
			t.Fatalf("failure %d status=%d body=%s", i, response.Code, response.Body.String())
		}
		if i == 0 {
			firstMessage = envelope.Error.Message
		} else if envelope.Error.Message != firstMessage {
			t.Fatalf("reset failures are distinguishable: %q vs %q", firstMessage, envelope.Error.Message)
		}
	}
	if response := do(call{method: http.MethodPost, path: resetPath, body: map[string]string{
		"username": "user-reset-http", "code": issued.Code, "new_password": newPassword, "role": "admin",
	}}); response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "RECOVERY_FAILED") {
		t.Fatalf("unknown field status=%d body=%s", response.Code, response.Body.String())
	}
	if response := do(call{method: http.MethodPost, path: resetPath, body: map[string]string{
		"username": "user-reset-http", "code": issued.Code, "new_password": newPassword,
	}}); response.Code != http.StatusNoContent {
		t.Fatalf("reset status=%d body=%s", response.Code, response.Body.String())
	}
	if response := do(call{method: http.MethodGet, path: "/api/v1/me", bearer: userPair.AccessToken}); response.Code != http.StatusUnauthorized {
		t.Fatalf("old access token after reset status=%d", response.Code)
	}
	if response := do(call{method: http.MethodPost, path: "/api/v1/auth/login", body: map[string]string{
		"username": "user-reset-http", "password": newPassword,
	}}); response.Code != http.StatusOK {
		t.Fatalf("login with new password status=%d", response.Code)
	}

	// The audit API lists the actions without the operator's reason.
	audit := do(call{method: http.MethodGet, path: "/api/v1/admin/audit-events", cookies: cookies})
	if audit.Code != http.StatusOK ||
		!strings.Contains(audit.Body.String(), "admin.user.password_reset_issued") ||
		!strings.Contains(audit.Body.String(), "admin.user.password_reset_revoked") ||
		!strings.Contains(audit.Body.String(), "auth.password_recovered") ||
		strings.Contains(audit.Body.String(), reason["reason"]) {
		t.Fatalf("audit status=%d body=%s", audit.Code, audit.Body.String())
	}

	for _, secret := range []string{
		issued.Code, revoked.Code, newPassword, ownerPassword, userPassword,
		"user-reset-http", "owner-reset-http", reason["reason"],
	} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("HTTP logs contain a code, password, username or reason")
		}
	}
}
