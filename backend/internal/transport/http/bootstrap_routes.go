package httptransport

import (
	"errors"
	"net/http"
	"strings"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/bootstrap"
)

type bootstrapChallengeRequest struct {
	Username             string `json:"username"`
	DisplayName          string `json:"display_name"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

type bootstrapCompleteRequest struct {
	ChallengeToken string `json:"challenge_token"`
	Code           string `json:"code"`
}

func registerBootstrapRoutes(r router, apiBase, consoleOrigin string, service BootstrapService) {
	r.Get(apiBase+"/admin/bootstrap/status", func(w http.ResponseWriter, req *http.Request) {
		// Same-origin browser GET requests do not carry an Origin header. The
		// status response contains no secret, so allow an absent Origin while
		// rejecting a supplied mismatched Origin. Mutating endpoints below
		// still require the exact configured Origin.
		if origin := req.Header.Get("Origin"); origin != "" && !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		status, err := service.Status(req.Context())
		if err != nil {
			writeError(w, req, http.StatusServiceUnavailable, "SETUP_UNAVAILABLE", "Setup is unavailable")
			return
		}
		writeJSON(w, http.StatusOK, status)
	})

	r.Post(apiBase+"/admin/bootstrap/challenge", func(w http.ResponseWriter, req *http.Request) {
		if !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		var body bootstrapChallengeRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		challenge, err := service.CreateChallenge(req.Context(), bootstrapTokenHeader(req), bootstrap.ChallengeInput{
			Username:             body.Username,
			DisplayName:          body.DisplayName,
			Password:             body.Password,
			PasswordConfirmation: body.PasswordConfirmation,
		})
		switch {
		case errors.Is(err, bootstrap.ErrInvalidInput):
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
		case errors.Is(err, bootstrap.ErrInvalidToken):
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
		case errors.Is(err, bootstrap.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Try again later")
		case errors.Is(err, bootstrap.ErrDisabled):
			writeError(w, req, http.StatusServiceUnavailable, "SETUP_UNAVAILABLE", "Setup is unavailable")
		case errors.Is(err, auth.ErrOwnerAlreadyInitialized):
			writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Setup failed")
		default:
			writeJSON(w, http.StatusOK, challenge)
		}
	})

	r.Post(apiBase+"/admin/bootstrap/complete", func(w http.ResponseWriter, req *http.Request) {
		if !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		var body bootstrapCompleteRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		err := service.Complete(req.Context(), bootstrapTokenHeader(req), body.ChallengeToken, body.Code)
		switch {
		case errors.Is(err, bootstrap.ErrInvalidChallenge):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Setup verification failed")
		case errors.Is(err, bootstrap.ErrInvalidToken):
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
		case errors.Is(err, bootstrap.ErrDisabled):
			writeError(w, req, http.StatusServiceUnavailable, "SETUP_UNAVAILABLE", "Setup is unavailable")
		case errors.Is(err, auth.ErrOwnerAlreadyInitialized):
			writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Setup failed")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

type router interface {
	Get(string, http.HandlerFunc)
	Post(string, http.HandlerFunc)
}

func bootstrapTokenHeader(req *http.Request) string {
	token := req.Header.Get("X-Orbit-Bootstrap-Token")
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return ""
	}
	return token
}
