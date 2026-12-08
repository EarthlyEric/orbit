package httptransport

import (
	"errors"
	"net/http"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/notification"
	"github.com/go-chi/chi/v5"
)

func registerUserNotificationRoutes(
	r *chi.Mux,
	apiBase string,
	authService AuthService,
	service UserNotificationsService,
) {
	r.Get(apiBase+"/notifications", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		limit, valid := parseNotificationLimit(req)
		if !valid {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		page, err := service.List(req.Context(), principal.UserID, limit)
		if err != nil {
			writeNotificationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})

	r.Post(apiBase+"/notifications/{notificationID}/read", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		item, err := service.MarkRead(req.Context(), principal.UserID, chi.URLParam(req, "notificationID"))
		if err != nil {
			writeNotificationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	})

	r.Post(apiBase+"/notifications/{notificationID}/ack", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := service.Acknowledge(req.Context(), principal.UserID, chi.URLParam(req, "notificationID")); err != nil {
			writeNotificationError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Post(apiBase+"/sos", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body notification.SOSInput
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		receipt, err := service.SendSOS(req.Context(), principal.UserID, body)
		if err != nil {
			writeNotificationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusCreated, receipt)
	})

	r.Get(apiBase+"/sos/{sosID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		receipt, err := service.SOSStatus(req.Context(), principal.UserID, chi.URLParam(req, "sosID"))
		if err != nil {
			writeNotificationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, receipt)
	})

	r.Post(apiBase+"/friends/{recipientID}/quick-messages", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body notification.QuickMessageInput
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		item, err := service.SendQuickMessage(req.Context(), principal.UserID, chi.URLParam(req, "recipientID"), body)
		if err != nil {
			writeNotificationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusCreated, item)
	})
}

func writeNotificationError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, notification.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, notification.ErrNotFound), errors.Is(err, notification.ErrForbidden):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, notification.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Try again later")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
