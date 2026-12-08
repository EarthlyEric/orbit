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

func TestRecoveryHTTPPostgresIntegration(t *testing.T) {
	store, _, _, instanceID := isolatedHTTPAuthStore(t)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	handler := NewRouter("", instanceID, func(context.Context) error { return nil },
		func(context.Context) error { return nil }, logger, service)
	request := func(method, path string, body any, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s missing Cache-Control: no-store", method, path)
		}
		return response
	}
	login := func(password string) auth.TokenPair {
		t.Helper()
		response := request(http.MethodPost, "/api/v1/auth/login",
			map[string]string{"username": "recover-api", "password": password}, "")
		var pair auth.TokenPair
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &pair) != nil {
			t.Fatalf("login status=%d", response.Code)
		}
		return pair
	}
	password := "synthetic recovery password"
	newPassword := "replacement recovery password"

	response := request(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": "recover-api", "password": password, "display_name": "Recover API",
	}, "")
	var registered struct {
		ID            string   `json:"id"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &registered) != nil ||
		len(registered.RecoveryCodes) != auth.RecoveryCodeCount {
		t.Fatalf("register status=%d codes=%d", response.Code, len(registered.RecoveryCodes))
	}

	pair := login(password)
	response = request(http.MethodGet, "/api/v1/me", nil, pair.AccessToken)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"recovery_codes_remaining":10`) {
		t.Fatalf("/me status=%d body=%s", response.Code, response.Body.String())
	}

	regenerate := "/api/v1/me/recovery-codes"
	if response = request(http.MethodPost, regenerate, map[string]string{"current_password": password}, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("regenerate without bearer status=%d, want 401", response.Code)
	}
	if response = request(http.MethodPost, regenerate, map[string]string{"current_password": "wrong recovery password"}, pair.AccessToken); response.Code != http.StatusForbidden {
		t.Fatalf("regenerate with wrong password status=%d, want 403", response.Code)
	}
	if response = request(http.MethodPost, regenerate, map[string]string{"current_password": password, "user_id": registered.ID}, pair.AccessToken); response.Code != http.StatusBadRequest {
		t.Fatalf("regenerate with unknown field status=%d, want 400", response.Code)
	}
	response = request(http.MethodPost, regenerate, map[string]string{"current_password": password}, pair.AccessToken)
	var regenerated struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &regenerated) != nil ||
		len(regenerated.RecoveryCodes) != auth.RecoveryCodeCount {
		t.Fatalf("regenerate status=%d body=%s", response.Code, response.Body.String())
	}

	recoverPath := "/api/v1/auth/recover"
	failures := []map[string]string{
		{"username": "recover-api", "recovery_code": registered.RecoveryCodes[0], "new_password": newPassword}, // replaced batch
		{"username": "nobody-here", "recovery_code": regenerated.RecoveryCodes[0], "new_password": newPassword},
		{"username": "recover-api", "recovery_code": "0000-0000-0000-0000", "new_password": newPassword},
	}
	var firstBody string
	for i, body := range failures {
		response = request(http.MethodPost, recoverPath, body, "")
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
			firstBody = envelope.Error.Message
		} else if envelope.Error.Message != firstBody {
			t.Fatalf("recovery failures are distinguishable: %q vs %q", firstBody, envelope.Error.Message)
		}
	}
	if response = request(http.MethodPost, recoverPath, map[string]string{
		"username": "recover-api", "recovery_code": regenerated.RecoveryCodes[0], "new_password": newPassword, "role": "owner",
	}, ""); response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "RECOVERY_FAILED") {
		t.Fatalf("unknown field status=%d body=%s", response.Code, response.Body.String())
	}
	if response = request(http.MethodPost, recoverPath, map[string]string{
		"username": "recover-api", "recovery_code": strings.ToLower(regenerated.RecoveryCodes[0]), "new_password": newPassword,
	}, ""); response.Code != http.StatusNoContent {
		t.Fatalf("recover status=%d body=%s", response.Code, response.Body.String())
	}
	if response = request(http.MethodGet, "/api/v1/me", nil, pair.AccessToken); response.Code != http.StatusUnauthorized {
		t.Fatalf("old access token after recovery status=%d, want 401", response.Code)
	}
	if response = request(http.MethodPost, "/api/v1/auth/refresh", map[string]string{"refresh_token": pair.RefreshToken}, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("old refresh token after recovery status=%d, want 401", response.Code)
	}
	pair = login(newPassword)
	if response = request(http.MethodGet, "/api/v1/me", nil, pair.AccessToken); !strings.Contains(response.Body.String(), `"recovery_codes_remaining":9`) {
		t.Fatalf("remaining after recovery: %s", response.Body.String())
	}

	secrets := append([]string{password, newPassword, "recover-api"}, registered.RecoveryCodes...)
	secrets = append(secrets, regenerated.RecoveryCodes...)
	for _, secret := range secrets {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("HTTP logs contain a password, username or recovery code")
		}
	}
}
