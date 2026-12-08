package httptransport

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"example.com/orbit/backend/internal/buildinfo"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example.com/orbit/backend/internal/admin"
	"example.com/orbit/backend/internal/auth"
	"example.com/orbit/backend/internal/bootstrap"
	"example.com/orbit/backend/internal/config"
	"example.com/orbit/backend/internal/device"
	"example.com/orbit/backend/internal/invitation"
	"example.com/orbit/backend/internal/location"
	"example.com/orbit/backend/internal/notification"
	"example.com/orbit/backend/internal/observability"
	"example.com/orbit/backend/internal/place"
	"example.com/orbit/backend/internal/push"
	"example.com/orbit/backend/internal/realtime"
	"example.com/orbit/backend/internal/recoveryguard"
	"example.com/orbit/backend/internal/social"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

type Check func(context.Context) error
type AuthService interface {
	Register(context.Context, string, string, string, string) (auth.User, error)
	Login(context.Context, string, string) (auth.TokenPair, error)
	Refresh(context.Context, string) (auth.TokenPair, error)
	Authenticate(context.Context, string) (auth.Principal, error)
	Profile(context.Context, auth.Principal) (auth.UserProfile, error)
	Logout(context.Context, auth.Principal) error
}

type AdminAuthService interface {
	BeginAdminLogin(context.Context, string, string) (auth.AdminLoginChallenge, error)
	CompleteAdminLogin(context.Context, string, string) (auth.AdminLoginSession, error)
	AuthenticateAdminSession(context.Context, string) (auth.AdminSessionPrincipal, error)
	AdminAccess(context.Context, auth.AdminSessionPrincipal, string) (auth.AdminAccessInfo, error)
	LogoutAdminSession(context.Context, auth.AdminSessionPrincipal, string) error
}

type AdminElevationService interface {
	StepUpAdmin(context.Context, auth.Principal, string, string, string) (auth.AdminElevation, error)
	AuthenticateAdminElevation(context.Context, string) (auth.ElevationPrincipal, error)
	AdminAccessForElevation(context.Context, auth.ElevationPrincipal, string) (auth.AdminAccessInfo, error)
}

type AdminMutationService interface {
	ChangeAdminUserRole(context.Context, auth.AdminMutationPrincipal, string, string, string, string) (auth.User, error)
	TransferAdminOwner(context.Context, auth.AdminMutationPrincipal, string, string, string, string, string) (auth.User, error)
}

type AdminUserManagementService interface {
	ListAdminUsers(context.Context, auth.AdminMutationPrincipal, int, string) (auth.AdminUserPage, error)
	ChangeAdminUserStatus(context.Context, auth.AdminMutationPrincipal, string, string, string, string) error
}

// AdminPasswordResetService is optional so test fakes need not implement it
// (ADR 0030 §3).
type AdminPasswordResetService interface {
	IssuePasswordResetCode(context.Context, auth.AdminMutationPrincipal, string, string, string) (auth.PasswordResetCode, error)
	RevokePasswordResetCode(context.Context, auth.AdminMutationPrincipal, string, string) error
}

type AdminDeviceManagementService interface {
	ListAdminDevices(context.Context, auth.AdminMutationPrincipal, int, string) (auth.AdminDevicePage, error)
}

type AdminAuditService interface {
	ListAdminAuditEvents(context.Context, auth.AdminMutationPrincipal, int, string) (auth.AdminAuditPage, error)
}

type AdminOverviewService interface {
	Overview(context.Context) (admin.Overview, error)
}

type AdminServicesService interface {
	Snapshot(context.Context) admin.ServicesSnapshot
}

type AdminBackupsService interface {
	Snapshot(context.Context) admin.BackupStatus
}

type AdminNotificationsService interface {
	Snapshot(context.Context) admin.PushHealth
}

type PushHealthSource interface {
	PushProvider() string
	PushQueueDepth() int
	PushFailed5m() int
}

type AdminLogsService interface {
	List(context.Context, int, string) (admin.LogsPage, error)
}

type AdminSettingsService interface {
	AdminSettingsSnapshot() auth.AdminSettingsSnapshot
}

type BootstrapService interface {
	Status(context.Context) (bootstrap.Status, error)
	CreateChallenge(context.Context, string, bootstrap.ChallengeInput) (bootstrap.Challenge, error)
	Complete(context.Context, string, string, string) error
}

type SocialService interface {
	ListFriends(context.Context, string) ([]social.Friendship, error)
	Invite(context.Context, string, string) (social.Friendship, error)
	AcceptInvitation(context.Context, string, string) (social.Friendship, error)
	DeclineInvitation(context.Context, string, string) (social.Friendship, error)
	BlockFriend(context.Context, string, string) (social.Friendship, error)
	RemoveFriend(context.Context, string, string) error
	ListGrants(context.Context, string) ([]social.Grant, error)
	PutGrant(context.Context, string, string, social.GrantInput) (social.Grant, error)
	RevokeGrant(context.Context, string, string) error
}

// SocialGrantResumer is optional so test fakes need not implement it
// (ADR 0030 §5, POST /sharing/grants/{viewer_id}/resume).
type SocialGrantResumer interface {
	ResumeGrant(context.Context, string, string) (social.Grant, error)
}

type DeviceService interface {
	List(context.Context, auth.Principal) ([]device.Device, error)
	Register(context.Context, auth.Principal, device.RegisterInput) (device.Device, error)
	Update(context.Context, auth.Principal, string, device.UpdateInput) (device.Device, error)
	Revoke(context.Context, auth.Principal, string) error
}

type LocationService interface {
	Ingest(context.Context, string, location.IngestInput) (location.IngestReceipt, error)
	LatestForOwner(context.Context, string) (*location.VisibleLocation, error)
	LatestForFriends(context.Context, string) ([]location.VisibleLocation, error)
}

type LocationHistoryService interface {
	HistoryPreferences(context.Context, string) (location.HistoryPreferences, error)
	SetHistoryPreferences(context.Context, string, location.HistoryPreferenceUpdate) (location.HistoryPreferences, error)
	ClearHistory(context.Context, string) error
	ListHistoryTrips(context.Context, string, string, location.HistoryTripQuery) (location.HistoryTripPage, error)
	ListHistoryRoute(context.Context, string, string, location.HistoryRouteQuery) (location.HistoryRoutePage, error)
}

type PlacesService interface {
	ListOwned(context.Context, string) ([]place.Place, error)
	Create(context.Context, string, place.CreateInput) (place.Place, error)
	Update(context.Context, string, string, place.UpdateInput) (place.Place, error)
	Delete(context.Context, string, string) error
	GeofenceOptions(context.Context, string, string) ([]place.GeofenceOption, error)
	GeofenceSubscriptions(context.Context, string, string) ([]place.GeofenceSubscription, error)
	SubscribeGeofence(context.Context, string, string, string, place.SubscriptionInput) (place.GeofenceSubscription, error)
	UnsubscribeGeofence(context.Context, string, string, string) error
}

type UserNotificationsService interface {
	List(context.Context, string, int) (notification.Page, error)
	MarkRead(context.Context, string, string) (notification.Item, error)
	Acknowledge(context.Context, string, string) error
	SendSOS(context.Context, string, notification.SOSInput) (notification.SOSReceipt, error)
	SOSStatus(context.Context, string, string) (notification.SOSReceipt, error)
	SendQuickMessage(context.Context, string, string, notification.QuickMessageInput) (notification.Item, error)
}

type PushSubscriptionService interface {
	Put(context.Context, auth.Principal, string, push.SubscriptionInput) error
	Delete(context.Context, auth.Principal, string) error
}

type InvitationService interface {
	Create(context.Context, auth.Principal, invitation.CreateInput) (invitation.Created, error)
	List(context.Context, auth.Principal, int) ([]invitation.Invitation, error)
	Revoke(context.Context, auth.Principal, string) error
	SetPermission(context.Context, auth.AdminMutationPrincipal, string, bool, string, string) error
	Policy(context.Context) (auth.RegistrationPolicy, error)
	SetPolicy(context.Context, auth.AdminMutationPrincipal, auth.RegistrationPolicy, string, string) (auth.RegistrationPolicy, error)
}

type M5Services struct {
	Places            PlacesService
	Notifications     UserNotificationsService
	PushHealth        PushHealthSource
	PushVAPIDPublic   string
	PushSubscriptions PushSubscriptionService
	Invitations       InvitationService
}

