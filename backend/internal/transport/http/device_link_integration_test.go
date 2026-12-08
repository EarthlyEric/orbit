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

	"example.com/orbit/backend/internal/auth"
)

// ADR 0030 §6 over HTTP: start (201, no-store), claim pending (202),
// approve (Bearer only), claim (200 token pair, once), generic
// DEVICE_LINK_FAILED, and no secrets in logs.
func TestDeviceLinkHTTPPostgresIntegration(t *testing.T) {
	store, pool, ctx, instanceID := isolatedHTTPAuthStore(t)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	handler := NewRouterWithConsoleOrigin("", instanceID, "", func(context.Context) error { return nil },
		func(context.Context) error { return nil }, logger, service)

	request := func(path string, body any, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	errorCode := func(response *httptest.ResponseRecorder) string {
		var envelope struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(response.Body.Bytes(), &envelope)
		return envelope.Error.Code
	}

	password := "synthetic device link HTTP password"
	if _, err := service.Register(ctx, "link-http", password, "Synthetic Link", ""); err != nil {
		t.Fatal(err)
	}
	pair, err := service.Login(ctx, "link-http", password)
	if err != nil {
		t.Fatal(err)
	}

	started := request("/api/v1/auth/device-links", map[string]string{"device_name": "Synthetic Phone"}, "")
	if started.Code != http.StatusCreated || started.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("start: %d %q", started.Code, started.Header().Get("Cache-Control"))
	}
	var link auth.DeviceLinkStart
	if err = json.Unmarshal(started.Body.Bytes(), &link); err != nil || link.Code == "" || link.ClaimToken == "" {
		t.Fatalf("start body: %v", err)
	}
	if response := request("/api/v1/auth/device-links", map[string]string{"device_name": "x", "extra": "y"}, ""); response.Code != http.StatusBadRequest {
		t.Fatalf("unknown field accepted: %d", response.Code)
	}

	if response := request("/api/v1/auth/device-links/claim", map[string]string{"claim_token": link.ClaimToken}, ""); response.Code != http.StatusAccepted {
		t.Fatalf("pending claim: %d", response.Code)
	}

	// Approval requires a Bearer session; the claim token is not one.
	if response := request("/api/v1/me/device-links/approve", map[string]string{"code": link.Code}, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous approve: %d", response.Code)
	}
	if response := request("/api/v1/me/device-links/approve", map[string]string{"code": link.Code}, link.ClaimToken); response.Code != http.StatusUnauthorized {
		t.Fatalf("claim token used as bearer: %d", response.Code)
	}
	if response := request("/api/v1/me/device-links/approve", map[string]string{"code": "0000-0000-0000-0000"}, pair.AccessToken); response.Code != http.StatusBadRequest || errorCode(response) != "DEVICE_LINK_FAILED" {
		t.Fatalf("unknown code: %d %s", response.Code, errorCode(response))
	}
	approved := request("/api/v1/me/device-links/approve", map[string]string{"code": link.Code}, pair.AccessToken)
	if approved.Code != http.StatusOK || !strings.Contains(approved.Body.String(), `"device_name":"Synthetic Phone"`) {
		t.Fatalf("approve: %d %s", approved.Code, approved.Body.String())
	}

	claimed := request("/api/v1/auth/device-links/claim", map[string]string{"claim_token": link.ClaimToken}, "")
	if claimed.Code != http.StatusOK || claimed.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("claim: %d", claimed.Code)
	}
	var linked auth.TokenPair
	if err = json.Unmarshal(claimed.Body.Bytes(), &linked); err != nil || linked.AccessToken == "" {
		t.Fatalf("claim body: %v", err)
	}
	me := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	me.Header.Set("Authorization", "Bearer "+linked.AccessToken)
	meResponse := httptest.NewRecorder()
	handler.ServeHTTP(meResponse, me)
	if meResponse.Code != http.StatusOK || !strings.Contains(meResponse.Body.String(), `"username":"link-http"`) {
		t.Fatalf("linked /me: %d", meResponse.Code)
	}
	if response := request("/api/v1/auth/device-links/claim", map[string]string{"claim_token": link.ClaimToken}, ""); response.Code != http.StatusBadRequest || errorCode(response) != "DEVICE_LINK_FAILED" {
		t.Fatalf("second claim: %d %s", response.Code, errorCode(response))
	}
	if response := request("/api/v1/auth/device-links/claim", map[string]string{"claim_token": "garbage"}, ""); response.Code != http.StatusBadRequest || errorCode(response) != "DEVICE_LINK_FAILED" {
		t.Fatalf("garbage claim: %d %s", response.Code, errorCode(response))
	}

	// Cooldown after recovery: 403 ACCOUNT_RECOVERY_COOLDOWN.
	again := request("/api/v1/auth/device-links", map[string]string{}, "")
	var second auth.DeviceLinkStart
	if err = json.Unmarshal(again.Body.Bytes(), &second); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "UPDATE users SET recovered_at=now() WHERE username='link-http'"); err != nil {
		t.Fatal(err)
	}
	if response := request("/api/v1/me/device-links/approve", map[string]string{"code": second.Code}, pair.AccessToken); response.Code != http.StatusForbidden || errorCode(response) != "ACCOUNT_RECOVERY_COOLDOWN" {
		t.Fatalf("cooldown approve: %d %s", response.Code, errorCode(response))
	}

	normalized, _ := auth.NormalizeRecoveryCode(link.Code)
	for _, secret := range []string{link.Code, normalized, link.ClaimToken, linked.AccessToken, linked.RefreshToken, "Synthetic Phone", "link-http"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("logs contain a device link secret, token, device name or username")
		}
	}
}
