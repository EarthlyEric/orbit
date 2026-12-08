package dev.orbit.selfhosted.feature.location

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.BatteryManager
import android.os.Build
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.util.Base64
import androidx.core.content.ContextCompat
import dev.orbit.selfhosted.BuildConfig
import dev.orbit.selfhosted.MainActivity
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AndroidInstallationIdProvider
import dev.orbit.selfhosted.core.auth.AndroidKeystoreTokenStore
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.HttpAuthRemote
import dev.orbit.selfhosted.core.location.EncryptedLocationQueueStore
import dev.orbit.selfhosted.core.location.HttpLocationRemote
import dev.orbit.selfhosted.core.location.LocationFix
import dev.orbit.selfhosted.core.location.LocationRepository
import java.util.UUID
import java.security.MessageDigest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

class LocationTrackingService : Service(), LocationListener {
    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val uploadMutex = Mutex()
    private lateinit var locationManager: LocationManager
    private lateinit var locationRepository: LocationRepository
    private lateinit var context: AuthServerContext
    private lateinit var userId: String
    private var batterySharingEnabled = false
    private var foregroundTracking = true
    private var listening = false
    private var activeProvider: String? = null
    private var foreground = false
    private var stopped = false
    private var clearJob: Job? = null
    private var lastAcceptedLocation: AcceptedLocationPoint? = null

    override fun onCreate() {
        super.onCreate()
        locationManager = getSystemService(LocationManager::class.java)
        val installationId = AndroidInstallationIdProvider(applicationContext)
        val authRepository = AuthRepository(
            remote = HttpAuthRemote(),
            tokenStore = AndroidKeystoreTokenStore(applicationContext),
            installationId = installationId,
            appVersion = BuildConfig.VERSION_NAME,
        )
        locationRepository = LocationRepository(
            authRepository = authRepository,
            remote = HttpLocationRemote(),
            queueStore = EncryptedLocationQueueStore(applicationContext),
            installationId = installationId,
        )
        createNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopAndClear()
            return START_NOT_STICKY
        }
        if (intent?.action == ACTION_UPDATE_BATTERY_SHARING) {
            if (listening) {
                batterySharingEnabled = intent.getBooleanExtra(EXTRA_BATTERY_SHARED, false)
            } else {
                stopSelf(startId)
            }
            return START_NOT_STICKY
        }
        if (intent?.action == ACTION_UPDATE_TRACKING_MODE) {
            foregroundTracking = intent.getBooleanExtra(EXTRA_FOREGROUND_TRACKING, false)
            if (listening) restartLocationUpdates()
            return START_NOT_STICKY
        }
        if (stopped || listening) return START_NOT_STICKY

        val instanceId = intent?.getStringExtra(EXTRA_INSTANCE_ID)
        val baseUrl = intent?.getStringExtra(EXTRA_BASE_URL)
        val user = intent?.getStringExtra(EXTRA_USER_ID)
        if (!validStartArguments(instanceId, baseUrl, user)) {
            stopSelf(startId)
            return START_NOT_STICKY
        }
        context = AuthServerContext(
            instanceId = instanceId!!,
            baseUrl = baseUrl!!,
            apiBasePath = API_BASE_PATH,
        )
        userId = user!!
        foregroundTracking = intent.getBooleanExtra(EXTRA_FOREGROUND_TRACKING, true)
        batterySharingEnabled = intent.getBooleanExtra(EXTRA_BATTERY_SHARED, false)
        if (!hasLocationConsent(this, context, userId)) {
            stopSelf(startId)
            return START_NOT_STICKY
        }