type RealtimeTicketService interface {
	CreateTicket(context.Context, auth.Principal) (realtime.Ticket, error)
}

const (
	adminMFAChallengeCookie = "__Host-orbit-admin-mfa"
	adminSessionCookie      = "__Host-orbit-admin-session"
	adminCSRFCookie         = "__Host-orbit-admin-csrf"
)

type Discovery struct {
	InstanceID    string `json:"instance_id"`
	Product       string `json:"product"`
	APIVersions   []int  `json:"api_versions"`
	APIBasePath   string `json:"api_base_path"`
	ServerVersion string `json:"server_version"`
	// BuildChannel/BuildCommit let release and nightly clients require an identical build (ADR 0028).
	BuildChannel string   `json:"build_channel"`
	BuildCommit  string   `json:"build_commit,omitempty"`
	AuthModes    []string `json:"auth_modes"`
	MapStyleURL  string   `json:"map_style_url,omitempty"`
	// RegistrationMode is a UI hint only; POST /auth/register enforces it.
	RegistrationMode string `json:"registration_mode,omitempty"`
}

// RegistrationModeProvider exposes the server-enforced registration mode for discovery.
type RegistrationModeProvider interface {
	RegistrationMode(context.Context) string
}

func NewRouter(prefix, instanceID string, db, redis Check, logger *slog.Logger, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, "", "", nil, nil, nil, nil, nil, nil, db, redis, logger, authServices...)
}

func NewRouterWithConsoleOrigin(prefix, instanceID, consoleOrigin string, db, redis Check, logger *slog.Logger, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, "", nil, nil, nil, nil, nil, nil, db, redis, logger, authServices...)
}

// NewRouterWithSocial enables the friend and sharing APIs in addition to auth.
func NewRouterWithSocial(prefix, instanceID, consoleOrigin string, db, redis Check, logger *slog.Logger, socialService SocialService, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, "", socialService, nil, nil, nil, nil, nil, db, redis, logger, authServices...)
}

// NewRouterWithDevices enables owner-bound device registration and preferences.
func NewRouterWithDevices(prefix, instanceID, consoleOrigin string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, "", socialService, deviceService, nil, nil, nil, nil, db, redis, logger, authServices...)
}

// NewRouterWithLocations enables the authenticated device and latest-location APIs.
func NewRouterWithLocations(prefix, instanceID, consoleOrigin string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, locationService LocationService, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, "", socialService, deviceService, locationService, nil, nil, nil, db, redis, logger, authServices...)
}

// NewRouterWithRealtime enables the one-use ticket endpoint and authenticated WebSocket.
func NewRouterWithRealtime(prefix, instanceID, consoleOrigin string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, authServices ...AuthService) http.Handler {
	return NewRouterWithRealtimeAndMapStyle(prefix, instanceID, consoleOrigin, "", db, redis, logger, socialService, deviceService, locationService, ticketService, realtimeHub, authServices...)
}

// NewRouterWithRealtimeAndMapStyle advertises the operator-configured HTTPS style URL in public discovery.
func NewRouterWithRealtimeAndMapStyle(prefix, instanceID, consoleOrigin, mapStyleURL string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, mapStyleURL, socialService, deviceService, locationService, ticketService, realtimeHub, nil, db, redis, logger, authServices...)
}

// NewRouterWithRealtimeAndAdminOverviewAndMapStyle enables the aggregate M3 dashboard API.
func NewRouterWithRealtimeAndAdminOverviewAndMapStyle(prefix, instanceID, consoleOrigin, mapStyleURL string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, overviewService AdminOverviewService, authServices ...AuthService) http.Handler {
	return newRouter(prefix, instanceID, consoleOrigin, mapStyleURL, socialService, deviceService, locationService, ticketService, realtimeHub, overviewService, db, redis, logger, authServices...)
}

// NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetrics lets the running server share
// bounded telemetry with retention workers without exposing metrics through the public proxy.
func NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetrics(prefix, instanceID, consoleOrigin, mapStyleURL string, db, redis Check, logger *slog.Logger, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, overviewService AdminOverviewService, metrics *observability.Metrics, authServices ...AuthService) http.Handler {
	return newRouterWithMetrics(prefix, instanceID, consoleOrigin, mapStyleURL, socialService, deviceService, locationService, ticketService, realtimeHub, overviewService, metrics, db, redis, logger, authServices...)
}

// NewRouterWithM5Services enables user Place, geofence preference, inbox and SOS APIs.
// These services are only registered behind bearer authentication.
func NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5Services(
	prefix, instanceID, consoleOrigin, mapStyleURL string,
	db, redis Check,
	logger *slog.Logger,
	socialService SocialService,
	deviceService DeviceService,
	locationService LocationService,
	ticketService RealtimeTicketService,
	realtimeHub *realtime.Hub,
	overviewService AdminOverviewService,
	metrics *observability.Metrics,
	m5Services M5Services,
	authServices ...AuthService,
) http.Handler {
	return newRouterWithM5Services(
		prefix, instanceID, consoleOrigin, mapStyleURL,
		socialService, deviceService, locationService, ticketService, realtimeHub,
		overviewService, metrics, m5Services, nil, db, redis, logger, authServices...,
	)
}

// NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5ServicesAndBootstrap
// enables the one-time Console first-install Owner bootstrap flow.
func NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5ServicesAndBootstrap(
	prefix, instanceID, consoleOrigin, mapStyleURL string,
	db, redis Check,
	logger *slog.Logger,
	socialService SocialService,
	deviceService DeviceService,
	locationService LocationService,
	ticketService RealtimeTicketService,
	realtimeHub *realtime.Hub,
	overviewService AdminOverviewService,
	metrics *observability.Metrics,
	m5Services M5Services,
	bootstrapService BootstrapService,
	authServices ...AuthService,
) http.Handler {
	return newRouterWithM5Services(
		prefix, instanceID, consoleOrigin, mapStyleURL,
		socialService, deviceService, locationService, ticketService, realtimeHub,
		overviewService, metrics, m5Services, bootstrapService, db, redis, logger, authServices...,
	)
}

func newRouter(prefix, instanceID, consoleOrigin, mapStyleURL string, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, overviewService AdminOverviewService, db, redis Check, logger *slog.Logger, authServices ...AuthService) http.Handler {
	return newRouterWithMetrics(prefix, instanceID, consoleOrigin, mapStyleURL, socialService, deviceService, locationService, ticketService, realtimeHub, overviewService, nil, db, redis, logger, authServices...)
}

func newRouterWithMetrics(prefix, instanceID, consoleOrigin, mapStyleURL string, socialService SocialService, deviceService DeviceService, locationService LocationService, ticketService RealtimeTicketService, realtimeHub *realtime.Hub, overviewService AdminOverviewService, metrics *observability.Metrics, db, redis Check, logger *slog.Logger, authServices ...AuthService) http.Handler {
	return newRouterWithM5Services(
		prefix, instanceID, consoleOrigin, mapStyleURL, socialService, deviceService,
		locationService, ticketService, realtimeHub, overviewService, metrics, M5Services{},
		nil, db, redis, logger, authServices...,
	)
}

