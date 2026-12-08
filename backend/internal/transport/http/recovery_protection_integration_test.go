package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/social"
)

// ADR 0030 §5 over HTTP: 401 SESSION_REVOKED with reason, 403
// ACCOUNT_RECOVERY_COOLDOWN with retry_after, /me cooldown hint and the
// owner-only resume endpoint.
func TestRecoveryProtectionsHTTPPostgresIntegration(t *testing.T) {
	store, pool, ctx, instanceID := isolatedHTTPAuthStore(t)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	defer service.Close()
	socialService := social.NewService(store, nil)
	handler := NewRouterWithSocial("", instanceID, "", func(context.Context) error { return nil },
		func(context.Context) error { return nil }, logger, socialService, service)

	type errorEnvelope struct {
		Error struct {
			Code       string `json:"code"`
			Reason     string `json:"reason"`
			RevokedAt  string `json:"revoked_at"`
			RetryAfter int64  `json:"retry_after"`
		} `json:"error"`
	}
	request := func(method, path string, body any, bearer string) (*httptest.ResponseRecorder, errorEnvelope) {
		t.Helper()
		var reader *bytes.Reader
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(encoded)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		var envelope errorEnvelope
		_ = json.Unmarshal(response.Body.Bytes(), &envelope)
		return response, envelope
	}
	password := "synthetic protection password"
	newPassword := "replacement protection password"
	register := func(username string) auth.User {
		t.Helper()
		user, err := service.Register(ctx, username, password, "Synthetic "+username, "")
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	target := register("protect-target")
	sharer := register("protect-sharer")
	friendship, err := socialService.Invite(ctx, sharer.ID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.AcceptInvitation(ctx, target.ID, friendship.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = socialService.PutGrant(ctx, sharer.ID, target.ID, social.GrantInput{CanViewLatest: true}); err != nil {
		t.Fatal(err)
	}
	oldPair, err := service.Login(ctx, "protect-target", password)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := service.IssueInitialRecoveryCodes(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if response, _ := request(http.MethodPost, "/api/v1/auth/recover", map[string]string{
		"username": "protect-target", "recovery_code": codes[0], "new_password": newPassword,
	}, ""); response.Code != http.StatusNoContent {
		t.Fatalf("recover status=%d body=%s", response.Code, response.Body.String())
	}

	for _, path := range []string{"/api/v1/me", "/api/v1/friends"} {
		response, envelope := request(http.MethodGet, path, nil, oldPair.AccessToken)
		revokedAt, parseErr := time.Parse(time.RFC3339, envelope.Error.RevokedAt)
		if response.Code != http.StatusUnauthorized || envelope.Error.Code != "SESSION_REVOKED" ||
			envelope.Error.Reason != "password_reset" || parseErr != nil || revokedAt.IsZero() {
			t.Fatalf("%s with old token status=%d body=%s", path, response.Code, response.Body.String())
		}
	}
	response, envelope := request(http.MethodPost, "/api/v1/auth/refresh",
		map[string]string{"refresh_token": oldPair.RefreshToken}, "")
	if response.Code != http.StatusUnauthorized || envelope.Error.Code != "SESSION_REVOKED" {
		t.Fatalf("refresh with old token status=%d body=%s", response.Code, response.Body.String())
	}
	// Unknown tokens keep the generic error.
	response, envelope = request(http.MethodGet, "/api/v1/me", nil, strings.Repeat("A", 43))
	if response.Code != http.StatusUnauthorized || envelope.Error.Code != "UNAUTHORIZED" ||
		envelope.Error.Reason != "" || envelope.Error.RevokedAt != "" {
		t.Fatalf("unknown token status=%d body=%s", response.Code, response.Body.String())
	}

	newPair, err := service.Login(ctx, "protect-target", newPassword)
	if err != nil {
		t.Fatal(err)
	}
	response, _ = request(http.MethodGet, "/api/v1/me", nil, newPair.AccessToken)
	var me struct {
		RecoveryCooldownUntil *time.Time `json:"recovery_cooldown_until"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &me) != nil ||
		me.RecoveryCooldownUntil == nil || time.Until(*me.RecoveryCooldownUntil) < 23*time.Hour {
		t.Fatalf("/me status=%d body=%s", response.Code, response.Body.String())
	}
	blocked := []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/api/v1/me/username", map[string]string{"current_password": newPassword, "username": "protect-renamed"}},
		{http.MethodPost, "/api/v1/me/recovery-codes", map[string]string{"current_password": newPassword}},
		{http.MethodPut, "/api/v1/sharing/grants/" + sharer.ID, map[string]bool{"can_view_latest": true}},
		{http.MethodPost, "/api/v1/sharing/grants/" + sharer.ID + "/resume", nil},
		{http.MethodPost, "/api/v1/friends/invitations", map[string]string{"addressee_id": sharer.ID}},
	}
	for _, tc := range blocked {
		response, envelope = request(tc.method, tc.path, tc.body, newPair.AccessToken)
		retryAfter, parseErr := strconv.ParseInt(response.Header().Get("Retry-After"), 10, 64)
		if response.Code != http.StatusForbidden || envelope.Error.Code != "ACCOUNT_RECOVERY_COOLDOWN" ||
			envelope.Error.RetryAfter < 23*3600 || parseErr != nil || retryAfter != envelope.Error.RetryAfter {
			t.Fatalf("%s %s status=%d retry-after=%q body=%s", tc.method, tc.path, response.Code,
				response.Header().Get("Retry-After"), response.Body.String())
		}
	}

	// Resume: owner only, paused only.
	sharerPair, err := service.Login(ctx, "protect-sharer", password)
	if err != nil {
		t.Fatal(err)
	}
	resumePath := "/api/v1/sharing/grants/" + target.ID + "/resume"
	if response, envelope = request(http.MethodPost, resumePath, nil, sharerPair.AccessToken); response.Code != http.StatusConflict {
		t.Fatalf("resume active grant status=%d body=%s", response.Code, response.Body.String())
	}
	if _, err = pool.Exec(ctx, `
		UPDATE sharing_grants SET status='paused', pause_reason='viewer_recovered_by_admin'
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid`, sharer.ID, target.ID); err != nil {
		t.Fatal(err)
	}
	if response, _ = request(http.MethodPost, resumePath, nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("resume without token status=%d", response.Code)
	}
	if response, _ = request(http.MethodPost, resumePath, map[string]bool{"can_view_history": true}, sharerPair.AccessToken); response.Code != http.StatusBadRequest {
		t.Fatalf("resume with body status=%d", response.Code)
	}
	if response, _ = request(http.MethodPost, "/api/v1/sharing/grants/not-a-uuid/resume", nil, sharerPair.AccessToken); response.Code != http.StatusBadRequest {
		t.Fatalf("resume bad id status=%d", response.Code)
	}
	response, _ = request(http.MethodPost, resumePath, nil, sharerPair.AccessToken)
	var grant social.Grant
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &grant) != nil ||
		grant.Status != social.GrantActive || grant.PauseReason != nil || grant.ViewerID != target.ID {
		t.Fatalf("resume status=%d body=%s", response.Code, response.Body.String())
	}

	for _, secret := range []string{codes[0], password, newPassword, oldPair.AccessToken, oldPair.RefreshToken, "protect-target"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("HTTP logs contain a code, password, token or username")
		}
	}
}