        val provider = enabledProvider() ?: run {
            stopAndClear()
            return START_NOT_STICKY
        }
        if (!hasNotificationPermission()) {
            stopAndClear()
            return START_NOT_STICKY
        }
        try {
            startAsForeground()
            requestProvider(provider)
            preferences().edit().putBoolean(KEY_TRACKING, true).apply()
        } catch (_: SecurityException) {
            stopAndClear()
        } catch (_: IllegalArgumentException) {
            stopAndClear()
        }
        return START_NOT_STICKY
    }

    override fun onLocationChanged(location: Location) {
        if (stopped || !listening) return
        val nowMillis = System.currentTimeMillis()
        if (!LocationUpdatePolicy.shouldUpload(
                foreground = foregroundTracking,
                latitude = location.latitude,
                longitude = location.longitude,
                nowMillis = nowMillis,
                previous = lastAcceptedLocation,
            )
        ) {
            return
        }
        val fix = LocationFix(
            recordedAtMillis = location.time,
            latitude = location.latitude,
            longitude = location.longitude,
            accuracyMeters = location.accuracy,
            speedMetersPerSecond = location.speed.takeIf { location.hasSpeed() },
            speedAccuracyMetersPerSecond = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O &&
                location.hasSpeedAccuracy()
            ) {
                location.speedAccuracyMetersPerSecond
            } else {
                null
            },
            isMock = isMockLocation(location),
            batteryPercent = batteryPercent().takeIf { batterySharingEnabled },
            isCharging = chargingState().takeIf { batterySharingEnabled },
        )
        serviceScope.launch {
            uploadMutex.withLock {
                if (!LocationUpdatePolicy.shouldUpload(
                        foreground = foregroundTracking,
                        latitude = location.latitude,
                        longitude = location.longitude,
                        nowMillis = System.currentTimeMillis(),
                        previous = lastAcceptedLocation,
                    )
                ) {
                    return@withLock
                }
                try {
                    locationRepository.uploadFix(
                        context = context,
                        expectedUserId = userId,
                        fix = fix,
                        batterySharingEnabled = batterySharingEnabled,
                    )
                    lastAcceptedLocation = AcceptedLocationPoint(
                        latitude = location.latitude,
                        longitude = location.longitude,
                        acceptedAtMillis = System.currentTimeMillis(),
                    )
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: AuthUnauthorizedException) {
                    stopImmediately()
                } catch (_: AuthForbiddenException) {
                    stopAndClear()
                } catch (_: Exception) {
                    // Never log precise location or credentials. The repository retains only transient failures.
                }
            }
        }
    }

    override fun onProviderDisabled(provider: String) {
        if (provider != activeProvider) return
        val fallback = enabledProvider()
        if (fallback == null || fallback == provider) {
            stopAndClear()
            return
        }
        try {
            stopLocationUpdates()
            requestProvider(fallback)
        } catch (_: SecurityException) {
            stopAndClear()
        } catch (_: IllegalArgumentException) {
            stopAndClear()
        }
    }

    override fun onProviderEnabled(provider: String) = Unit

    @Suppress("OVERRIDE_DEPRECATION")
    override fun onStatusChanged(provider: String?, status: Int, extras: android.os.Bundle?) = Unit

    override fun onDestroy() {
        stopped = true
        stopLocationUpdates()
        if (::context.isInitialized) locationRepository.cancel(context)
        clearJob?.cancel()
        preferences().edit().putBoolean(KEY_TRACKING, false).apply()
        serviceScope.coroutineContext[Job]?.cancel()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun stopAndClear() {
        if (stopped) return
        stopped = true
        stopLocationUpdates()
        if (::context.isInitialized && ::userId.isInitialized) {
            setLocationConsent(this, context, userId, false)
            locationRepository.cancel(context)
        }
        if (!::context.isInitialized || !::userId.isInitialized) {
            stopForegroundAndSelf()
            return
        }
        clearJob = serviceScope.launch {
            try {
                locationRepository.clearScope(context, userId)
            } catch (_: Exception) {
                // Service still stops; encrypted data cannot be uploaded after this explicit stop.
            } finally {
                stopForegroundAndSelf()
            }
        }
    }

    private fun stopImmediately() {
        stopAndClear()
    }

    @SuppressLint("MissingPermission")
    private fun requestProvider(provider: String) {
        if (!hasLocationPermission()) throw SecurityException("Location permission was revoked")
        locationManager.requestLocationUpdates(
            provider,
            if (foregroundTracking) {
                LocationUpdatePolicy.FOREGROUND_INTERVAL_MILLIS
            } else {
                LocationUpdatePolicy.BACKGROUND_INTERVAL_MILLIS
            },
            if (foregroundTracking) {
                0f
            } else {
                LocationUpdatePolicy.BACKGROUND_MINIMUM_DISTANCE_METERS
            },
            this,
            Looper.getMainLooper(),
        )
        activeProvider = provider
        listening = true
    }

    private fun restartLocationUpdates() {
        val provider = activeProvider ?: enabledProvider() ?: return
        stopLocationUpdates()
        requestProvider(provider)
    }

    private fun stopLocationUpdates() {
        if (listening) {
            runCatching { locationManager.removeUpdates(this) }
            listening = false
        }
        activeProvider = null
    }

    private fun stopForegroundAndSelf() {
        preferences().edit().putBoolean(KEY_TRACKING, false).apply()
        if (foreground) {
            stopForeground(STOP_FOREGROUND_REMOVE)
            foreground = false
        }
        stopSelf()
    }

    private fun startAsForeground() {
        if (foreground) return
        val notification = buildNotification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION,
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
        foreground = true
    }

    private fun buildNotification(): Notification {
        val openApp = PendingIntent.getActivity(
            this,
            NOTIFICATION_ID,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(
            this,
            NOTIFICATION_ID + 1,
            Intent(this, LocationTrackingService::class.java).setAction(ACTION_STOP),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return Notification.Builder(this, NOTIFICATION_CHANNEL)
            .setSmallIcon(android.R.drawable.ic_menu_mylocation)
            .setContentTitle(getString(R.string.location_notification_title))
            .setContentText(getString(R.string.location_notification_text))
            .setContentIntent(openApp)
            .setOngoing(true)
            .setCategory(Notification.CATEGORY_SERVICE)
            .addAction(
                Notification.Action.Builder(null, getString(R.string.location_stop), stop).build(),
            )
            .build()
    }

    private fun createNotificationChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                NOTIFICATION_CHANNEL,
                getString(R.string.location_notification_channel),
                NotificationManager.IMPORTANCE_LOW,
            )
            getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        }
    }

    private fun enabledProvider(): String? {
        val fineGranted = hasFineLocationPermission()
        val coarseGranted = hasCoarseLocationPermission()
        if (!fineGranted && !coarseGranted) return null
        val enabled = runCatching { locationManager.getProviders(true).toSet() }.getOrDefault(emptySet())
        return when {
            fineGranted && LocationManager.GPS_PROVIDER in enabled -> LocationManager.GPS_PROVIDER
            LocationManager.NETWORK_PROVIDER in enabled -> LocationManager.NETWORK_PROVIDER
            else -> null
        }
    }

    private fun hasLocationPermission(): Boolean =
        hasFineLocationPermission() || hasCoarseLocationPermission()

    private fun hasFineLocationPermission(): Boolean =
        ContextCompat.checkSelfPermission(
            this,
            Manifest.permission.ACCESS_FINE_LOCATION,
        ) == PackageManager.PERMISSION_GRANTED

    private fun hasCoarseLocationPermission(): Boolean =
        ContextCompat.checkSelfPermission(
            this,
            Manifest.permission.ACCESS_COARSE_LOCATION,
        ) == PackageManager.PERMISSION_GRANTED

    private fun hasNotificationPermission(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.POST_NOTIFICATIONS,
            ) == PackageManager.PERMISSION_GRANTED

    private fun isMockLocation(location: Location): Boolean =
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            location.isMock
        } else {
            @Suppress("DEPRECATION")
            location.isFromMockProvider
        }

    private fun batteryPercent(): Int? {
        if (!batterySharingEnabled) return null
        val manager = getSystemService(BatteryManager::class.java) ?: return null
        return manager.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY).takeIf { it in 0..100 }
    }

    private fun chargingState(): Boolean? {
        if (!batterySharingEnabled) return null
        val battery = registerReceiver(null, android.content.IntentFilter(Intent.ACTION_BATTERY_CHANGED))
            ?: return null
        val status = battery.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
        return when (status) {
            BatteryManager.BATTERY_STATUS_CHARGING,
            BatteryManager.BATTERY_STATUS_FULL -> true
            BatteryManager.BATTERY_STATUS_DISCHARGING,
            BatteryManager.BATTERY_STATUS_NOT_CHARGING -> false
            else -> null
        }
    }

    private fun validStartArguments(instanceId: String?, baseUrl: String?, userId: String?): Boolean =
        runCatching {
            UUID.fromString(instanceId)
            UUID.fromString(userId)
            val uri = java.net.URI(baseUrl)
            uri.scheme.equals("https", ignoreCase = true) &&
                uri.host != null &&
                uri.rawUserInfo == null &&
                uri.rawQuery == null &&
                uri.rawFragment == null
        }.getOrDefault(false)

    private fun preferences() = getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    companion object {
        const val ACTION_STOP = "dev.destinysoul.orbit.location.STOP"
        const val ACTION_UPDATE_BATTERY_SHARING = "dev.destinysoul.orbit.location.UPDATE_BATTERY_SHARING"
        private const val API_BASE_PATH = "/api/v1"
        private const val PREFERENCES = "orbit_location_tracking_v1"
        private const val KEY_TRACKING = "tracking"
        private const val KEY_CONSENT_PREFIX = "consent_"
        private const val NOTIFICATION_CHANNEL = "orbit_location_tracking"
        private const val NOTIFICATION_ID = 4101
        private const val LOCATION_INTERVAL_MILLIS = 5_000L
        private const val MINIMUM_DISTANCE_METERS = 0f
        private const val EXTRA_INSTANCE_ID = "instance_id"
        private const val EXTRA_BASE_URL = "base_url"
        private const val EXTRA_USER_ID = "user_id"
        private const val EXTRA_BATTERY_SHARED = "battery_shared"
        private const val EXTRA_FOREGROUND_TRACKING = "foreground_tracking"
        const val ACTION_UPDATE_TRACKING_MODE = "dev.destinysoul.orbit.location.UPDATE_TRACKING_MODE"

        fun start(
            context: Context,
            server: AuthServerContext,
            userId: String,
            batteryShared: Boolean,
        ) {
            val intent = Intent(context, LocationTrackingService::class.java)
                .putExtra(EXTRA_INSTANCE_ID, server.instanceId)
                .putExtra(EXTRA_BASE_URL, server.baseUrl)
                .putExtra(EXTRA_USER_ID, userId)
                .putExtra(EXTRA_BATTERY_SHARED, batteryShared)
                .putExtra(EXTRA_FOREGROUND_TRACKING, true)
            ContextCompat.startForegroundService(context, intent)
        }

        fun stop(context: Context) {
            context.startService(
                Intent(context, LocationTrackingService::class.java).setAction(ACTION_STOP),
            )
        }

        fun updateBatterySharing(context: Context, enabled: Boolean) {
            if (!isTracking(context)) return
            context.startService(
                Intent(context, LocationTrackingService::class.java)
                    .setAction(ACTION_UPDATE_BATTERY_SHARING)
                    .putExtra(EXTRA_BATTERY_SHARED, enabled),
            )
        }

        fun updateTrackingMode(context: Context, foreground: Boolean) {
            if (!isTracking(context)) return
            context.startService(
                Intent(context, LocationTrackingService::class.java)
                    .setAction(ACTION_UPDATE_TRACKING_MODE)
                    .putExtra(EXTRA_FOREGROUND_TRACKING, foreground),
            )
        }

        fun hasLocationConsent(context: Context, server: AuthServerContext, userId: String): Boolean =
            context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)
                .getBoolean(consentKey(server, userId), false)

        fun setLocationConsent(
            context: Context,
            server: AuthServerContext,
            userId: String,
            accepted: Boolean,
        ) {
            context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)
                .edit()
                .putBoolean(consentKey(server, userId), accepted)
                .apply()
        }

        fun isTracking(context: Context): Boolean =
            context.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE).getBoolean(KEY_TRACKING, false)

        fun hasLocationPermission(context: Context): Boolean =
            ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.ACCESS_FINE_LOCATION,
            ) == PackageManager.PERMISSION_GRANTED ||
                ContextCompat.checkSelfPermission(
                    context,
                    Manifest.permission.ACCESS_COARSE_LOCATION,
                ) == PackageManager.PERMISSION_GRANTED

        fun hasNotificationPermission(context: Context): Boolean =
            Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
                ContextCompat.checkSelfPermission(
                    context,
                    Manifest.permission.POST_NOTIFICATIONS,
                ) == PackageManager.PERMISSION_GRANTED

        fun isIgnoringBatteryOptimizations(context: Context): Boolean {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return true
            val powerManager = context.getSystemService(PowerManager::class.java) ?: return false
            return powerManager.isIgnoringBatteryOptimizations(context.packageName)
        }

        private fun consentKey(server: AuthServerContext, userId: String): String {
            val scope = "orbit-location-consent-v1\u0000${server.instanceId.lowercase()}\u0000" +
                "${server.baseUrl}\u0000${userId.lowercase()}"
            val digest = MessageDigest.getInstance("SHA-256").digest(scope.toByteArray(Charsets.UTF_8))
            return KEY_CONSENT_PREFIX + Base64.encodeToString(
                digest,
                Base64.URL_SAFE or Base64.NO_WRAP or Base64.NO_PADDING,
            )
        }
    }
}
