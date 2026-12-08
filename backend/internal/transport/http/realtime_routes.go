package httptransport

import (
	"errors"
	"net/http"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/realtime"
)

func registerRealtimeTicketRoute(r interface {
	Post(string, http.HandlerFunc)
}, apiBase string, authService AuthService, ticketService RealtimeTicketService) {
	r.Post(apiBase+"/realtime/ticket", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		ticket, err := ticketService.CreateTicket(req.Context(), principal)
		if err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, realtime.ErrInvalidTicket) {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required")
				return
			}
			writeError(w, req, http.StatusServiceUnavailable, "UNAVAILABLE", "Realtime unavailable")
			return
		}
		writeJSON(w, http.StatusOK, ticket)
	})
}
