package main

import (
	"context"
	"example.com/orbit/backend/internal/buildinfo"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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
	"example.com/orbit/backend/internal/social"
	"example.com/orbit/backend/internal/storage/postgres"
	httptransport "example.com/orbit/backend/internal/transport/http"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	logStore := admin.NewLogStore(admin.DefaultAdminLogCapacity)
	logger := slog.New(admin.NewSafeLogHandler(slog.NewJSONHandler(os.Stdout, nil), logStore))
	if !run(logger) {
		os.Exit(1)
	}
}

func run(logger *slog.Logger) bool {
	if err := buildinfo.Current().Validate(); err != nil {
		logger.Error("invalid build stamp", "error", err.Error())
		return false
	}
	c, err := config.Load(os.Getenv)
	if err != nil {
		logger.Error("invalid configuration")
		return false
	}
	defer clear(c.MFAEncryptionKey)
	metrics := observability.NewMetrics()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(startup, c.DatabaseURL)
	if err != nil {
		logger.Error("database initialization failed")
		return false
	}
	defer pool.Close()
	store := postgres.Store{Pool: pool}
	if err = store.Migrate(startup, false); err != nil {
		logger.Error("migration failed")
		return false
	}
	serverSettings, err := store.LoadServerSettings(startup)
	if err != nil {
		logger.Error("server settings unavailable")
		return false
	}
	if !config.ValidUnifiedPushPrivateKey(c.UnifiedPushVAPIDPrivate) {
		logger.Error("UnifiedPush private key unavailable")
		return false
	}
	ownerInitialized, err := store.OwnerInitialized(startup)
	if err != nil {
		logger.Error("Owner bootstrap state unavailable")
		return false
	}
	if ownerInitialized && serverSettings.ConsoleOrigin == "" {
		logger.Error("Console origin unavailable")
		return false
	}
	if err = store.ValidateMFAEncryptionKey(startup, c.MFAEncryptionKey); err != nil {
		logger.Error("MFA encryption key unavailable")
		return false
	}
	id, err := store.InstanceID(startup)
	if err != nil {
		logger.Error("instance identity unavailable")
		return false
	}
	authService := auth.NewService(store, auth.ServiceConfig{
		RegistrationMode:          serverSettings.RegistrationMode,
		DynamicRegistrationPolicy: true,
		MapStyleURL:               serverSettings.MapStyleURL,
		HistoryRetentionMaxDays:   serverSettings.HistoryRetentionMaxDays,
		HistoryRetentionEnabled:   true,
		PushProviderConfigured:    true,
		MFAEncryptionKey:          c.MFAEncryptionKey,
	})
	defer authService.Close()
	bootstrapService := bootstrap.NewService(store, c.MFAEncryptionKey, c.BootstrapToken)
	defer bootstrapService.Close()
	runRetentionCleanupOnce(startup, "sessions", 10*time.Second, authService.CleanupExpiredSessions, metrics, logger)
	go runSessionCleanup(ctx, authService, logger, metrics)
	opts, err := redis.ParseURL(c.RedisURL)
	if err != nil {
		logger.Error("invalid redis configuration")
		return false
	}
	cache := redis.NewClient(opts)
	defer cache.Close()
	socialService := social.NewService(store, nil)
	deviceService := device.NewService(store, nil)
	locationService := location.NewServiceWithPolicy(
		store, nil, serverSettings.HistoryRetentionMaxDays, serverSettings.GeofenceCooldownSeconds,
	)
	placeService := place.NewService(store, nil)
	pushAdapter, adapterErr := push.NewWebPushAdapter(store, push.Config{
		Subscriber:      serverSettings.UnifiedPushSubscriber,
		VAPIDPublicKey:  serverSettings.UnifiedPushVAPIDPublicKey,
		VAPIDPrivateKey: c.UnifiedPushVAPIDPrivate,
	}, push.NewDeliveryHTTPClient())
	if adapterErr != nil {
		logger.Error("UnifiedPush runtime unavailable")
		return false
	}
	notificationService := notification.NewService(store, nil, pushAdapter)
	pushWorker := notification.NewPushWorker(
		store,
		pushAdapter,
		notificationService.RecordPushFailure,
		logger,
		nil,
	)
	go pushWorker.Run(ctx)
	pushRegistrationService := push.NewRegistrationService(store, nil)
	invitationService := invitation.NewService(store, nil)
	m5Services := httptransport.M5Services{
		Places:            placeService,
		Notifications:     notificationService,
		PushHealth:        notificationService,
		PushVAPIDPublic:   serverSettings.UnifiedPushVAPIDPublicKey,
		PushSubscriptions: pushRegistrationService,
		Invitations:       invitationService,
	}
	runRetentionCleanupOnce(startup, "location_records", 30*time.Second, locationService.CleanupExpired, metrics, logger)
	go runLocationCleanup(ctx, locationService, logger, metrics)
	runRetentionCleanupOnce(startup, "location_history", 30*time.Second, locationService.CleanupExpiredHistory, metrics, logger)
	go runHistoryCleanup(ctx, locationService, logger, metrics)
	runRetentionCleanupOnce(startup, "user_notifications", 30*time.Second, notificationService.CleanupExpired, metrics, logger)
	go runNotificationCleanup(ctx, notificationService, logger, metrics)
	ticketService := realtime.NewService(store, id, nil)
	broker, err := realtime.NewRedisBroker(cache, id)
	if err != nil {
		logger.Error("realtime broker configuration unavailable")
		return false
	}
	hub := realtime.NewHub(ticketService, locationService, id, nil)
	defer hub.Close()
	adminOverviewService := admin.NewOverviewService(store, hub.ConnectionCount, nil)
	outboxWorker := realtime.NewOutboxWorker(store, broker, id, logger, nil)
	go hub.Run(ctx, broker)
	go outboxWorker.Run(ctx)
	server := &http.Server{
		Addr: c.ListenAddr,
		Handler: httptransport.NewRouterWithRealtimeAndAdminOverviewAndMapStyleAndMetricsAndM5ServicesAndBootstrap(
			c.BasePath, id, serverSettings.ConsoleOrigin, serverSettings.MapStyleURL, pool.Ping,
			func(ctx context.Context) error { return cache.Ping(ctx).Err() },
			logger, socialService, deviceService, locationService, ticketService, hub,
			adminOverviewService, metrics, m5Services, bootstrapService, authService,
		),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	server.RegisterOnShutdown(hub.Close)
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	logger.Info("Orbit Server started")
	select {
	case err = <-done:
		if err != http.ErrServerClosed {
			logger.Error("server stopped unexpectedly")
			return false
		}
	case <-ctx.Done():
		shutdown, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelShutdown()
		if server.Shutdown(shutdown) != nil {
			logger.Error("shutdown failed")
			return false
		}
	}
	return true
}

func runSessionCleanup(ctx context.Context, service *auth.Service, logger *slog.Logger, metrics *observability.Metrics) {
	runRetentionCleanupLoop(ctx, "sessions", 24*time.Hour, 10*time.Second, service.CleanupExpiredSessions, metrics, logger)
}

func runLocationCleanup(ctx context.Context, service *location.Service, logger *slog.Logger, metrics *observability.Metrics) {
	runRetentionCleanupLoop(ctx, "location_records", 15*time.Minute, 30*time.Second, service.CleanupExpired, metrics, logger)
}

func runHistoryCleanup(ctx context.Context, service *location.Service, logger *slog.Logger, metrics *observability.Metrics) {
	runRetentionCleanupLoop(ctx, "location_history", 15*time.Minute, 30*time.Second, service.CleanupExpiredHistory, metrics, logger)
}

func runNotificationCleanup(ctx context.Context, service *notification.Service, logger *slog.Logger, metrics *observability.Metrics) {
	runRetentionCleanupLoop(ctx, "user_notifications", 15*time.Minute, 30*time.Second, service.CleanupExpired, metrics, logger)
}

func runRetentionCleanupOnce(parent context.Context, job string, timeout time.Duration, cleanup func(context.Context) error, metrics *observability.Metrics, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	err := cleanup(ctx)
	cancel()
	recordRetentionCleanup(job, err, metrics, logger)
}

func runRetentionCleanupLoop(ctx context.Context, job string, interval, timeout time.Duration, cleanup func(context.Context) error, metrics *observability.Metrics, logger *slog.Logger) {
	if interval <= 0 || timeout <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// select may choose a ready ticker even when cancellation happened
			// during the preceding cleanup; don't start another cleanup then.
			if ctx.Err() != nil {
				return
			}
			runRetentionCleanupOnce(ctx, job, timeout, cleanup, metrics, logger)
		}
	}
}

func recordRetentionCleanup(job string, err error, metrics *observability.Metrics, logger *slog.Logger) {
	succeeded := err == nil
	if metrics != nil {
		metrics.RecordRetentionCleanup(job, succeeded)
	}
	if succeeded {
		logger.Info("retention cleanup completed", "job", job, "result", "success")
		return
	}
	// Do not log raw database errors; they can contain sensitive connection details.
	logger.Warn("retention cleanup failed", "job", job, "result", "failure")
}
