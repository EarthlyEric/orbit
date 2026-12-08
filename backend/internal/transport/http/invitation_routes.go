package httptransport

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/invitation"
	"github.com/go-chi/chi/v5"
)

func registerInvitationRoutes(
	r *chi.Mux,
	apiBase string,
	instanceID string,
	consoleOrigin string,
	authService AuthService,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	service InvitationService,
) {
	r.Post(apiBase+"/registration-invitations", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateInvitationMutation(
			w, req, instanceID, consoleOrigin, authService, adminService, elevationService,
		)
		if !ok {
			return
		}
		var body struct {
			ExpiresInSeconds int64 `json:"expires_in_seconds"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		var lifetime time.Duration
		if body.ExpiresInSeconds != 0 {
			lifetime = time.Duration(body.ExpiresInSeconds) * time.Second
		}
		created, err := service.Create(req.Context(), principal, invitation.CreateInput{Lifetime: lifetime})
		if writeInvitationError(w, req, err) {
			return
		}
		writeJSON(w, http.StatusCreated, created)
	})

	r.Get(apiBase+"/registration-invitations", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateInvitationRead(
			w, req, instanceID, consoleOrigin, authService, adminService, elevationService,
		)
		if !ok {
			return
		}
		limit := 50
		if raw := req.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			limit = parsed
		}
		items, err := service.List(req.Context(), principal, limit)
		if writeInvitationError(w, req, err) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Delete(apiBase+"/registration-invitations/{id}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateInvitationMutation(
			w, req, instanceID, consoleOrigin, authService, adminService, elevationService,
		)
		if !ok {
			return
		}
		err := service.Revoke(req.Context(), principal, chi.URLParam(req, "id"))
		if writeInvitationError(w, req, err) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func authenticateInvitationRead(
	w http.ResponseWriter,
	req *http.Request,
	instanceID, consoleOrigin string,
	authService AuthService,
	adminService AdminAuthService,
	elevationService AdminElevationService,
) (auth.Principal, bool) {
	if req.Header.Get("Authorization") != "" {
		return authenticateBearer(w, req, authService)
	}
	if adminService == nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.Principal{}, false
	}
	principal, ok := authenticateAdminCapability(
		w, req, instanceID, consoleOrigin, adminService, elevationService,
		auth.CapabilityAdminInvitationsManage,
	)
	if !ok {
		return auth.Principal{}, false
	}
	return auth.Principal{SessionID: principal.SessionID, UserID: principal.UserID}, true
}

func authenticateInvitationMutation(
	w http.ResponseWriter,
	req *http.Request,
	instanceID, consoleOrigin string,
	authService AuthService,
	adminService AdminAuthService,
	elevationService AdminElevationService,
) (auth.Principal, bool) {
	if req.Header.Get("Authorization") != "" {
		return authenticateBearer(w, req, authService)
	}
	if adminService == nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.Principal{}, false
	}
	principal, ok := authenticateAdminMutation(
		w, req, instanceID, consoleOrigin, adminService, elevationService,
		auth.CapabilityAdminInvitationsManage,
	)
	if !ok {
		return auth.Principal{}, false
	}
	return auth.Principal{SessionID: principal.SessionID, UserID: principal.UserID}, true
}

func registerInvitationPermissionRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	service InvitationService,
) {
	r.Put(apiBase+"/admin/users/{id}/invitation-permission", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminInvitationsManage,
		)
		if !ok {
			return
		}
		var body struct {
			CanInviteUsers bool   `json:"can_invite_users"`
			Reason         string `json:"reason"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		err := service.SetPermission(
			req.Context(), principal, chi.URLParam(req, "id"),
			body.CanInviteUsers, body.Reason, w.Header().Get("X-Request-ID"),
		)
		if writeInvitationAdminError(w, req, err) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerRegistrationPolicyRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	service InvitationService,
) {
	r.Get(apiBase+"/admin/registration-policy", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminInvitationsManage,
		); !ok {
			return
		}
		policy, err := service.Policy(req.Context())
		if err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		writeJSON(w, http.StatusOK, policy)
	})

	r.Put(apiBase+"/admin/registration-policy", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminInvitationsManage,
		)
		if !ok {
			return
		}
		var body struct {
			RegistrationMode   string `json:"registration_mode"`
			InvitationCreators string `json:"invitation_creators"`
			Reason             string `json:"reason"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		policy, err := service.SetPolicy(
			req.Context(), principal,
			auth.RegistrationPolicy{
				RegistrationMode:   body.RegistrationMode,
				InvitationCreators: body.InvitationCreators,
			},
			body.Reason, w.Header().Get("X-Request-ID"),
		)
		if writeInvitationAdminError(w, req, err) {
			return
		}
		writeJSON(w, http.StatusOK, policy)
	})
}

func writeInvitationError(w http.ResponseWriter, req *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case writeCooldownError(w, req, err):
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, invitation.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, invitation.ErrForbidden):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, invitation.ErrNotFound):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, invitation.ErrConflict):
		writeError(w, req, http.StatusConflict, "CONFLICT", "Invitation is no longer available")
	case errors.Is(err, invitation.ErrNotInviteOnly):
		writeError(w, req, http.StatusConflict, "REGISTRATION_NOT_INVITE_ONLY", "Registration is not invite only")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
	return true
}

func writeInvitationAdminError(w http.ResponseWriter, req *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, invitation.ErrInvalidInput) {
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
		return true
	}
	if errors.Is(err, auth.ErrNotFound) {
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
		return true
	}
	if errors.Is(err, auth.ErrInvalidInput) {
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
		return true
	}
	return writeAdminMutationError(w, req, err) != nil
}
