package httptransport

import (
	"errors"
	"net/http"
	"strconv"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/place"
	"github.com/go-chi/chi/v5"
)

func registerPlaceRoutes(r *chi.Mux, apiBase string, authService AuthService, service PlacesService) {
	r.Get(apiBase+"/places", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := service.ListOwned(req.Context(), principal.UserID)
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Post(apiBase+"/places", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body place.CreateInput
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		item, err := service.Create(req.Context(), principal.UserID, body)
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusCreated, item)
	})

	r.Patch(apiBase+"/places/{placeID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body place.UpdateInput
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		item, err := service.Update(req.Context(), principal.UserID, chi.URLParam(req, "placeID"), body)
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	})

	r.Delete(apiBase+"/places/{placeID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := service.Delete(req.Context(), principal.UserID, chi.URLParam(req, "placeID")); err != nil {
			writePlaceError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Get(apiBase+"/users/{ownerID}/geofence-options", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := service.GeofenceOptions(req.Context(), principal.UserID, chi.URLParam(req, "ownerID"))
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Get(apiBase+"/users/{ownerID}/geofence-subscriptions", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := service.GeofenceSubscriptions(req.Context(), principal.UserID, chi.URLParam(req, "ownerID"))
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Put(apiBase+"/users/{ownerID}/geofence-subscriptions/{placeID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body place.SubscriptionInput
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		item, err := service.SubscribeGeofence(
			req.Context(), principal.UserID, chi.URLParam(req, "ownerID"), chi.URLParam(req, "placeID"), body,
		)
		if err != nil {
			writePlaceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	})

	r.Delete(apiBase+"/users/{ownerID}/geofence-subscriptions/{placeID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := service.UnsubscribeGeofence(
			req.Context(), principal.UserID, chi.URLParam(req, "ownerID"), chi.URLParam(req, "placeID"),
		); err != nil {
			writePlaceError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func writePlaceError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, place.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, place.ErrNotFound), errors.Is(err, place.ErrForbidden):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, place.ErrLimitReached):
		writeError(w, req, http.StatusConflict, "LIMIT_REACHED", "Place limit reached")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}

func parseNotificationLimit(req *http.Request) (int, bool) {
	if !onlyHistoryQueryParams(req, "limit") {
		return 0, false
	}
	raw := req.URL.Query().Get("limit")
	if raw == "" {
		return 0, true
	}
	limit, err := strconv.Atoi(raw)
	return limit, err == nil
}
