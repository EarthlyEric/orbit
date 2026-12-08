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
	"example.com/orbit/backend/internal/realtime"
)

const testRealtimeInstanceID = "c72afe01-00b0-4000-8000-000000000001"

type fakeRealtimeTicketService struct {
	calls     int
	principal auth.Principal
	err       error
}

func (f *fakeRealtimeTicketService) CreateTicket(_ context.Context, principal auth.Principal) (realtime.Ticket, error) {
	f.calls++
	f.principal = principal
	return realtime.Ticket{
		Token:     "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		ExpiresAt: time.Date(2026, 11, 24, 10, 0, 30, 0, time.UTC),
	}, f.err
}

func TestRealtimeTicketRequiresBearerAndUsesAuthenticatedPrincipal(t *testing.T) {
	deviceID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	authService := &fakeAuthService{deviceID: &deviceID}
	ticketService := &fakeRealtimeTicketService{}
	ok := func(context.Context) error { return nil }
	handler := NewRouterWithRealtime(
		"", testRealtimeInstanceID, "", ok, ok, slog.New(slog.NewJSONHandler(nilWriter{}, nil)),
		nil, nil, nil, ticketService, nil, authService,
	)

	withoutBearer := httptest.NewRecorder()
	handler.ServeHTTP(withoutBearer, httptest.NewRequest(http.MethodPost, "/api/v1/realtime/ticket", nil))
	if withoutBearer.Code != http.StatusUnauthorized || ticketService.calls != 0 {
		t.Fatalf("unauthenticated ticket request status=%d calls=%d", withoutBearer.Code, ticketService.calls)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/realtime/ticket", nil)
	request.Header.Set("Authorization", "Bearer synthetic-access-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("ticket response status=%d cache=%q body=%s", response.Code, response.Header().Get("Cache-Control"), response.Body.String())
	}
	if ticketService.calls != 1 || ticketService.principal.UserID != "synthetic-user" ||
		ticketService.principal.DeviceID == nil || *ticketService.principal.DeviceID != deviceID {
		t.Fatalf("ticket service received wrong principal: %+v", ticketService.principal)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["ticket"] != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" || body["expires_at"] == nil {
		t.Fatalf("ticket response shape=%v", body)
	}
	for _, forbidden := range []string{"session_id", "user_id", "instance_id", "access_token"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("ticket response contains %q", forbidden)
		}
	}
}

type nilWriter struct{}

func (nilWriter) Write(p []byte) (int, error) { return len(p), nil }
