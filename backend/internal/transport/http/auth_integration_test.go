package httptransport

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP uses HMAC-SHA1.
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/storage/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAuthHTTPPostgresIntegration(t *testing.T) {
	store, _, _, instanceID := isolatedHTTPAuthStore(t)
	var err error

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	service := auth.NewService(store, auth.ServiceConfig{RegistrationMode: auth.RegistrationOpen})
	handler := NewRouter("", instanceID, func(context.Context) error { return nil },
		func(context.Context) error { return nil }, logger, service)

	request := func(method, path string, body any, bearer string) *httptest.ResponseRecorder {
		t.Helper()
		var encoded []byte
		if body != nil {
			var marshalErr error
			encoded, marshalErr = json.Marshal(body)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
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

	randomEmail := make([]byte, 8)
	if _, err = rand.Read(randomEmail); err != nil {
		t.Fatal(err)
	}
	email := "api-" + hex.EncodeToString(randomEmail)
	password := "synthetic integration password"
	registerBody := map[string]string{
		"username": email, "password": password, "display_name": "Synthetic API User",
	}

	roleInjectionBody := map[string]string{
		"username": email, "password": password, "display_name": "Synthetic API User", "role": "owner",
	}
	if response := request(http.MethodPost, "/api/v1/auth/register", roleInjectionBody, ""); response.Code != http.StatusBadRequest {
		t.Fatalf("role injection status=%d, want 400", response.Code)
	}

	response := request(http.MethodPost, "/api/v1/auth/register", registerBody, "")
	if response.Code != http.StatusCreated {
		t.Fatalf("register status=%d body=%s", response.Code, response.Body.String())
	}
	var user auth.User
	if err = json.Unmarshal(response.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}
	if user.Role != "user" || user.ID == "" {
		t.Fatalf("registration did not return a user-role profile: %+v", user)
	}
	duplicateBody := map[string]string{
		"username": strings.ToUpper(email), "password": password, "display_name": "Duplicate Case",
	}
	if response = request(http.MethodPost, "/api/v1/auth/register", duplicateBody, ""); response.Code != http.StatusConflict {
		t.Fatalf("case-insensitive duplicate registration status=%d, want 409", response.Code)
	}

	login := func() auth.TokenPair {
		t.Helper()
		loginResponse := request(http.MethodPost, "/api/v1/auth/login",
			map[string]string{"username": email, "password": password}, "")
		if loginResponse.Code != http.StatusOK {
			t.Fatalf("login status=%d body=%s", loginResponse.Code, loginResponse.Body.String())
		}
		var pair auth.TokenPair
		if decodeErr := json.Unmarshal(loginResponse.Body.Bytes(), &pair); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return pair
	}
	firstPair := login()
	profileResponse := request(http.MethodGet, "/api/v1/me", nil, firstPair.AccessToken)
	var profile auth.UserProfile
	if profileResponse.Code != http.StatusOK || json.Unmarshal(profileResponse.Body.Bytes(), &profile) != nil ||
		profile.ID != user.ID || profile.Role != auth.RoleUser ||
		len(profile.Capabilities) != 0 || profile.Username != email || !profile.UsernameConfirmed ||
		strings.Contains(profileResponse.Body.String(), `"email"`) {
		t.Fatalf("current profile status=%d profile=%+v", profileResponse.Code, profile)
	}
	usernamePath := "/api/v1/me/username"
	if response := request(http.MethodPut, usernamePath,
		map[string]string{"username": "renamed-api", "current_password": password}, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("username change without bearer status=%d, want 401", response.Code)
	}
	if response := request(http.MethodPut, usernamePath,
		map[string]string{"username": "renamed-api", "current_password": "wrong synthetic password"}, firstPair.AccessToken); response.Code != http.StatusForbidden {
		t.Fatalf("username change with wrong password status=%d, want 403", response.Code)
	}
	if response := request(http.MethodPut, usernamePath,
		map[string]string{"username": "admin", "current_password": password}, firstPair.AccessToken); response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "USERNAME_UNAVAILABLE") {
		t.Fatalf("reserved username change status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPut, usernamePath,
		map[string]string{"username": email, "current_password": password, "role": "owner"}, firstPair.AccessToken); response.Code != http.StatusBadRequest {
		t.Fatalf("username change with unknown field status=%d, want 400", response.Code)
	}
	if response := request(http.MethodPut, usernamePath,
		map[string]string{"username": email, "current_password": password}, firstPair.AccessToken); response.Code != http.StatusOK {
		t.Fatalf("confirming current username status=%d body=%s", response.Code, response.Body.String())
	}
	refreshResponse := request(http.MethodPost, "/api/v1/auth/refresh",
		map[string]string{"refresh_token": firstPair.RefreshToken}, "")
	if refreshResponse.Code != http.StatusOK {
		t.Fatalf("refresh status=%d body=%s", refreshResponse.Code, refreshResponse.Body.String())
	}
	var rotated auth.TokenPair
	if err = json.Unmarshal(refreshResponse.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	if rotated.AccessToken == firstPair.AccessToken || rotated.RefreshToken == firstPair.RefreshToken {
		t.Fatal("refresh did not rotate both tokens")
	}

	replayResponse := request(http.MethodPost, "/api/v1/auth/refresh",
		map[string]string{"refresh_token": firstPair.RefreshToken}, "")
	if replayResponse.Code != http.StatusUnauthorized {
		t.Fatalf("reused refresh status=%d, want 401", replayResponse.Code)
	}
	if response = request(http.MethodPost, "/api/v1/auth/logout", nil, rotated.AccessToken); response.Code != http.StatusUnauthorized {
		t.Fatalf("replay did not revoke rotated access token: status=%d", response.Code)
	}

	if response = request(http.MethodPost, "/api/v1/auth/logout", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("logout without bearer status=%d, want 401", response.Code)
	}
	finalPair := login()
	if response = request(http.MethodPost, "/api/v1/auth/logout", nil, finalPair.AccessToken); response.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", response.Code, response.Body.String())
	}
	if response = request(http.MethodPost, "/api/v1/auth/logout", nil, finalPair.AccessToken); response.Code != http.StatusUnauthorized {
		t.Fatalf("logout did not revoke access immediately: status=%d", response.Code)
	}

	for _, secret := range []string{
		email, password,
		firstPair.AccessToken, firstPair.RefreshToken,
		rotated.AccessToken, rotated.RefreshToken,
		finalPair.AccessToken, finalPair.RefreshToken,
	} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("HTTP request logs contain a credential or personal identifier")
		}
	}
}