func newRouterWithM5Services(
	prefix, instanceID, consoleOrigin, mapStyleURL string,
	socialService SocialService,
	deviceService DeviceService,
	locationService LocationService,
	ticketService RealtimeTicketService,
	realtimeHub *realtime.Hub,
	overviewService AdminOverviewService,
	metrics *observability.Metrics,
	m5Services M5Services,
	bootstrapService BootstrapService,
	db, redis Check,
	logger *slog.Logger,
	authServices ...AuthService,
) http.Handler {
	servicesService := admin.NewServicesService(
		admin.DependencyProbe(db),
		admin.DependencyProbe(redis),
		nil,
	)
	backupsService := admin.NewBackupsService()
	notificationsService := admin.NewNotificationsService(nil, m5Services.PushHealth)
	var logStore *admin.LogStore
	if provider, ok := logger.Handler().(interface {
		AdminLogStore() *admin.LogStore
	}); ok {
		logStore = provider.AdminLogStore()
	}
	logsService := admin.NewLogsService(logStore)
	if metrics == nil {
		metrics = observability.NewMetrics()
	}
	if realtimeHub != nil {
		metrics.SetWebSocketConnectionSource(realtimeHub.ConnectionCount)
	}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			id := make([]byte, 16)
			_, _ = rand.Read(id)
			w.Header().Set("X-Request-ID", hex.EncodeToString(id))
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			routeCtx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
			defer cancel()
			req = req.WithContext(routeCtx)
			if !isWebSocketUpgrade(req) {
				controller := http.NewResponseController(w)
				_ = controller.SetReadDeadline(time.Now().Add(10 * time.Second))
				_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
				defer func() {
					_ = controller.SetReadDeadline(time.Time{})
					_ = controller.SetWriteDeadline(time.Time{})
				}()
			}
			response := chimiddleware.NewWrapResponseWriter(w, req.ProtoMajor)
			defer func() {
				if recover() != nil && response.BytesWritten() == 0 {
					writeJSON(response, http.StatusInternalServerError, map[string]string{"status": "degraded"})
				}
				status := response.Status()
				if status == 0 {
					status = http.StatusOK
				}
				route := "unmatched"
				if routeContext := chi.RouteContext(req.Context()); routeContext != nil {
					if pattern := routeContext.RoutePattern(); pattern != "" {
						route = pattern
					}
				}
				if strings.HasSuffix(route, "/.well-known/orbit") {
					route = "public_discovery"
				}
				metrics.RecordHTTPRequest(route, req.Method, status, time.Since(start))
				// Never log URL, query, headers, body, remote address or raw errors.
				logger.Info("request completed",
					"duration_ms", time.Since(start).Milliseconds(),
					"route", route,
					"method", req.Method,
					"status", status,
				)
			}()
			next.ServeHTTP(response, req)
		})
	})
	var registrationModes RegistrationModeProvider
	if len(authServices) > 0 && authServices[0] != nil {
		registrationModes, _ = authServices[0].(RegistrationModeProvider)
	}
	build := buildinfo.Current()
	r.Get(prefix+"/.well-known/orbit", func(w http.ResponseWriter, req *http.Request) {
		registrationMode := ""
		if registrationModes != nil {
			registrationMode = registrationModes.RegistrationMode(req.Context())
		}
		writeJSON(w, 200, Discovery{
			RegistrationMode: registrationMode,
			InstanceID:       instanceID,
			Product:          "orbit",
			APIVersions:      []int{1},
			APIBasePath:      "/api/v1",
			ServerVersion:    build.DisplayVersion(),
			BuildChannel:     build.Channel,
			BuildCommit:      build.AdvertisedCommit(),
			AuthModes:        []string{"password"},
			MapStyleURL:      mapStyleURL,
		})
	})
	r.Get(prefix+"/health/live", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	r.Get(prefix+"/health/ready", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		dbErr := db(ctx)
		redisErr := redis(ctx)
		if dbErr != nil || redisErr != nil {
			writeJSON(w, 503, map[string]string{"status": "degraded"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	if bootstrapService != nil {
		registerBootstrapRoutes(r, prefix+"/api/v1", consoleOrigin, bootstrapService)
	}
	// Scrape endpoint is intentionally not proxied by Caddy and has no identity labels.
	r.Get("/internal/metrics", metrics.Handler().ServeHTTP)
	if len(authServices) > 0 && authServices[0] != nil {
		registerAuthRoutes(r, prefix+"/api/v1", authServices[0])
		elevationService, _ := authServices[0].(AdminElevationService)
		if adminService, ok := authServices[0].(AdminAuthService); ok {
			registerAdminAuthRoutes(r, prefix+"/api/v1", instanceID, consoleOrigin, adminService, elevationService)
			if overviewService != nil {
				registerAdminOverviewRoute(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, overviewService,
				)
			}
			if mutationService, ok := authServices[0].(AdminMutationService); ok {
				registerAdminMutationRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, mutationService,
				)
			}
			if userService, ok := authServices[0].(AdminUserManagementService); ok {
				registerAdminUserRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, userService,
				)
			}
			if resetService, ok := authServices[0].(AdminPasswordResetService); ok {
				registerAdminPasswordResetRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, resetService,
				)
			}
			if deviceAdminService, ok := authServices[0].(AdminDeviceManagementService); ok {
				registerAdminDeviceRoute(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, deviceAdminService,
				)
			}
			if auditService, ok := authServices[0].(AdminAuditService); ok {
				registerAdminAuditRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, auditService,
				)
			}
			registerAdminServicesRoute(
				r, prefix+"/api/v1", instanceID, consoleOrigin,
				adminService, elevationService, servicesService,
			)
			if settingsService, ok := authServices[0].(AdminSettingsService); ok {
				registerAdminSettingsRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, settingsService,
				)
			}
			registerAdminBackupsRoute(
				r, prefix+"/api/v1", instanceID, consoleOrigin,
				adminService, elevationService, backupsService,
			)
			registerAdminNotificationsRoute(
				r, prefix+"/api/v1", instanceID, consoleOrigin,
				adminService, elevationService, notificationsService,
			)
			if m5Services.Invitations != nil {
				registerInvitationPermissionRoute(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, m5Services.Invitations,
				)
				registerRegistrationPolicyRoutes(
					r, prefix+"/api/v1", instanceID, consoleOrigin,
					adminService, elevationService, m5Services.Invitations,
				)
			}
			registerAdminLogsRoute(
				r, prefix+"/api/v1", instanceID, consoleOrigin,
				adminService, elevationService, logsService,
			)
		}
		if elevationService != nil {
			registerAdminElevationRoutes(r, prefix+"/api/v1", instanceID, authServices[0], elevationService)
		}
		if socialService != nil {
			registerSocialRoutes(r, prefix+"/api/v1", authServices[0], socialService)
		}
		if deviceService != nil {
			registerDeviceRoutes(r, prefix+"/api/v1", authServices[0], deviceService)
		}
		if m5Services.PushSubscriptions != nil {
			registerPushSubscriptionRoutes(r, prefix+"/api/v1", authServices[0], m5Services.PushSubscriptions)
		}
		if m5Services.PushVAPIDPublic != "" {
			registerPushConfigurationRoute(r, prefix+"/api/v1", authServices[0], m5Services.PushVAPIDPublic)
		}
		if m5Services.Invitations != nil {
			var adminService AdminAuthService
			if candidate, ok := authServices[0].(AdminAuthService); ok {
				adminService = candidate
			}
			var elevationService AdminElevationService
			if candidate, ok := authServices[0].(AdminElevationService); ok {
				elevationService = candidate
			}
			registerInvitationRoutes(
				r,
				prefix+"/api/v1",
				instanceID,
				consoleOrigin,
				authServices[0],
				adminService,
				elevationService,
				m5Services.Invitations,
			)
		}
		if locationService != nil {
			registerLocationRoutes(r, prefix+"/api/v1", authServices[0], locationService, metrics)
		}
		if m5Services.Places != nil {
			registerPlaceRoutes(r, prefix+"/api/v1", authServices[0], m5Services.Places)
		}
		if m5Services.Notifications != nil {
			registerUserNotificationRoutes(r, prefix+"/api/v1", authServices[0], m5Services.Notifications)
		}
		if ticketService != nil {
			registerRealtimeTicketRoute(r, prefix+"/api/v1", authServices[0], ticketService)
		}
	}
	if realtimeHub != nil {
		r.Get(prefix+"/api/v1/ws", realtimeHub.ServeHTTP)
	}
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "not_found", "message": "Not found", "request_id": w.Header().Get("X-Request-ID")}})
	})
	return r
}

func isWebSocketUpgrade(req *http.Request) bool {
	return strings.EqualFold(req.Header.Get("Upgrade"), "websocket")
}

