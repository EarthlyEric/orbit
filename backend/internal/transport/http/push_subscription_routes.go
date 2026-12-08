package httptransport

import (
	"errors"
	"net/http"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/push"
	"github.com/go-chi/chi/v5"
)

func registerPushSubscriptionRoutes(
	r *chi.Mux,
	apiBase string,
	authService AuthService,
	service PushSubscriptionService,
) {
	r.Put(apiBase+"/devices/{deviceID}/push-subscription", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			Endpoint string `json:"endpoint"`
			P256dh   string `json:"p256dh"`
			Auth     string `json:"auth"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		if err := service.Put(req.Context(), principal, chi.URLParam(req, "deviceID"), push.SubscriptionInput{
			Endpoint: body.Endpoint,
			P256dh:   body.P256dh,
			Auth:     body.Auth,
		}); err != nil {
			writePushSubscriptionError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Delete(apiBase+"/devices/{deviceID}/push-subscription", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := service.Delete(req.Context(), principal, chi.URLParam(req, "deviceID")); err != nil {
			writePushSubscriptionError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerPushConfigurationRoute(
	r *chi.Mux,
	apiBase string,
	authService AuthService,
	vapidPublicKey string,
) {
	r.Get(apiBase+"/push/config", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateBearer(w, req, authService); !ok {
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"vapid_public_key": vapidPublicKey,
		})
	})
}

func writePushSubscriptionError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, push.ErrInvalidSubscription):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, push.ErrSubscriptionForbidden):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, push.ErrSubscriptionNotFound):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, push.ErrSubscriptionConflict):
		writeError(w, req, http.StatusConflict, "CONFLICT", "Request conflicts with current state")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