func TestAdminAuthHTTPPostgresIntegration(t *testing.T) {
	store, pool, ctx, instanceID := isolatedHTTPAuthStore(t)
	origin := "https://console.example.invalid"
	now := time.Now().UTC().Truncate(auth.TOTPPeriod)
	currentStep := now.Unix() / int64(auth.TOTPPeriod/time.Second)
	key := bytes.Repeat([]byte{0x62}, 32)
	defer clear(key)
	ownerSecret := bytes.Repeat([]byte{0x21}, auth.TOTPSecretSize)
	defer clear(ownerSecret)
	adminSecret := bytes.Repeat([]byte{0x33}, auth.TOTPSecretSize)
	defer clear(adminSecret)
	ownerEmail := "owner-console-http"
	adminEmail := "admin-console-http"
	userEmail := "user-console-http"
	ownerPassword := "synthetic owner Console password"
	adminPassword := "synthetic admin Console password"
	userPassword := "synthetic user Console password"
	ownerHash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.InitializeOwner(ctx, ownerEmail, ownerHash, "Synthetic Owner",
		ownerSecret, key, currentStep-1, now)
	if err != nil {
		t.Fatal(err)
	}
	serviceNow := now
	service := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode: auth.RegistrationOpen,
		Now:              func() time.Time { return serviceNow },
		MFAEncryptionKey: key,
	})
	defer service.Close()
	admin, err := service.Register(ctx, adminEmail, adminPassword, "Synthetic Admin", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Register(ctx, userEmail, userPassword, "Synthetic User", "")
	if err != nil {
		t.Fatal(err)
	}

	ownerPair, err := service.Login(ctx, ownerEmail, ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	ownerPrincipal, err := service.Authenticate(ctx, ownerPair.AccessToken)
	if err != nil || ownerPrincipal.UserID != owner.ID {
		t.Fatalf("Owner session unavailable: principal=%+v err=%v", ownerPrincipal, err)
	}
	if _, err = service.ChangeUserRole(ctx, ownerPrincipal, admin.ID, auth.RoleAdmin); err != nil {
		t.Fatalf("Owner could not promote target Admin: %v", err)
	}
	adminCiphertext, err := auth.EncryptMFASecret(key, admin.ID, adminSecret)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(adminCiphertext)
	if err = store.EnrollAdminMFA(
		ctx, owner.ID, 0, currentStep, admin.ID, adminCiphertext, currentStep, now,
	); err != nil {
		t.Fatalf("Owner-approved Admin MFA enrollment failed: %v", err)
	}

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	handler := NewRouterWithConsoleOrigin("/orbit", instanceID, origin,
		func(context.Context) error { return nil },
		func(context.Context) error { return nil },
		logger, service)
	request := func(method, path string, body []byte, cookies []*http.Cookie, requestOrigin, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s missing Cache-Control: no-store", method, path)
		}
		return response
	}
	loginPath := "/orbit/api/v1/admin/auth/login"
	mfaPath := "/orbit/api/v1/admin/auth/mfa/verify"
	accessPath := "/orbit/api/v1/admin/access/me"
	logoutPath := "/orbit/api/v1/admin/auth/logout"
	loginBody := func(email, password string) []byte {
		encoded, marshalErr := json.Marshal(map[string]string{"username": email, "password": password})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return encoded
	}

	if response := request(http.MethodPost, loginPath, loginBody(ownerEmail, ownerPassword), nil,
		"https://attacker.example", ""); response.Code != http.StatusForbidden {
		t.Fatalf("wrong Origin admin login status=%d", response.Code)
	}
	if response := request(http.MethodPost, loginPath, loginBody(userEmail, userPassword), nil,
		origin, ""); response.Code != http.StatusUnauthorized ||
		!strings.Contains(response.Body.String(), "Invalid credentials") ||
		strings.Contains(response.Body.String(), userEmail) || strings.Contains(response.Body.String(), "role") {
		t.Fatalf("User denial was not generic: status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPost, loginPath, loginBody(adminEmail, "incorrect Console password"), nil,
		origin, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("incorrect Admin password status=%d", response.Code)
	}

	loginResponse := request(http.MethodPost, loginPath, loginBody(adminEmail, adminPassword), nil, origin, "")
	var challengeResponse map[string]bool
	if loginResponse.Code != http.StatusOK ||
		json.Unmarshal(loginResponse.Body.Bytes(), &challengeResponse) != nil ||
		len(challengeResponse) != 1 || !challengeResponse["mfa_required"] ||
		strings.Contains(loginResponse.Body.String(), "token") {
		t.Fatalf("password step response=%d body=%s", loginResponse.Code, loginResponse.Body.String())
	}
	challengeCookie := findCookie(t, loginResponse.Result().Cookies(), adminMFAChallengeCookie)
	assertSecureAdminCookie(t, challengeCookie, true)
	if response := request(http.MethodPost, mfaPath, []byte(`{"code":"abcdef"}`),
		[]*http.Cookie{challengeCookie}, origin, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("invalid TOTP status=%d", response.Code)
	}

	serviceNow = now.Add(auth.TOTPPeriod)
	mfaBody, err := json.Marshal(map[string]string{"code": httpTOTPCode(adminSecret, currentStep+1)})
	if err != nil {
		t.Fatal(err)
	}
	verifyResponse := request(http.MethodPost, mfaPath, mfaBody,
		[]*http.Cookie{challengeCookie}, origin, "")
	if verifyResponse.Code != http.StatusNoContent || verifyResponse.Body.Len() != 0 {
		t.Fatalf("valid MFA response=%d body=%q", verifyResponse.Code, verifyResponse.Body.String())
	}
	sessionCookie := findCookie(t, verifyResponse.Result().Cookies(), adminSessionCookie)
	csrfCookie := findCookie(t, verifyResponse.Result().Cookies(), adminCSRFCookie)
	assertSecureAdminCookie(t, sessionCookie, true)
	assertSecureAdminCookie(t, csrfCookie, false)
	if sessionCookie.Value == "" || csrfCookie.Value == "" || sessionCookie.Value == csrfCookie.Value {
		t.Fatal("admin session and CSRF cookies are not distinct")
	}
	if response := request(http.MethodGet, accessPath, nil,
		[]*http.Cookie{sessionCookie}, "", ""); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"instance_id":"`+instanceID+`"`) ||
		!strings.Contains(response.Body.String(), `"role":"admin"`) ||
		strings.Contains(response.Body.String(), sessionCookie.Value) ||
		strings.Contains(response.Body.String(), adminEmail) {
		t.Fatalf("Admin access-me response=%d body=%s", response.Code, response.Body.String())
	}

	rolePath := "/orbit/api/v1/admin/users/" + admin.ID + "/role"
	if response := request(http.MethodPut, rolePath, []byte(`{"role":"user","reason":"not allowed"}`),
		[]*http.Cookie{sessionCookie, csrfCookie}, origin, csrfCookie.Value); response.Code != http.StatusForbidden {
		t.Fatalf("Admin role mutation was not forbidden: status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPut, rolePath, []byte(`{"role":"user","reason":"not allowed"}`),
		[]*http.Cookie{sessionCookie, csrfCookie}, "https://attacker.example", csrfCookie.Value); response.Code != http.StatusForbidden {
		t.Fatalf("role mutation accepted an untrusted Origin: status=%d", response.Code)
	}

	if response := request(http.MethodPost, logoutPath, nil,
		[]*http.Cookie{sessionCookie, csrfCookie}, "https://attacker.example", csrfCookie.Value); response.Code != http.StatusForbidden {
		t.Fatalf("wrong Origin logout status=%d", response.Code)
	}
	if response := request(http.MethodPost, logoutPath, nil,
		[]*http.Cookie{sessionCookie, csrfCookie}, origin, "mismatched-csrf"); response.Code != http.StatusForbidden {
		t.Fatalf("mismatched CSRF logout status=%d", response.Code)
	}
	if response := request(http.MethodPost, logoutPath, nil,
		[]*http.Cookie{sessionCookie, csrfCookie}, origin, csrfCookie.Value); response.Code != http.StatusNoContent {
		t.Fatalf("valid CSRF logout status=%d body=%s", response.Code, response.Body.String())
	}
	if response := request(http.MethodGet, accessPath, nil,
		[]*http.Cookie{sessionCookie}, "", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out Admin access-me status=%d", response.Code)
	}

	ownerLoginResponse := request(http.MethodPost, loginPath, loginBody(ownerEmail, ownerPassword), nil, origin, "")
	if ownerLoginResponse.Code != http.StatusOK {
		t.Fatalf("Owner Console password step failed: status=%d body=%s", ownerLoginResponse.Code, ownerLoginResponse.Body.String())
	}
	ownerChallengeCookie := findCookie(t, ownerLoginResponse.Result().Cookies(), adminMFAChallengeCookie)
	ownerMFAResponse := request(http.MethodPost, mfaPath,
		[]byte(`{"code":"`+httpTOTPCode(ownerSecret, currentStep+1)+`"}`),
		[]*http.Cookie{ownerChallengeCookie}, origin, "")
	if ownerMFAResponse.Code != http.StatusNoContent {
		t.Fatalf("Owner Console MFA step failed: status=%d body=%s", ownerMFAResponse.Code, ownerMFAResponse.Body.String())
	}
	ownerSessionCookie := findCookie(t, ownerMFAResponse.Result().Cookies(), adminSessionCookie)
	ownerCSRFCookie := findCookie(t, ownerMFAResponse.Result().Cookies(), adminCSRFCookie)
	userRolePath := "/orbit/api/v1/admin/users/" + admin.ID + "/role"
	roleBody := []byte(`{"role":"user","reason":"Remove admin access"}`)
	if response := request(http.MethodPut, userRolePath, roleBody,
		[]*http.Cookie{ownerSessionCookie, ownerCSRFCookie}, origin, "wrong-csrf"); response.Code != http.StatusForbidden {
		t.Fatalf("Owner role mutation accepted mismatched CSRF: status=%d", response.Code)
	}
	if response := request(http.MethodPut, userRolePath, roleBody,
		[]*http.Cookie{ownerSessionCookie, ownerCSRFCookie}, origin, ownerCSRFCookie.Value); response.Code != http.StatusNoContent {
		t.Fatalf("recent-MFA Owner role mutation failed: status=%d body=%s", response.Code, response.Body.String())
	}
	var resultingRole string
	if err = pool.QueryRow(ctx, "SELECT role FROM users WHERE id=$1::uuid", admin.ID).Scan(&resultingRole); err != nil || resultingRole != auth.RoleUser {
		t.Fatalf("Owner HTTP role mutation did not demote target: role=%q err=%v", resultingRole, err)
	}

	// The M3 endpoint is registered, but a revoked session cannot authorize it.
	if response := request(http.MethodPut, "/orbit/api/v1/admin/users/"+admin.ID+"/role",
		roleBody, []*http.Cookie{sessionCookie, csrfCookie}, origin, csrfCookie.Value); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked Admin session reached M3 role route: status=%d", response.Code)
	}
	for _, secret := range []string{
		ownerEmail, adminEmail, userEmail, ownerPassword, adminPassword, userPassword,
		challengeCookie.Value, sessionCookie.Value, csrfCookie.Value,
	} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("Admin HTTP logs contain a credential or personal identifier")
		}
	}
}

func isolatedHTTPAuthStore(t *testing.T) (postgres.Store, *pgxpool.Pool, context.Context, string) {
	t.Helper()
	dsn := os.Getenv("ORBIT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("ORBIT_TEST_DATABASE_URL missing: isolated disposable PostGIS integration database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	adminPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	suffix := make([]byte, 8)
	if _, err = rand.Read(suffix); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	schema := "auth_http_test_" + hex.EncodeToString(suffix)
	if _, err = adminPool.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	extensionTx, err := adminPool.Begin(ctx)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	if _, err = extensionTx.Exec(ctx, "SELECT pg_advisory_xact_lock(713024001)"); err == nil {
		_, err = extensionTx.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS postgis WITH SCHEMA public")
	}
	if err == nil {
		_, err = extensionTx.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public")
	}
	if err != nil {
		_ = extensionTx.Rollback(ctx)
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	if err = extensionTx.Commit(ctx); err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		_, _ = adminPool.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		adminPool.Close()
	})

	store := postgres.Store{Pool: pool}
	if err = store.Migrate(ctx, false); err != nil {
		t.Fatal(err)
	}
	instanceID, err := store.InstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return store, pool, ctx, instanceID
}

func httpTOTPCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(counter[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 0x0f
	value := binary.BigEndian.Uint32(digest[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1_000_000)
}