func registerLocationRoutes(r *chi.Mux, apiBase string, authService AuthService, locationService LocationService, metrics *observability.Metrics) {
	r.Post(apiBase+"/locations", func(w http.ResponseWriter, req *http.Request) {
		accepted := false
		defer func() {
			metrics.RecordLocationIngest(accepted)
		}()
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			ClientEventID    string    `json:"client_event_id"`
			DeviceID         string    `json:"device_id"`
			RecordedAt       time.Time `json:"recorded_at"`
			Latitude         float64   `json:"lat"`
			Longitude        float64   `json:"lon"`
			AccuracyM        float64   `json:"accuracy_m"`
			BatteryPct       *int      `json:"battery_pct"`
			IsCharging       *bool     `json:"is_charging"`
			SpeedMPS         *float64  `json:"speed_mps"`
			SpeedAccuracyMPS *float64  `json:"speed_accuracy_mps"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		if principal.DeviceID == nil || strings.ToLower(*principal.DeviceID) != strings.ToLower(body.DeviceID) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
			return
		}
		receipt, err := locationService.Ingest(req.Context(), principal.UserID, location.IngestInput{
			ClientEventID:    body.ClientEventID,
			DeviceID:         body.DeviceID,
			RecordedAt:       body.RecordedAt,
			Latitude:         body.Latitude,
			Longitude:        body.Longitude,
			AccuracyM:        body.AccuracyM,
			SpeedMPS:         body.SpeedMPS,
			SpeedAccuracyMPS: body.SpeedAccuracyMPS,
			BatteryPct:       body.BatteryPct,
			IsCharging:       body.IsCharging,
		})
		if err != nil {
			writeLocationError(w, req, err)
			return
		}
		accepted = true
		writeJSON(w, http.StatusAccepted, receipt)
	})

	r.Get(apiBase+"/locations/me/latest", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		latest, err := locationService.LatestForOwner(req.Context(), principal.UserID)
		if err != nil {
			writeLocationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, latest)
	})

	r.Get(apiBase+"/locations/friends/latest", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := locationService.LatestForFriends(req.Context(), principal.UserID)
		if err != nil {
			writeLocationError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	if historyService, ok := locationService.(LocationHistoryService); ok {
		registerLocationHistoryRoutes(r, apiBase, authService, historyService)
	}
}

func writeLocationError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, location.ErrInvalidInput), errors.Is(err, location.ErrUnreasonableJump):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid location")
	case errors.Is(err, location.ErrDeviceNotAvailable):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, location.ErrRateLimited):
		w.Header().Set("Retry-After", "1")
		writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Try again later")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}

func registerAdminAuthRoutes(r *chi.Mux, apiBase, instanceID, consoleOrigin string, service AdminAuthService, elevation AdminElevationService) {
	r.Post(apiBase+"/admin/auth/login", func(w http.ResponseWriter, req *http.Request) {
		if !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		var body loginRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		challenge, err := service.BeginAdminLogin(req.Context(), body.Username, body.Password)
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			clearAuthCookie(w, adminMFAChallengeCookie)
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
		case errors.Is(err, auth.ErrRateLimited):
			clearAuthCookie(w, adminMFAChallengeCookie)
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
		case err != nil:
			clearAuthCookie(w, adminMFAChallengeCookie)
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			setAuthCookie(w, adminMFAChallengeCookie, challenge.Token, challenge.ExpiresAt, true)
			writeJSON(w, http.StatusOK, map[string]bool{"mfa_required": true})
		}
	})

	r.Post(apiBase+"/admin/auth/mfa/verify", func(w http.ResponseWriter, req *http.Request) {
		if !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		challengeCookie, err := req.Cookie(adminMFAChallengeCookie)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
			return
		}
		var body struct {
			Code string `json:"code"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		session, err := service.CompleteAdminLogin(req.Context(), challengeCookie.Value, body.Code)
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			clearAuthCookie(w, adminMFAChallengeCookie)
			setAuthCookie(w, adminSessionCookie, session.Token, session.ExpiresAt, true)
			setAuthCookie(w, adminCSRFCookie, session.CSRFToken, session.ExpiresAt, false)
			w.WriteHeader(http.StatusNoContent)
		}
	})

	r.Post(apiBase+"/admin/auth/logout", func(w http.ResponseWriter, req *http.Request) {
		if !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		sessionCookie, err := req.Cookie(adminSessionCookie)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		csrfCookie, err := req.Cookie(adminCSRFCookie)
		if err != nil || !csrfTokensMatch(csrfCookie.Value, req.Header.Get("X-CSRF-Token")) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		principal, err := service.AuthenticateAdminSession(req.Context(), sessionCookie.Value)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		if err = service.LogoutAdminSession(req.Context(), principal, csrfCookie.Value); err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		clearAuthCookie(w, adminMFAChallengeCookie)
		clearAuthCookie(w, adminSessionCookie)
		clearAuthCookie(w, adminCSRFCookie)
		w.WriteHeader(http.StatusNoContent)
	})

	r.Get(apiBase+"/admin/access/me", func(w http.ResponseWriter, req *http.Request) {
		if token, ok := bearerToken(req); ok {
			if elevation == nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			principal, err := elevation.AuthenticateAdminElevation(req.Context(), token)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			info, err := elevation.AdminAccessForElevation(req.Context(), principal, instanceID)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			writeJSON(w, http.StatusOK, info)
			return
		}
		sessionCookie, err := req.Cookie(adminSessionCookie)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		principal, err := service.AuthenticateAdminSession(req.Context(), sessionCookie.Value)
		if err != nil {
			clearAuthCookie(w, adminSessionCookie)
			clearAuthCookie(w, adminCSRFCookie)
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		info, err := service.AdminAccess(req.Context(), principal, instanceID)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		writeJSON(w, http.StatusOK, info)
	})
}

