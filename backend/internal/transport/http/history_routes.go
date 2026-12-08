package httptransport

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/location"
	"github.com/go-chi/chi/v5"
)

func registerLocationHistoryRoutes(
	r *chi.Mux,
	apiBase string,
	authService AuthService,
	historyService LocationHistoryService,
) {
	r.Get(apiBase+"/me/location-history/preferences", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		preferences, err := historyService.HistoryPreferences(req.Context(), principal.UserID)
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, preferences)
	})

	r.Put(apiBase+"/me/location-history/preferences", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			Enabled       *bool `json:"enabled"`
			RetentionDays *int  `json:"retention_days"`
		}
		if !decodeRequest(w, req, &body) || body.Enabled == nil || body.RetentionDays == nil {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		preferences, err := historyService.SetHistoryPreferences(req.Context(), principal.UserID, location.HistoryPreferenceUpdate{
			Enabled: *body.Enabled, RetentionDays: *body.RetentionDays,
		})
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, preferences)
	})

	r.Get(apiBase+"/me/location-history", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		query, valid := parseHistoryTripQuery(req)
		if !valid {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		page, err := historyService.ListHistoryTrips(req.Context(), principal.UserID, principal.UserID, query)
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})

	r.Delete(apiBase+"/me/location-history", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := historyService.ClearHistory(req.Context(), principal.UserID); err != nil {
			writeHistoryError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Get(apiBase+"/me/location-history/{tripID}/route", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		query, valid := parseHistoryRouteQuery(req)
		if !valid {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		query.TripID = chi.URLParam(req, "tripID")
		page, err := historyService.ListHistoryRoute(req.Context(), principal.UserID, principal.UserID, query)
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})

	r.Get(apiBase+"/users/{ownerID}/location-history", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		query, valid := parseHistoryTripQuery(req)
		if !valid {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		page, err := historyService.ListHistoryTrips(
			req.Context(), principal.UserID, chi.URLParam(req, "ownerID"), query,
		)
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})

	r.Get(apiBase+"/users/{ownerID}/location-history/{tripID}/route", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		query, valid := parseHistoryRouteQuery(req)
		if !valid {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		query.TripID = chi.URLParam(req, "tripID")
		page, err := historyService.ListHistoryRoute(
			req.Context(), principal.UserID, chi.URLParam(req, "ownerID"), query,
		)
		if err != nil {
			writeHistoryError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func parseHistoryTripQuery(req *http.Request) (location.HistoryTripQuery, bool) {
	if !onlyHistoryQueryParams(req, "from", "to", "limit", "cursor") {
		return location.HistoryTripQuery{}, false
	}
	values := req.URL.Query()
	from, fromErr := time.Parse(time.RFC3339Nano, values.Get("from"))
	to, toErr := time.Parse(time.RFC3339Nano, values.Get("to"))
	limit, limitErr := parseHistoryLimit(values.Get("limit"))
	if fromErr != nil || toErr != nil || limitErr != nil {
		return location.HistoryTripQuery{}, false
	}
	return location.HistoryTripQuery{
		From: from.UTC(), To: to.UTC(), Limit: limit, Cursor: values.Get("cursor"),
	}, true
}

func parseHistoryRouteQuery(req *http.Request) (location.HistoryRouteQuery, bool) {
	if !onlyHistoryQueryParams(req, "limit", "cursor") {
		return location.HistoryRouteQuery{}, false
	}
	limit, err := parseHistoryLimit(req.URL.Query().Get("limit"))
	if err != nil {
		return location.HistoryRouteQuery{}, false
	}
	return location.HistoryRouteQuery{Limit: limit, Cursor: req.URL.Query().Get("cursor")}, true
}

func parseHistoryLimit(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	return strconv.Atoi(raw)
}

func onlyHistoryQueryParams(req *http.Request, allowed ...string) bool {
	allow := make(map[string]struct{}, len(allowed))
	for _, name := range allowed {
		allow[name] = struct{}{}
	}
	for name, values := range req.URL.Query() {
		if _, ok := allow[name]; !ok || len(values) != 1 {
			return false
		}
	}
	return true
}

func writeHistoryError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case writeCooldownError(w, req, err):
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, location.ErrHistoryInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, location.ErrHistoryForbidden), errors.Is(err, location.ErrHistoryNotFound):
		// The same response hides whether a user, trip, or sharing grant exists.
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}