func registerAdminElevationRoutes(r *chi.Mux, apiBase, instanceID string, authService AuthService, elevation AdminElevationService) {
	r.Post(apiBase+"/admin/access/step-up", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			Password string `json:"password"`
			MFACode  string `json:"mfa_code"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		result, err := elevation.StepUpAdmin(req.Context(), principal, body.Password, body.MFACode, instanceID)
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
		case errors.Is(err, auth.ErrForbidden):
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
		case errors.Is(err, auth.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
		case errors.Is(err, auth.ErrUnauthenticated):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			writeJSON(w, http.StatusOK, map[string]any{
				"elevation_token": result.Token,
				"token_type":      "Bearer",
				"expires_at":      result.ExpiresAt,
			})
		}
	})
}

func registerAdminMutationRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	mutationService AdminMutationService,
) {
	r.Put(apiBase+"/admin/users/{id}/role", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminRolesManage,
		)
		if !ok {
			return
		}
		var body struct {
			Role   string `json:"role"`
			Reason string `json:"reason"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		_, err := mutationService.ChangeAdminUserRole(
			req.Context(), principal, chi.URLParam(req, "id"),
			body.Role, body.Reason, w.Header().Get("X-Request-ID"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Post(apiBase+"/admin/owner/transfer", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminRolesManage,
		)
		if !ok {
			return
		}
		var body struct {
			TargetUserID   string `json:"target_user_id"`
			Confirmation   string `json:"confirmation"`
			Reason         string `json:"reason"`
			TargetPassword string `json:"target_password"`
			TargetMFACode  string `json:"target_mfa_code"`
		}
		if !decodeRequest(w, req, &body) || body.Confirmation != "TRANSFER_OWNER" {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		_, err := mutationService.TransferAdminOwner(
			req.Context(), principal, body.TargetUserID,
			body.TargetPassword, body.TargetMFACode, body.Reason,
			w.Header().Get("X-Request-ID"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerAdminUserRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	userService AdminUserManagementService,
) {
	r.Get(apiBase+"/admin/users", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminUserStatusManage,
		)
		if !ok {
			return
		}
		limit := 50
		if rawLimit := req.URL.Query().Get("limit"); rawLimit != "" {
			parsedLimit, err := strconv.Atoi(rawLimit)
			if err != nil || parsedLimit < 1 || parsedLimit > 100 {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			limit = parsedLimit
		}
		page, err := userService.ListAdminUsers(
			req.Context(), principal, limit, req.URL.Query().Get("cursor"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		writeJSON(w, http.StatusOK, page)
	})

	for _, route := range []struct {
		path   string
		status string
	}{
		{path: "/suspend", status: "suspended"},
		{path: "/reactivate", status: "active"},
	} {
		r.Post(apiBase+"/admin/users/{id}"+route.path, func(w http.ResponseWriter, req *http.Request) {
			principal, ok := authenticateAdminMutation(
				w, req, instanceID, consoleOrigin, adminService, elevationService,
				auth.CapabilityAdminUserStatusManage,
			)
			if !ok {
				return
			}
			var body struct {
				Reason string `json:"reason"`
			}
			if !decodeRequest(w, req, &body) {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			err := userService.ChangeAdminUserStatus(
				req.Context(), principal, chi.URLParam(req, "id"), route.status,
				body.Reason, w.Header().Get("X-Request-ID"),
			)
			if err = writeAdminMutationError(w, req, err); err != nil {
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
}

func registerAdminPasswordResetRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	resetService AdminPasswordResetService,
) {
	path := apiBase + "/admin/users/{id}/password-reset-codes"
	r.Post(path, func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminUsersPasswordReset,
		)
		if !ok {
			return
		}
		var body struct {
			Reason string `json:"reason"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		code, err := resetService.IssuePasswordResetCode(
			req.Context(), principal, chi.URLParam(req, "id"), body.Reason, w.Header().Get("X-Request-ID"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		// The code is shown once; it must never be cached.
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusCreated, code)
	})
	r.Delete(path, func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminUsersPasswordReset,
		)
		if !ok {
			return
		}
		err := resetService.RevokePasswordResetCode(
			req.Context(), principal, chi.URLParam(req, "id"), w.Header().Get("X-Request-ID"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerAdminAuditRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	auditService AdminAuditService,
) {
	r.Get(apiBase+"/admin/audit-events", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminAuditRead,
		)
		if !ok {
			return
		}
		limit := 50
		if rawLimit := req.URL.Query().Get("limit"); rawLimit != "" {
			parsedLimit, err := strconv.Atoi(rawLimit)
			if err != nil || parsedLimit < 1 || parsedLimit > 100 {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			limit = parsedLimit
		}
		page, err := auditService.ListAdminAuditEvents(
			req.Context(), principal, limit, req.URL.Query().Get("cursor"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func registerAdminDeviceRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	deviceService AdminDeviceManagementService,
) {
	r.Get(apiBase+"/admin/devices", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminDevicesRead,
		)
		if !ok {
			return
		}
		limit := 50
		if rawLimit := req.URL.Query().Get("limit"); rawLimit != "" {
			parsedLimit, err := strconv.Atoi(rawLimit)
			if err != nil || parsedLimit < 1 || parsedLimit > 100 {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			limit = parsedLimit
		}
		page, err := deviceService.ListAdminDevices(
			req.Context(), principal, limit, req.URL.Query().Get("cursor"),
		)
		if err = writeAdminMutationError(w, req, err); err != nil {
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func registerAdminServicesRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	servicesService AdminServicesService,
) {
	r.Get(apiBase+"/admin/services", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminServicesRead,
		); !ok {
			return
		}
		writeJSON(w, http.StatusOK, servicesService.Snapshot(req.Context()))
	})
}

func registerAdminBackupsRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	backupsService AdminBackupsService,
) {
	r.Get(apiBase+"/admin/backups", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminBackupsRead,
		); !ok {
			return
		}
		writeJSON(w, http.StatusOK, backupsService.Snapshot(req.Context()))
	})
}

func registerAdminNotificationsRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	notificationsService AdminNotificationsService,
) {
	r.Get(apiBase+"/admin/notifications", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminNotificationsRead,
		); !ok {
			return
		}
		writeJSON(w, http.StatusOK, notificationsService.Snapshot(req.Context()))
	})
}

func registerAdminLogsRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	logsService AdminLogsService,
) {
	r.Get(apiBase+"/admin/logs", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminLogsRead,
		); !ok {
			return
		}
		limit := 50
		if rawLimit := req.URL.Query().Get("limit"); rawLimit != "" {
			parsedLimit, err := strconv.Atoi(rawLimit)
			if err != nil || parsedLimit < 1 || parsedLimit > 100 {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			limit = parsedLimit
		}
		page, err := logsService.List(req.Context(), limit, req.URL.Query().Get("cursor"))
		switch {
		case errors.Is(err, admin.ErrInvalidAdminLogsQuery):
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Request failed")
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

func registerAdminSettingsRoutes(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	settingsService AdminSettingsService,
) {
	r.Get(apiBase+"/admin/settings", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := authenticateAdminCapability(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminSettingsRead,
		); !ok {
			return
		}
		snapshot := settingsService.AdminSettingsSnapshot()
		if provider, ok := settingsService.(RegistrationModeProvider); ok {
			if mode := provider.RegistrationMode(req.Context()); mode != "" {
				snapshot.RegistrationMode = mode
			}
		}
		writeJSON(w, http.StatusOK, snapshot)
	})

	r.Patch(apiBase+"/admin/settings", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateAdminMutation(
			w, req, instanceID, consoleOrigin, adminService, elevationService,
			auth.CapabilityAdminSettingsRead,
		)
		if !ok {
			return
		}
		info, err := currentAdminAccess(req.Context(), instanceID, adminService, elevationService, principal)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		requiredCapability := auth.CapabilityAdminSettingsWrite
		if info.Role == auth.RoleAdmin {
			requiredCapability = auth.CapabilityAdminSettingsLimited
		}
		if !auth.HasCapability(info.Role, requiredCapability) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
			return
		}
		var body adminSettingsPatch
		if !decodeRequest(w, req, &body) ||
			!body.valid() {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		// Current settings are sourced from deployment configuration. Never
		// accept a write that would be persisted but have no runtime effect.
		writeError(w, req, http.StatusConflict, "REDEPLOY_REQUIRED", "Update deployment configuration and redeploy")
	})
}

type adminSettingsPatch struct {
	RegistrationMode        *string `json:"registration_mode"`
	HistoryRetentionMaxDays *int    `json:"history_retention_max_days"`
	MapStyleURL             *string `json:"map_style_url"`
}

func (patch adminSettingsPatch) valid() bool {
	if patch.RegistrationMode == nil &&
		patch.HistoryRetentionMaxDays == nil &&
		patch.MapStyleURL == nil {
		return false
	}
	if patch.RegistrationMode != nil &&
		*patch.RegistrationMode != auth.RegistrationInviteOnly &&
		*patch.RegistrationMode != auth.RegistrationOpen &&
		*patch.RegistrationMode != auth.RegistrationDisabled {
		return false
	}
	if patch.HistoryRetentionMaxDays != nil &&
		(*patch.HistoryRetentionMaxDays < 1 || *patch.HistoryRetentionMaxDays > 90) {
		return false
	}
	return patch.MapStyleURL == nil || config.ValidMapStyleURL(*patch.MapStyleURL)
}

func currentAdminAccess(
	ctx context.Context,
	instanceID string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	principal auth.AdminMutationPrincipal,
) (auth.AdminAccessInfo, error) {
	if principal.ElevationID != "" {
		if elevationService == nil {
			return auth.AdminAccessInfo{}, auth.ErrUnauthenticated
		}
		return elevationService.AdminAccessForElevation(ctx, auth.ElevationPrincipal{
			ElevationID: principal.ElevationID,
			SessionID:   principal.SessionID,
			UserID:      principal.UserID,
			InstanceID:  principal.InstanceID,
		}, instanceID)
	}
	return adminService.AdminAccess(ctx, auth.AdminSessionPrincipal{
		SessionID: principal.SessionID,
		UserID:    principal.UserID,
	}, instanceID)
}

func registerAdminOverviewRoute(
	r *chi.Mux,
	apiBase, instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	overviewService AdminOverviewService,
) {
	r.Get(apiBase+"/admin/overview", func(w http.ResponseWriter, req *http.Request) {
		if origin := req.Header.Get("Origin"); origin != "" &&
			!consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return
		}
		if authorization := req.Header.Get("Authorization"); authorization != "" {
			token, ok := bearerToken(req)
			if !ok || elevationService == nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			principal, err := elevationService.AuthenticateAdminElevation(req.Context(), token)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			info, err := elevationService.AdminAccessForElevation(req.Context(), principal, instanceID)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			if !auth.HasCapability(info.Role, auth.CapabilityAdminOverviewRead) {
				writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
				return
			}
		} else {
			sessionCookie, err := req.Cookie(adminSessionCookie)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			principal, err := adminService.AuthenticateAdminSession(req.Context(), sessionCookie.Value)
			if err != nil {
				clearAuthCookie(w, adminSessionCookie)
				clearAuthCookie(w, adminCSRFCookie)
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			info, err := adminService.AdminAccess(req.Context(), principal, instanceID)
			if err != nil {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			if !auth.HasCapability(info.Role, auth.CapabilityAdminOverviewRead) {
				writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
				return
			}
		}
		overview, err := overviewService.Overview(req.Context())
		if err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		writeJSON(w, http.StatusOK, overview)
	})
}

func authenticateAdminMutation(
	w http.ResponseWriter,
	req *http.Request,
	instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	requiredCapability auth.Capability,
) (auth.AdminMutationPrincipal, bool) {
	authorization := req.Header.Get("Authorization")
	if authorization != "" {
		token, ok := bearerToken(req)
		if !ok || elevationService == nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		if req.Header.Get("Origin") != "" && !consoleOriginAllowed(req, consoleOrigin) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
			return auth.AdminMutationPrincipal{}, false
		}
		elevation, err := elevationService.AuthenticateAdminElevation(req.Context(), token)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		info, err := elevationService.AdminAccessForElevation(req.Context(), elevation, instanceID)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		if !auth.HasCapability(info.Role, requiredCapability) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
			return auth.AdminMutationPrincipal{}, false
		}
		return auth.AdminMutationPrincipal{
			SessionID: elevation.SessionID, UserID: elevation.UserID,
			ElevationID: elevation.ElevationID, InstanceID: elevation.InstanceID,
		}, true
	}

	if !consoleOriginAllowed(req, consoleOrigin) {
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
		return auth.AdminMutationPrincipal{}, false
	}
	sessionCookie, err := req.Cookie(adminSessionCookie)
	if err != nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	csrfCookie, err := req.Cookie(adminCSRFCookie)
	if err != nil || !csrfTokensMatch(csrfCookie.Value, req.Header.Get("X-CSRF-Token")) {
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
		return auth.AdminMutationPrincipal{}, false
	}
	principal, err := adminService.AuthenticateAdminSession(req.Context(), sessionCookie.Value)
	if err != nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	info, err := adminService.AdminAccess(req.Context(), principal, instanceID)
	if err != nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	if !auth.HasCapability(info.Role, requiredCapability) {
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
		return auth.AdminMutationPrincipal{}, false
	}
	return auth.AdminMutationPrincipal{
		SessionID: principal.SessionID, UserID: principal.UserID, InstanceID: instanceID,
	}, true
}

func authenticateAdminCapability(
	w http.ResponseWriter,
	req *http.Request,
	instanceID, consoleOrigin string,
	adminService AdminAuthService,
	elevationService AdminElevationService,
	requiredCapability auth.Capability,
) (auth.AdminMutationPrincipal, bool) {
	if origin := req.Header.Get("Origin"); origin != "" && !consoleOriginAllowed(req, consoleOrigin) {
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Request not allowed")
		return auth.AdminMutationPrincipal{}, false
	}
	if authorization := req.Header.Get("Authorization"); authorization != "" {
		token, ok := bearerToken(req)
		if !ok || elevationService == nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		principal, err := elevationService.AuthenticateAdminElevation(req.Context(), token)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		info, err := elevationService.AdminAccessForElevation(req.Context(), principal, instanceID)
		if err != nil {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return auth.AdminMutationPrincipal{}, false
		}
		if !auth.HasCapability(info.Role, requiredCapability) {
			writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
			return auth.AdminMutationPrincipal{}, false
		}
		return auth.AdminMutationPrincipal{
			SessionID: principal.SessionID, UserID: principal.UserID,
			ElevationID: principal.ElevationID, InstanceID: principal.InstanceID,
		}, true
	}

	sessionCookie, err := req.Cookie(adminSessionCookie)
	if err != nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	principal, err := adminService.AuthenticateAdminSession(req.Context(), sessionCookie.Value)
	if err != nil {
		clearAuthCookie(w, adminSessionCookie)
		clearAuthCookie(w, adminCSRFCookie)
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	info, err := adminService.AdminAccess(req.Context(), principal, instanceID)
	if err != nil {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.AdminMutationPrincipal{}, false
	}
	if !auth.HasCapability(info.Role, requiredCapability) {
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
		return auth.AdminMutationPrincipal{}, false
	}
	return auth.AdminMutationPrincipal{
		SessionID: principal.SessionID, UserID: principal.UserID, InstanceID: instanceID,
	}, true
}

func writeAdminMutationError(w http.ResponseWriter, req *http.Request, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, auth.ErrConflict):
		writeError(w, req, http.StatusConflict, "CONFLICT", "Request conflicts with current state")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
	return err
}

func registerSocialRoutes(r *chi.Mux, apiBase string, authService AuthService, socialService SocialService) {
	r.Get(apiBase+"/friends", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := socialService.ListFriends(req.Context(), principal.UserID)
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Post(apiBase+"/friends/invitations", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			AddresseeID string `json:"addressee_id"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		friendship, err := socialService.Invite(req.Context(), principal.UserID, body.AddresseeID)
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusCreated, friendship)
	})

	r.Post(apiBase+"/friends/invitations/{friendshipID}/accept", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		friendship, err := socialService.AcceptInvitation(req.Context(), principal.UserID, chi.URLParam(req, "friendshipID"))
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, friendship)
	})

	r.Post(apiBase+"/friends/invitations/{friendshipID}/decline", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		friendship, err := socialService.DeclineInvitation(req.Context(), principal.UserID, chi.URLParam(req, "friendshipID"))
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, friendship)
	})

	r.Post(apiBase+"/friends/{friendshipID}/block", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		friendship, err := socialService.BlockFriend(req.Context(), principal.UserID, chi.URLParam(req, "friendshipID"))
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, friendship)
	})

	r.Delete(apiBase+"/friends/{friendshipID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := socialService.RemoveFriend(req.Context(), principal.UserID, chi.URLParam(req, "friendshipID")); err != nil {
			writeSocialError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	r.Get(apiBase+"/sharing/grants", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		grants, err := socialService.ListGrants(req.Context(), principal.UserID)
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": grants})
	})

	r.Put(apiBase+"/sharing/grants/{viewerID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			CanViewLatest      bool `json:"can_view_latest"`
			CanViewBattery     bool `json:"can_view_battery"`
			CanViewHistory     bool `json:"can_view_history"`
			CanReceiveGeofence bool `json:"can_receive_geofence"`
			CanViewPlace       bool `json:"can_view_place"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		grant, err := socialService.PutGrant(req.Context(), principal.UserID, chi.URLParam(req, "viewerID"), social.GrantInput{
			CanViewLatest:      body.CanViewLatest,
			CanViewBattery:     body.CanViewBattery,
			CanViewHistory:     body.CanViewHistory,
			CanReceiveGeofence: body.CanReceiveGeofence,
			CanViewPlace:       body.CanViewPlace,
		})
		if err != nil {
			writeSocialError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, grant)
	})

	if resumer, ok := socialService.(SocialGrantResumer); ok {
		r.Post(apiBase+"/sharing/grants/{viewerID}/resume", func(w http.ResponseWriter, req *http.Request) {
			principal, ok := authenticateBearer(w, req, authService)
			if !ok {
				return
			}
			if req.ContentLength > 0 {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			grant, err := resumer.ResumeGrant(req.Context(), principal.UserID, chi.URLParam(req, "viewerID"))
			if err != nil {
				writeSocialError(w, req, err)
				return
			}
			writeJSON(w, http.StatusOK, grant)
		})
	}

	r.Delete(apiBase+"/sharing/grants/{viewerID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := socialService.RevokeGrant(req.Context(), principal.UserID, chi.URLParam(req, "viewerID")); err != nil {
			writeSocialError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func registerDeviceRoutes(r *chi.Mux, apiBase string, authService AuthService, deviceService DeviceService) {
	r.Get(apiBase+"/devices", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		items, err := deviceService.List(req.Context(), principal)
		if err != nil {
			writeDeviceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})

	r.Post(apiBase+"/devices", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			DeviceID   string `json:"device_id"`
			Name       string `json:"name"`
			Platform   string `json:"platform"`
			AppVersion string `json:"app_version"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		registered, err := deviceService.Register(req.Context(), principal, device.RegisterInput{
			ID:         body.DeviceID,
			Name:       body.Name,
			Platform:   body.Platform,
			AppVersion: body.AppVersion,
		})
		if err != nil {
			writeDeviceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusCreated, registered)
	})

	r.Patch(apiBase+"/devices/{deviceID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		var body struct {
			IsPrimary     *bool `json:"is_primary"`
			BatteryShared *bool `json:"battery_shared"`
		}
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		if body.IsPrimary == nil && body.BatteryShared == nil {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		updated, err := deviceService.Update(req.Context(), principal, chi.URLParam(req, "deviceID"), device.UpdateInput{
			IsPrimary:     body.IsPrimary,
			BatteryShared: body.BatteryShared,
		})
		if err != nil {
			writeDeviceError(w, req, err)
			return
		}
		writeJSON(w, http.StatusOK, updated)
	})

	r.Delete(apiBase+"/devices/{deviceID}", func(w http.ResponseWriter, req *http.Request) {
		principal, ok := authenticateBearer(w, req, authService)
		if !ok {
			return
		}
		if err := deviceService.Revoke(req.Context(), principal, chi.URLParam(req, "deviceID")); err != nil {
			writeDeviceError(w, req, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func writeDeviceError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, device.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, auth.ErrUnauthenticated):
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	case errors.Is(err, device.ErrNotFound):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, device.ErrForbidden):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, device.ErrConflict):
		writeError(w, req, http.StatusConflict, "CONFLICT", "Request conflicts with current state")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}

func authenticateBearer(w http.ResponseWriter, req *http.Request, authService AuthService) (auth.Principal, bool) {
	token, ok := bearerToken(req)
	if !ok {
		writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		return auth.Principal{}, false
	}
	principal, err := authService.Authenticate(req.Context(), token)
	if err != nil {
		if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
			writeAuthenticationError(w, req, err)
			return auth.Principal{}, false
		}
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return auth.Principal{}, false
	}
	return principal, true
}

func writeSocialError(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case writeCooldownError(w, req, err):
	case errors.Is(err, social.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, social.ErrNotFound):
		writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
	case errors.Is(err, social.ErrForbidden):
		writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Not allowed")
	case errors.Is(err, social.ErrConflict):
		writeError(w, req, http.StatusConflict, "CONFLICT", "Request conflicts with current state")
	default:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	}
}

func consoleOriginAllowed(req *http.Request, configuredOrigin string) bool {
	origin := req.Header.Get("Origin")
	if origin == "" || configuredOrigin == "" || len(origin) != len(configuredOrigin) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(origin), []byte(configuredOrigin)) == 1
}

func csrfTokensMatch(cookieToken, headerToken string) bool {
	if cookieToken == "" || headerToken == "" || len(cookieToken) != len(headerToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) == 1
}

func setAuthCookie(w http.ResponseWriter, name, value string, expiresAt time.Time, httpOnly bool) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: httpOnly,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearAuthCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(1, 0).UTC(),
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: name != adminCSRFCookie,
		SameSite: http.SameSiteStrictMode,
	})
}

type registerRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	InviteCode  string `json:"invite_code"`
}

// loginRequest.Username also accepts a legacy email for one release (ADR 0030).
type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type changeUsernameRequest struct {
	Username        string `json:"username"`
	CurrentPassword string `json:"current_password"`
}

type regenerateRecoveryCodesRequest struct {
	CurrentPassword string `json:"current_password"`
}

type recoverRequest struct {
	Username     string `json:"username"`
	RecoveryCode string `json:"recovery_code"`
	NewPassword  string `json:"new_password"`
}

type passwordResetRequest struct {
	Username    string `json:"username"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

// PasswordResetService is optional so test fakes of AuthService need not
// implement it (ADR 0030 §3).
type PasswordResetService interface {
	ResetPasswordWithAdminCode(context.Context, string, string, string, string) error
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

type registeredUserResponse struct {
	auth.User
	// RecoveryCodes are shown once (ADR 0030 §2); omitted if issuing failed,
	// in which case the user regenerates them after login.
	RecoveryCodes []string `json:"recovery_codes,omitempty"`
}

// RecoveryService is optional so test fakes of AuthService need not implement it.
type RecoveryService interface {
	IssueInitialRecoveryCodes(context.Context, string) ([]string, error)
	RegenerateRecoveryCodes(context.Context, auth.Principal, string, string) ([]string, error)
	RecoverWithCode(context.Context, string, string, string, string) error
}

// UsernameService is optional so test fakes of AuthService need not implement it.
type UsernameService interface {
	ChangeUsername(context.Context, auth.Principal, string, string) (auth.UserProfile, error)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type startDeviceLinkRequest struct {
	DeviceName string `json:"device_name"`
}

type approveDeviceLinkRequest struct {
	Code string `json:"code"`
}

type claimDeviceLinkRequest struct {
	ClaimToken string `json:"claim_token"`
}

// DeviceLinkService is optional so test fakes of AuthService need not
// implement it (ADR 0030 §6).
type DeviceLinkService interface {
	StartDeviceLink(context.Context, string) (auth.DeviceLinkStart, error)
	ApproveDeviceLink(context.Context, auth.Principal, string, string) (auth.DeviceLinkApproval, error)
	ClaimDeviceLink(context.Context, string) (auth.TokenPair, error)
}

func registerAuthRoutes(r *chi.Mux, apiBase string, service AuthService) {
	r.Get(apiBase+"/me", func(w http.ResponseWriter, req *http.Request) {
		token, ok := bearerToken(req)
		if !ok {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		principal, err := service.Authenticate(req.Context(), token)
		if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
			writeAuthenticationError(w, req, err)
			return
		}
		if err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		user, err := service.Profile(req.Context(), principal)
		if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
			writeAuthenticationError(w, req, err)
			return
		}
		if err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		writeJSON(w, http.StatusOK, user)
	})

	if usernames, ok := service.(UsernameService); ok {
		r.Put(apiBase+"/me/username", func(w http.ResponseWriter, req *http.Request) {
			token, ok := bearerToken(req)
			if !ok {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			principal, err := service.Authenticate(req.Context(), token)
			if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
				writeAuthenticationError(w, req, err)
				return
			}
			if err != nil {
				writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
				return
			}
			var body changeUsernameRequest
			if !decodeRequest(w, req, &body) {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			profile, err := usernames.ChangeUsername(req.Context(), principal, body.CurrentPassword, body.Username)
			switch {
			case writeCooldownError(w, req, err):
			case errors.Is(err, auth.ErrUnauthenticated):
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			case errors.Is(err, auth.ErrInvalidInput):
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid username")
			case errors.Is(err, auth.ErrInvalidCredentials):
				writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Current password is incorrect")
			case errors.Is(err, auth.ErrUsernameUnavailable):
				writeError(w, req, http.StatusConflict, "USERNAME_UNAVAILABLE", "Username is not available")
			case errors.Is(err, auth.ErrUsernameChangeTooSoon):
				writeError(w, req, http.StatusConflict, "USERNAME_CHANGE_TOO_SOON", "Username was changed recently")
			case errors.Is(err, auth.ErrRateLimited):
				writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
			case errors.Is(err, auth.ErrNotFound):
				writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
			case err != nil:
				writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			default:
				writeJSON(w, http.StatusOK, profile)
			}
		})
	}

	r.Post(apiBase+"/auth/register", func(w http.ResponseWriter, req *http.Request) {
		var body registerRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		user, err := service.Register(req.Context(), body.Username, body.Password, body.DisplayName, body.InviteCode)
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid registration details")
		case errors.Is(err, auth.ErrRegistrationDenied):
			writeError(w, req, http.StatusForbidden, "REGISTRATION_UNAVAILABLE", "Registration is not available")
		case errors.Is(err, auth.ErrUsernameUnavailable):
			writeError(w, req, http.StatusConflict, "USERNAME_UNAVAILABLE", "Username is not available")
		case errors.Is(err, auth.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many registration attempts")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			response := registeredUserResponse{User: user}
			if recovery, ok := service.(RecoveryService); ok {
				if codes, issueErr := recovery.IssueInitialRecoveryCodes(req.Context(), user.ID); issueErr == nil {
					response.RecoveryCodes = codes
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusCreated, response)
		}
	})

	if recovery, ok := service.(RecoveryService); ok {
		r.Post(apiBase+"/me/recovery-codes", func(w http.ResponseWriter, req *http.Request) {
			token, ok := bearerToken(req)
			if !ok {
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
				return
			}
			principal, err := service.Authenticate(req.Context(), token)
			if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
				writeAuthenticationError(w, req, err)
				return
			}
			if err != nil {
				writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
				return
			}
			var body regenerateRecoveryCodesRequest
			if !decodeRequest(w, req, &body) {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			codes, err := recovery.RegenerateRecoveryCodes(
				req.Context(), principal, body.CurrentPassword, w.Header().Get("X-Request-ID"),
			)
			switch {
			case writeCooldownError(w, req, err):
			case errors.Is(err, auth.ErrUnauthenticated):
				writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			case errors.Is(err, auth.ErrInvalidInput):
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			case errors.Is(err, auth.ErrInvalidCredentials):
				writeError(w, req, http.StatusForbidden, "FORBIDDEN", "Current password is incorrect")
			case errors.Is(err, auth.ErrRateLimited):
				writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
			case errors.Is(err, auth.ErrNotFound):
				writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
			case err != nil:
				writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			default:
				w.Header().Set("Cache-Control", "no-store")
				writeJSON(w, http.StatusCreated, recoveryCodesResponse{RecoveryCodes: codes})
			}
		})

		r.Post(apiBase+"/auth/recover", func(w http.ResponseWriter, req *http.Request) {
			var body recoverRequest
			if !decodeRequest(w, req, &body) {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			err := recovery.RecoverWithCode(
				req.Context(), body.Username, body.RecoveryCode, body.NewPassword, w.Header().Get("X-Request-ID"),
			)
			writeRecoveryResult(w, req, err)
		})
	}

	if reset, ok := service.(PasswordResetService); ok {
		r.Post(apiBase+"/auth/password-reset", func(w http.ResponseWriter, req *http.Request) {
			var body passwordResetRequest
			if !decodeRequest(w, req, &body) {
				writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
				return
			}
			err := reset.ResetPasswordWithAdminCode(
				req.Context(), body.Username, body.Code, body.NewPassword, w.Header().Get("X-Request-ID"),
			)
			writeRecoveryResult(w, req, err)
		})
	}

	if links, ok := service.(DeviceLinkService); ok {
		registerDeviceLinkRoutes(r, apiBase, service, links)
	}

	r.Post(apiBase+"/auth/login", func(w http.ResponseWriter, req *http.Request) {
		var body loginRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		pair, err := service.Login(req.Context(), body.Username, body.Password)
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
		case errors.Is(err, auth.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			writeJSON(w, http.StatusOK, pair)
		}
	})

	r.Post(apiBase+"/auth/refresh", func(w http.ResponseWriter, req *http.Request) {
		var body refreshRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		pair, err := service.Refresh(req.Context(), body.RefreshToken)
		switch {
		case errors.Is(err, auth.ErrSessionRevoked):
			writeAuthenticationError(w, req, err)
		case errors.Is(err, auth.ErrUnauthenticated):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid credentials")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			writeJSON(w, http.StatusOK, pair)
		}
	})

	r.Post(apiBase+"/auth/logout", func(w http.ResponseWriter, req *http.Request) {
		token, ok := bearerToken(req)
		if !ok {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		principal, err := service.Authenticate(req.Context(), token)
		if err != nil {
			if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
				writeAuthenticationError(w, req, err)
				return
			}
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		if err = service.Logout(req.Context(), principal); err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func decodeRequest(w http.ResponseWriter, req *http.Request, destination any) bool {
	req.Body = http.MaxBytesReader(w, req.Body, 8<<10)
	decoder := json.NewDecoder(req.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return false
	}
	var trailing any
	return errors.Is(decoder.Decode(&trailing), io.EOF)
}

func bearerToken(req *http.Request) (string, bool) {
	value := req.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return "", false
	}
	token := strings.TrimPrefix(value, "Bearer ")
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

func writeError(w http.ResponseWriter, req *http.Request, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{
		"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID"),
	}})
}

// writeErrorDetails is writeError with extra machine-readable fields in the
// error object. Callers pass only fixed, non-sensitive values.
func writeErrorDetails(w http.ResponseWriter, req *http.Request, status int, code, message string, details map[string]any) {
	body := map[string]any{"code": code, "message": message, "request_id": w.Header().Get("X-Request-ID")}
	for key, value := range details {
		body[key] = value
	}
	writeJSON(w, status, map[string]any{"error": body})
}

// writeAuthenticationError writes 401. A session revoked by a password reset
// (ADR 0030 §5) gets SESSION_REVOKED with its reason and time so the App can
// tell the user; every other failure stays the generic UNAUTHORIZED.
func writeAuthenticationError(w http.ResponseWriter, req *http.Request, err error) {
	var revoked *auth.SessionRevokedError
	if errors.As(err, &revoked) {
		writeErrorDetails(w, req, http.StatusUnauthorized, "SESSION_REVOKED", "Session was revoked", map[string]any{
			"reason":     revoked.Reason,
			"revoked_at": revoked.RevokedAt.UTC().Format(time.RFC3339),
		})
		return
	}
	writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
}

// writeCooldownError writes 403 ACCOUNT_RECOVERY_COOLDOWN with retry_after
// (seconds) and a Retry-After header, and reports whether it did.
func writeCooldownError(w http.ResponseWriter, req *http.Request, err error) bool {
	var cooldown *recoveryguard.CooldownError
	if !errors.As(err, &cooldown) {
		return false
	}
	w.Header().Set("Retry-After", strconv.FormatInt(cooldown.RetryAfter, 10))
	writeErrorDetails(w, req, http.StatusForbidden, "ACCOUNT_RECOVERY_COOLDOWN",
		"Not available shortly after a password reset", map[string]any{"retry_after": cooldown.RetryAfter})
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeRecoveryResult maps both unauthenticated recovery paths (recovery code
// and administrator-issued code) to the same responses, so neither reveals
// whether a username, code or account state exists.
func writeRecoveryResult(w http.ResponseWriter, req *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidInput):
		writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
	case errors.Is(err, auth.ErrRecoveryFailed):
		writeError(w, req, http.StatusBadRequest, "RECOVERY_FAILED", "Account recovery failed")
	case errors.Is(err, auth.ErrRateLimited):
		writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
	case err != nil:
		writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
	default:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}

// registerDeviceLinkRoutes wires the QR device link (ADR 0030 §6). Start and
// claim are unauthenticated: start is bounded by a server-wide outstanding
// cap, claim needs the 256-bit claim token. Approve needs a Bearer session.
func registerDeviceLinkRoutes(r *chi.Mux, apiBase string, service AuthService, links DeviceLinkService) {
	r.Post(apiBase+"/auth/device-links", func(w http.ResponseWriter, req *http.Request) {
		var body startDeviceLinkRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		started, err := links.StartDeviceLink(req.Context(), body.DeviceName)
		switch {
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid device name")
		case errors.Is(err, auth.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many pending device links")
		case errors.Is(err, auth.ErrNotFound):
			writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusCreated, started)
		}
	})

	r.Post(apiBase+"/auth/device-links/claim", func(w http.ResponseWriter, req *http.Request) {
		var body claimDeviceLinkRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		pair, err := links.ClaimDeviceLink(req.Context(), body.ClaimToken)
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case errors.Is(err, auth.ErrDeviceLinkPending):
			writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
		case errors.Is(err, auth.ErrDeviceLinkFailed):
			writeError(w, req, http.StatusBadRequest, "DEVICE_LINK_FAILED", "Device link failed")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			writeJSON(w, http.StatusOK, pair)
		}
	})

	r.Post(apiBase+"/me/device-links/approve", func(w http.ResponseWriter, req *http.Request) {
		token, ok := bearerToken(req)
		if !ok {
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
			return
		}
		principal, err := service.Authenticate(req.Context(), token)
		if errors.Is(err, auth.ErrUnauthenticated) || errors.Is(err, auth.ErrNotFound) {
			writeAuthenticationError(w, req, err)
			return
		}
		if err != nil {
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}
		var body approveDeviceLinkRequest
		if !decodeRequest(w, req, &body) {
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
			return
		}
		approval, err := links.ApproveDeviceLink(req.Context(), principal, body.Code, w.Header().Get("X-Request-ID"))
		switch {
		case writeCooldownError(w, req, err):
		case errors.Is(err, auth.ErrUnauthenticated):
			writeError(w, req, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
		case errors.Is(err, auth.ErrInvalidInput):
			writeError(w, req, http.StatusBadRequest, "INVALID_INPUT", "Invalid request")
		case errors.Is(err, auth.ErrDeviceLinkFailed):
			writeError(w, req, http.StatusBadRequest, "DEVICE_LINK_FAILED", "Device link failed")
		case errors.Is(err, auth.ErrRateLimited):
			writeError(w, req, http.StatusTooManyRequests, "RATE_LIMITED", "Too many attempts")
		case errors.Is(err, auth.ErrNotFound):
			writeError(w, req, http.StatusNotFound, "NOT_FOUND", "Not found")
		case err != nil:
			writeError(w, req, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		default:
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusOK, approval)
		}
	})
}
