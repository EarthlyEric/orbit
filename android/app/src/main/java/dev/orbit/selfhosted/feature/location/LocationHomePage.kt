package dev.orbit.selfhosted.feature.location

import android.Manifest
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.material.icons.rounded.BatteryChargingFull
import androidx.compose.material.icons.rounded.BatteryStd
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.GpsFixed
import androidx.compose.material.icons.rounded.LocationDisabled
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Speed
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Surface
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitPillShape
import dev.orbit.selfhosted.core.design.OrbitStatusColors
import dev.orbit.selfhosted.core.design.OrbitStatusDot
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.MyLocation
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Group
import androidx.compose.material.icons.rounded.StopCircle
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.Alignment
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.core.content.ContextCompat
import com.google.android.gms.maps.model.MapStyleOptions
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.BuildConfig
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitFreshnessColors
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.device.DeviceRepository
import dev.orbit.selfhosted.core.device.RegisteredDeviceInfo
import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.LocationSnapshot
import dev.orbit.selfhosted.core.location.LocationSnapshotSource
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import dev.orbit.selfhosted.core.design.OrbitColors
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.realtime.RealtimeConnectionState
import dev.orbit.selfhosted.core.realtime.RealtimeConnection
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.core.social.SocialSnapshot
import dev.orbit.selfhosted.feature.location.LocationTrackingService
import com.google.android.gms.maps.CameraUpdateFactory
import com.google.android.gms.maps.GoogleMap
import com.google.android.gms.maps.MapView
import com.google.android.gms.maps.model.BitmapDescriptorFactory
import com.google.android.gms.maps.model.LatLng
import com.google.android.gms.maps.model.Marker
import com.google.android.gms.maps.model.MarkerOptions
import java.time.Duration
import java.time.Instant
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private val locationMapTopPadding = OrbitSpacing.xxl * 2 + OrbitSpacing.lg
private val locationMapBottomPadding = OrbitSpacing.xxl * 11 + OrbitSpacing.sm

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun LocationHomePage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    locationSource: LocationSnapshotSource,
    socialRepository: SocialRepository,
    deviceRepository: DeviceRepository,
    realtimeClient: RealtimeConnection,
    onOpenPlaces: () -> Unit,
    onOpenSafety: () -> Unit,
    onOpenDevices: () -> Unit,
    onOpenHistory: () -> Unit,
    onSessionExpired: () -> Unit,
    onCancelRequests: () -> Unit,
    onBack: () -> Unit,
    mapsApiKeyConfigured: Boolean = BuildConfig.MAPS_API_KEY_CONFIGURED,
) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val scope = rememberCoroutineScope()
    val genericError = stringResource(R.string.location_error)
    val permissionDenied = stringResource(R.string.location_permission_denied)
    val notificationDenied = stringResource(R.string.location_notification_permission_required)
    val scopeActive = remember(lifecycle, server.instanceId, server.baseUrl, profile.id) {
        AtomicBoolean(true)
    }
    var snapshot by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<LocationSnapshot?>(null)
    }
    var socialSnapshot by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<SocialSnapshot?>(null)
    }
    var devices by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<RegisteredDeviceInfo>>(emptyList())
    }
    var loading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var refreshing by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var error by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var selectedOwnerId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var googleMapsDisclosureAccepted by rememberSaveable(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var tracking by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(LocationTrackingService.isTracking(context))
    }
    var permissionMessage by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var showConsent by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var showBatteryOptimizationGuidance by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var pendingTrackingStart by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var showPermissionRecovery by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var appInForeground by remember(lifecycle, server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
    }
    var connectionState by remember(lifecycle, server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(RealtimeConnectionState.CONNECTING)
    }
    var now by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(Instant.now())
    }
    var activeRefresh by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var refreshPending by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    val snapshotRevision = remember(server.instanceId, server.baseUrl, profile.id) {
        SnapshotRevisionGuard()
    }

    fun clearLocationData() {
        snapshot = null
        socialSnapshot = null
        devices = emptyList()
        selectedOwnerId = null
    }

    fun hideCurrentPlaces() {
        snapshot = snapshot?.withoutCurrentPlaces()
    }

    fun removeOwnerLocation(ownerId: String) {
        snapshot = snapshot?.withoutOwnerLocation(ownerId)
        if (selectedOwnerId == ownerId) selectedOwnerId = null
    }

    suspend fun reload() {
        if (activeRefresh) {
            refreshPending = true
            return
        }
        activeRefresh = true
        refreshing = snapshot != null
        error = null
        try {
            do {
                refreshPending = false
                val revision = snapshotRevision.capture()
                val nextSnapshot = locationSource.loadSnapshot(server, profile.id)
                val nextSocialSnapshot = socialRepository.load(server, profile.id)
                val nextDevices = deviceRepository.list(server, profile.id)
                if (!snapshotRevision.isCurrent(revision)) {
                    hideCurrentPlaces()
                    refreshPending = true
                } else {
                    snapshot = nextSnapshot
                    socialSnapshot = nextSocialSnapshot
                    devices = nextDevices
                    if (selectedOwnerId == null) {
                        selectedOwnerId =
                            nextSnapshot.ownLocation?.ownerId ?: nextSnapshot.friends.firstOrNull()?.ownerId
                    }
                    if (selectedOwnerId != null &&
                        nextSnapshot.allLocations().none { it.ownerId == selectedOwnerId }
                    ) {
                        selectedOwnerId = null
                    }
                }
            } while (refreshPending)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: AuthUnauthorizedException) {
            clearLocationData()
            onSessionExpired()
        } catch (_: AuthForbiddenException) {
            clearLocationData()
            error = genericError
        } catch (_: Exception) {
            hideCurrentPlaces()
            error = genericError
        } finally {
            loading = false
            refreshing = false
            activeRefresh = false
        }
    }

    fun invalidateSnapshot(ownerId: String? = null) {
        if (!scopeActive.get()) return
        scope.launch(Dispatchers.Main.immediate) {
            if (scopeActive.get()) {
                ownerId?.let(::removeOwnerLocation)
                snapshotRevision.invalidate()
                hideCurrentPlaces()
                reload()
            }
        }
    }

    fun startTrackingService() {
        LocationTrackingService.start(context, server, profile.id, devices
            .firstOrNull { it.id == deviceRepository.currentDeviceId(server, profile.id) }
            ?.batteryShared == true)
        tracking = true
    }

    fun openApplicationSettings() {
        context.startActivity(
            Intent(
                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                Uri.fromParts("package", context.packageName, null),
            ),
        )
    }

    fun openBatteryOptimizationSettings() {
        runCatching {
            context.startActivity(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
        }.getOrElse {
            context.startActivity(Intent(Settings.ACTION_SETTINGS))
        }
    }

    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) { reload() }
    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) {
        while (true) {
            now = Instant.now()
            tracking = LocationTrackingService.isTracking(context)
            delay(1_000)
        }
    }
    DisposableEffect(lifecycle, server.instanceId, server.baseUrl, profile.id) {
        scopeActive.set(true)
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> {
                    appInForeground = true
                    LocationTrackingService.updateTrackingMode(context, true)
                    if (pendingTrackingStart &&
                        LocationTrackingService.isIgnoringBatteryOptimizations(context)
                    ) {
                        pendingTrackingStart = false
                        showBatteryOptimizationGuidance = false
                        startTrackingService()
                    } else if (pendingTrackingStart) {
                        showBatteryOptimizationGuidance = true
                    }
                    val consented = LocationTrackingService.hasLocationConsent(context, server, profile.id)
                    val locationPermission = LocationTrackingService.hasLocationPermission(context)
                    val notificationPermission = LocationTrackingService.hasNotificationPermission(context)
                    if (consented && (!locationPermission || !notificationPermission)) {
                        if (LocationTrackingService.isTracking(context)) {
                            LocationTrackingService.stop(context)
                        }
                        showPermissionRecovery = true
                    }
                }
                Lifecycle.Event.ON_STOP -> {
                    appInForeground = false
                    LocationTrackingService.updateTrackingMode(context, false)
                }
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            scopeActive.set(false)
            lifecycle.removeObserver(observer)
            onCancelRequests()
        }
    }
    LaunchedEffect(appInForeground, lifecycle, server.instanceId, server.baseUrl, profile.id) {
        if (appInForeground) {
            try {
                realtimeClient.runReconnecting(
                    context = server,
                    expectedUserId = profile.id,
                    onState = { state ->
                        if (scopeActive.get()) {
                            scope.launch(Dispatchers.Main.immediate) {
                                if (scopeActive.get()) connectionState = state
                            }
                        }
                    },
                    onSnapshotInvalidated = {
                        invalidateSnapshot()
                    },
                    onNotificationInvalidated = {},
                    onOwnerLocationUnavailable = { ownerId ->
                        invalidateSnapshot(ownerId)
                    },
                )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthUnauthorizedException) {
                clearLocationData()
                onSessionExpired()
            } catch (_: AuthForbiddenException) {
                clearLocationData()
                error = genericError
            } catch (_: Exception) {
                hideCurrentPlaces()
                error = genericError
            }
        }
    }

    fun startTracking() {
        scope.launch {
            permissionMessage = null
            try {
                val deviceId = deviceRepository.currentDeviceId(server, profile.id)
                val device = deviceRepository.list(server, profile.id)
                    .firstOrNull { it.id == deviceId && it.status == "active" }
                if (device == null || !device.isPrimary) {
                    permissionMessage = context.getString(R.string.location_device_not_primary)
                    return@launch
                }
                if (!LocationTrackingService.isIgnoringBatteryOptimizations(context)) {
                    pendingTrackingStart = true
                    showBatteryOptimizationGuidance = true
                } else {
                    LocationTrackingService.start(context, server, profile.id, device.batteryShared)
                    tracking = true
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthUnauthorizedException) {
                onSessionExpired()
            } catch (_: Exception) {
                permissionMessage = genericError
            }
        }
    }

    val notificationPermission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) startTracking() else permissionMessage = notificationDenied
        }
    val startLocationPermission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { result ->
            val allowed = result[Manifest.permission.ACCESS_FINE_LOCATION] == true ||
                result[Manifest.permission.ACCESS_COARSE_LOCATION] == true
            if (!allowed) {
                permissionMessage = permissionDenied
            } else if (
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                startTracking()
            }
        }

    fun requestLocationPermission() {
        val hasLocation = hasLocationPermission(context)
        if (hasLocation) {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                startTracking()
            }
        } else {
            startLocationPermission.launch(
                arrayOf(
                    Manifest.permission.ACCESS_COARSE_LOCATION,
                    Manifest.permission.ACCESS_FINE_LOCATION,
                ),
            )
        }
    }

    fun requestStart() {
        if (LocationTrackingService.hasLocationConsent(context, server, profile.id)) {
            requestLocationPermission()
        } else {
            showConsent = true
        }
    }

    val locations = snapshot?.allLocations().orEmpty()
    val friendNames = remember(socialSnapshot, profile.id) {
        buildMap {
            socialSnapshot?.friendships.orEmpty()
                .filter { it.status == "accepted" }
                .forEach { friendship ->
                    val friendId = if (friendship.requesterId == profile.id) {
                        friendship.addresseeId
                    } else {
                        friendship.requesterId
                    }
                    put(friendId, friendship.displayName)
                }
            put(profile.id, context.getString(R.string.location_self_label))
        }
    }
    val realtimeConnected = connectionState == RealtimeConnectionState.CONNECTED
    val showPanel = !mapsApiKeyConfigured || googleMapsDisclosureAccepted

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        LocationMapSection(
            mapsApiKeyConfigured = mapsApiKeyConfigured,
            googleMapsDisclosureAccepted = googleMapsDisclosureAccepted,
            onAcceptGoogleMapsDisclosure = { googleMapsDisclosureAccepted = true },
            locations = locations,
            friendNames = friendNames,
            selectedOwnerId = selectedOwnerId,
            now = now,
            onSelect = { selectedOwnerId = it },
            modifier = Modifier.fillMaxSize(),
        )

        Column(
            modifier = Modifier
                .align(Alignment.TopCenter)
                .fillMaxWidth()
                .statusBarsPadding()
                .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                LiveStatusChip(connected = realtimeConnected)
                Spacer(Modifier.weight(1f))
                Surface(
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.surfaceContainerHigh,
                    shadowElevation = OrbitSpacing.unit / 2,
                ) {
                    IconButton(
                        onClick = { scope.launch { reload() } },
                        enabled = !refreshing,
                        modifier = Modifier.testTag("location-refresh"),
                    ) {
                        if (refreshing) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
                                strokeWidth = OrbitSpacing.unit / 2,
                            )
                        } else {
                            Icon(
                                Icons.Rounded.Refresh,
                                contentDescription = stringResource(R.string.location_refresh),
                            )
                        }
                    }
                }
            }
            permissionMessage?.let {
                OrbitInlineMessage(
                    text = it,
                    tone = OrbitStatusTone.Error,
                    modifier = Modifier.testTag("location-permission-error"),
                    action = {
                        TextButton(onClick = ::openApplicationSettings) {
                            Text(stringResource(R.string.location_permission_settings))
                        }
                    },
                )
            }
            error?.let {
                OrbitInlineMessage(
                    text = it,
                    tone = OrbitStatusTone.Error,
                    modifier = Modifier.testTag("location-error"),
                )
            }
        }

        if (showPanel) {
            Surface(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .fillMaxWidth(),
                shape = MaterialTheme.shapes.extraLarge.copy(
                    bottomStart = CornerSize(0),
                    bottomEnd = CornerSize(0),
                ),
                color = MaterialTheme.colorScheme.surfaceContainerLow,
                shadowElevation = OrbitSpacing.xs,
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = OrbitSpacing.xxl * 12)
                        .verticalScroll(rememberScrollState())
                        .padding(bottom = OrbitSpacing.sm),
                ) {
                    Box(
                        modifier = Modifier
                            .align(Alignment.CenterHorizontally)
                            .padding(top = OrbitSpacing.sm, bottom = OrbitSpacing.xs)
                            .width(OrbitSpacing.xxl)
                            .height(OrbitSpacing.xs)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.outlineVariant),
                    )
                    TrackingRow(
                        tracking = tracking,
                        onToggle = {
                            if (tracking) {
                                LocationTrackingService.stop(context)
                                tracking = false
                            } else {
                                requestStart()
                            }
                        },
                    )
                    HorizontalDivider(
                        modifier = Modifier.padding(horizontal = OrbitSpacing.lg),
                        color = MaterialTheme.colorScheme.outlineVariant,
                    )
                    when {
                        loading && snapshot == null -> OrbitLoadingState()
                        locations.isEmpty() -> Text(
                            stringResource(R.string.location_empty),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            textAlign = TextAlign.Center,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.xl)
                                .testTag("location-empty"),
                        )
                        else -> locations.forEach { location ->
                            val isSelf = location.ownerId == profile.id
                            val name = if (isSelf) {
                                profile.displayName
                            } else {
                                friendNames[location.ownerId] ?: location.ownerId
                            }
                            val selected = selectedOwnerId == location.ownerId
                            LocationPersonRow(
                                name = name,
                                seed = location.ownerId,
                                isSelf = isSelf,
                                location = location,
                                now = now,
                                selected = selected,
                                onClick = {
                                    selectedOwnerId = if (selected) null else location.ownerId
                                },
                                modifier = Modifier.testTag("location-marker-${location.ownerId}"),
                            )
                        }
                    }
                }
            }
        }
    }

    LocationGuidanceDialogs(
        context = context,
        showBatteryOptimizationGuidance = showBatteryOptimizationGuidance,
        showPermissionRecovery = showPermissionRecovery,
        onDismissBatteryOptimization = {
            showBatteryOptimizationGuidance = false
            pendingTrackingStart = false
        },
        onOpenBatteryOptimizationSettings = {
            openBatteryOptimizationSettings()
            showBatteryOptimizationGuidance = false
        },
        onContinueWithoutBatteryOptimization = {
            pendingTrackingStart = false
            showBatteryOptimizationGuidance = false
            startTrackingService()
        },
        onDismissPermissionRecovery = { showPermissionRecovery = false },
        onRequestLocationPermission = {
            showPermissionRecovery = false
            requestLocationPermission()
        },
        onOpenApplicationSettings = {
            showPermissionRecovery = false
            openApplicationSettings()
        },
    )

    if (showConsent) {
        LocationConsentSheet(
            onDismiss = { showConsent = false },
            onAccept = {
                showConsent = false
                permissionMessage = null
                LocationTrackingService.setLocationConsent(context, server, profile.id, true)
                requestLocationPermission()
            },
        )
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
internal fun LocationConsentSheet(
    onDismiss: () -> Unit,
    onAccept: () -> Unit,
) {
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = OrbitSpacing.xl)
                .padding(bottom = OrbitSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Text(
                stringResource(R.string.location_privacy_title),
                style = MaterialTheme.typography.headlineSmall,
            )
            ConsentPoint(
                icon = Icons.Rounded.Group,
                title = stringResource(R.string.location_consent_what_title),
                body = stringResource(R.string.location_consent_what_body),
            )
            ConsentPoint(
                icon = Icons.Rounded.NotificationsActive,
                title = stringResource(R.string.location_consent_who_title),
                body = stringResource(R.string.location_consent_who_body),
            )
            ConsentPoint(
                icon = Icons.Rounded.StopCircle,
                title = stringResource(R.string.location_consent_stop_title),
                body = stringResource(R.string.location_consent_stop_body),
            )
            Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs)) {
                OrbitButton(
                    text = stringResource(R.string.location_privacy_continue),
                    onClick = onAccept,
                    modifier = Modifier.fillMaxWidth().testTag("location-consent-accept"),
                )
                OrbitButton(
                    text = stringResource(R.string.location_privacy_cancel),
                    onClick = onDismiss,
                    style = OrbitButtonStyle.Text,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun ConsentPoint(icon: ImageVector, title: String, body: String) {
    Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.lg)) {
        Icon(
            icon,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.primary,
            modifier = Modifier.padding(top = OrbitSpacing.unit / 2),
        )
        Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.unit / 2)) {
            Text(title, style = MaterialTheme.typography.titleSmall)
            Text(
                body,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun LiveStatusChip(connected: Boolean) {
    val description = stringResource(
        if (connected) R.string.location_realtime_connected else R.string.location_realtime_reconnecting,
    )
    Surface(
        shape = OrbitPillShape,
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        shadowElevation = OrbitSpacing.unit / 2,
        modifier = Modifier.semantics { contentDescription = description },
    ) {
        Row(
            modifier = Modifier
                .heightIn(min = OrbitSpacing.xxl + OrbitSpacing.sm)
                .padding(horizontal = OrbitSpacing.lg),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            OrbitStatusDot(
                color = if (connected) OrbitStatusColors.success else OrbitStatusColors.warning,
            )
            Text(
                stringResource(if (connected) R.string.location_live_short else R.string.location_syncing_short),
                style = MaterialTheme.typography.labelLarge,
            )
        }
    }
}

@Composable
private fun TrackingRow(tracking: Boolean, onToggle: () -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xxl + OrbitSpacing.sm)
                .clip(CircleShape)
                .background(
                    if (tracking) {
                        MaterialTheme.colorScheme.primaryContainer
                    } else {
                        MaterialTheme.colorScheme.surfaceContainerHigh
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                if (tracking) Icons.Rounded.MyLocation else Icons.Rounded.LocationDisabled,
                contentDescription = null,
                tint = if (tracking) {
                    MaterialTheme.colorScheme.onPrimaryContainer
                } else {
                    MaterialTheme.colorScheme.onSurfaceVariant
                },
            )
        }
        Text(
            stringResource(
                if (tracking) R.string.location_tracking_active else R.string.location_tracking_inactive,
            ),
            style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.weight(1f),
        )
        OrbitButton(
            text = stringResource(
                if (tracking) R.string.location_tracking_stop_short else R.string.location_tracking_start,
            ),
            onClick = onToggle,
            style = if (tracking) OrbitButtonStyle.Secondary else OrbitButtonStyle.Primary,
            modifier = Modifier.testTag("location-tracking-toggle"),
        )
    }
}

@Composable
internal fun LocationGuidanceDialogs(
    context: Context,
    showBatteryOptimizationGuidance: Boolean,
    showPermissionRecovery: Boolean,
    onDismissBatteryOptimization: () -> Unit,
    onOpenBatteryOptimizationSettings: () -> Unit,
    onContinueWithoutBatteryOptimization: () -> Unit,
    onDismissPermissionRecovery: () -> Unit,
    onRequestLocationPermission: () -> Unit,
    onOpenApplicationSettings: () -> Unit,
) {
    if (showBatteryOptimizationGuidance) {
        AlertDialog(
            onDismissRequest = onDismissBatteryOptimization,
            title = { Text(stringResource(R.string.location_battery_optimization_title)) },
            text = { Text(stringResource(R.string.location_battery_optimization_text)) },
            confirmButton = {
                TextButton(onClick = onOpenBatteryOptimizationSettings) {
                    Text(stringResource(R.string.location_battery_optimization_open))
                }
            },
            dismissButton = {
                TextButton(onClick = onContinueWithoutBatteryOptimization) {
                    Text(stringResource(R.string.location_battery_optimization_continue))
                }
            },
        )
    }
    if (showPermissionRecovery) {
        val recoveryMessage = if (!LocationTrackingService.hasLocationPermission(context)) {
            stringResource(R.string.location_permission_recovery_location)
        } else {
            stringResource(R.string.location_permission_recovery_notification)
        }
        AlertDialog(
            onDismissRequest = onDismissPermissionRecovery,
            title = { Text(stringResource(R.string.location_permission_recovery_title)) },
            text = { Text(recoveryMessage) },
            confirmButton = {
                TextButton(onClick = onRequestLocationPermission) {
                    Text(stringResource(R.string.location_permission_recovery_request))
                }
            },
            dismissButton = {
                TextButton(onClick = onOpenApplicationSettings) {
                    Text(stringResource(R.string.location_permission_settings))
                }
            },
        )
    }
}

@Composable
private fun LocationPersonRow(
    name: String,
    seed: String,
    isSelf: Boolean,
    location: VisibleLocation,
    now: Instant,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val presentation = presentLocation(location, now)
    val freshnessColor = freshnessColor(presentation.freshness)
    val selectLabel = stringResource(R.string.location_select_person, name)
    val summary = listOfNotNull(
        presentation.currentPlace?.name,
        personStatusText(context, presentation, now),
    ).joinToString(" · ")
    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(
                if (selected) MaterialTheme.colorScheme.surfaceContainer else Color.Transparent,
            ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClickLabel = selectLabel, onClick = onClick)
                .heightIn(min = OrbitSpacing.xxl * 2)
                .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box {
                OrbitAvatar(name = name, seed = seed)
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .size(OrbitSpacing.md + OrbitSpacing.unit / 2)
                        .clip(CircleShape)
                        .background(MaterialTheme.colorScheme.surfaceContainerLow)
                        .padding(OrbitSpacing.unit / 2)
                        .clip(CircleShape)
                        .background(freshnessColor),
                )
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.unit / 2),
            ) {
                Text(
                    if (isSelf) name + stringResource(R.string.location_me_suffix) else name,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                // The expanded details repeat place and status, so the one-line summary is
                // only shown while the row is collapsed.
                if (!selected) Row(
                    horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    presentation.currentPlace?.let { place ->
                        Icon(
                            painter = painterResource(placeIconResource(place.iconKey)),
                            contentDescription = stringResource(placeIconDescription(place.iconKey)),
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.size(OrbitSpacing.lg),
                        )
                    }
                    Text(
                        summary,
                        style = MaterialTheme.typography.bodySmall,
                        color = if (presentation.freshness == LocationFreshness.FRESH) {
                            MaterialTheme.colorScheme.onSurfaceVariant
                        } else {
                            freshnessColor
                        },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Icon(
                if (selected) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        AnimatedVisibility(visible = selected) {
            SelectedLocationDetails(
                location = location,
                now = now,
                modifier = Modifier.padding(
                    start = OrbitSpacing.lg + OrbitSpacing.xl + OrbitSpacing.md + OrbitSpacing.md,
                    end = OrbitSpacing.lg,
                    bottom = OrbitSpacing.md,
                ),
            )
        }
    }
}

private fun personStatusText(
    context: Context,
    presentation: LocationPresentation,
    now: Instant,
): String {
    val ago = lastReportedText(context, presentation.lastRelevantTime, now)
    return when (presentation.freshness) {
        LocationFreshness.FRESH -> when (presentation.motionState) {
            LocationMotionState.MOVING -> presentation.speedKph?.let {
                context.getString(R.string.location_moving) + " · " +
                    context.getString(R.string.location_speed, String.format(Locale.ROOT, "%.1f", it))
            } ?: context.getString(R.string.location_moving)
            LocationMotionState.STATIONARY -> context.getString(R.string.location_stationary) + " · " + ago
            LocationMotionState.UNKNOWN -> ago
        }
        LocationFreshness.DELAYED -> ago + " · " + context.getString(R.string.location_delayed)
        LocationFreshness.OFFLINE -> ago + " · " + context.getString(R.string.location_offline)
    }
}

@Composable
private fun freshnessColor(freshness: LocationFreshness): Color = when (freshness) {
    LocationFreshness.FRESH -> OrbitFreshnessColors.fresh
    LocationFreshness.DELAYED -> OrbitFreshnessColors.delayed
    LocationFreshness.OFFLINE -> OrbitFreshnessColors.offline
}

@Composable
internal fun LocationMapSection(
    mapsApiKeyConfigured: Boolean,
    googleMapsDisclosureAccepted: Boolean,
    onAcceptGoogleMapsDisclosure: () -> Unit,
    locations: List<VisibleLocation>,
    friendNames: Map<String, String>,
    selectedOwnerId: String?,
    now: Instant,
    onSelect: (String?) -> Unit,
    onMapLoaded: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.background),
    ) {
        if (!mapsApiKeyConfigured) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val origin = androidx.compose.ui.geometry.Offset(size.width / 2f, size.height * 0.3f)
                val orbitColor = OrbitColors.outlineVariant.copy(alpha = 0.35f)
                listOf(0.18f, 0.32f, 0.46f).forEach { fraction ->
                    drawCircle(
                        color = orbitColor,
                        radius = size.minDimension * fraction,
                        center = origin,
                        style = Stroke(width = (OrbitSpacing.unit / 4).toPx()),
                    )
                }
            }
            Column(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .fillMaxWidth()
                    .padding(top = OrbitSpacing.xxl * 4, start = OrbitSpacing.xxl, end = OrbitSpacing.xxl)
                    .testTag("location-no-maps-key"),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
            ) {
                Icon(
                    Icons.Rounded.Map,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                Text(
                    stringResource(R.string.location_map_unavailable_title),
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    stringResource(R.string.location_no_maps_key),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                )
            }
        } else {
            if (googleMapsDisclosureAccepted) {
                LocationMapView(
                    locations = locations,
                    friendNames = friendNames,
                    selectedOwnerId = selectedOwnerId,
                    now = now,
                    onSelect = onSelect,
                    onMapLoaded = onMapLoaded,
                    modifier = Modifier.fillMaxSize(),
                )
            } else {
                OrbitCard(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .fillMaxWidth()
                        .padding(horizontal = OrbitSpacing.xxl)
                        .testTag("google-maps-disclosure"),
                ) {
                    Column(
                        modifier = Modifier.padding(OrbitSpacing.lg),
                        verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                    ) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(Icons.Rounded.LocationOn, contentDescription = null)
                            Text(
                                stringResource(R.string.location_google_maps_card_title),
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        Text(
                            stringResource(R.string.location_google_maps_privacy_notice),
                            style = MaterialTheme.typography.bodyMedium,
                        )
                        OrbitButton(
                            text = stringResource(R.string.location_google_maps_accept),
                            onClick = onAcceptGoogleMapsDisclosure,
                            modifier = Modifier.fillMaxWidth().testTag("google-maps-disclosure-accept"),
                        )
                    }
                }
            }
        }
    }
}

@Composable
@OptIn(ExperimentalLayoutApi::class)
internal fun SelectedLocationDetails(
    location: VisibleLocation,
    now: Instant,
    modifier: Modifier = Modifier,
) {
    val presentation = presentLocation(location, now)
    Column(
        modifier = modifier.fillMaxWidth().testTag("selected-location-details"),
        verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
    ) {
        presentation.currentPlace?.let { place ->
            Row(
                modifier = Modifier.testTag("place-view-slot"),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
            ) {
                Icon(
                    painter = painterResource(placeIconResource(place.iconKey)),
                    contentDescription = stringResource(placeIconDescription(place.iconKey)),
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
                )
                Text(
                    place.name,
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.testTag("current-place-name"),
                )
            }
        } ?: Text(
            stringResource(
                if (presentation.freshness == LocationFreshness.FRESH) {
                    R.string.location_no_current_place
                } else {
                    R.string.location_place_hidden_stale
                },
            ),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.testTag("place-view-slot"),
        )
        Row(
            modifier = Modifier.testTag("location-current-status"),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            OrbitStatusDot(color = freshnessColor(presentation.freshness))
            Text(
                stringResource(freshnessString(presentation.freshness)),
                style = MaterialTheme.typography.labelLarge,
                color = freshnessColor(presentation.freshness),
            )
            Text(
                stringResource(motionString(presentation.motionState)),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
        ) {
            LocationFact(
                icon = Icons.Rounded.Schedule,
                text = lastReportedText(LocalContext.current, presentation.lastRelevantTime, now),
            )
            LocationFact(
                icon = Icons.Rounded.GpsFixed,
                text = stringResource(R.string.location_accuracy, location.accuracyMeters.toInt()),
            )
            if (presentation.speedKph != null) {
                LocationFact(
                    icon = Icons.Rounded.Speed,
                    text = stringResource(
                        R.string.location_speed,
                        String.format(Locale.ROOT, "%.1f", presentation.speedKph),
                    ),
                    modifier = Modifier.testTag("location-speed"),
                )
            } else if (location.motionState == LocationMotionState.MOVING) {
                LocationFact(
                    icon = Icons.Rounded.Speed,
                    text = stringResource(R.string.location_no_trusted_speed),
                )
            }
            location.batteryPercent?.let { battery ->
                val batteryText = stringResource(R.string.location_device_battery, battery) +
                    if (location.isCharging == true) {
                        " · " + stringResource(R.string.location_charging_short)
                    } else {
                        ""
                    }
                LocationFact(
                    icon = if (location.isCharging == true) {
                        Icons.Rounded.BatteryChargingFull
                    } else {
                        Icons.Rounded.BatteryStd
                    },
                    text = batteryText,
                )
            }
        }
    }
}

@Composable
private fun LocationFact(icon: ImageVector, text: String, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier,
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            icon,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(OrbitSpacing.lg),
        )
        Text(text, style = MaterialTheme.typography.bodySmall)
    }
}

@Composable
private fun LocationMapView(
    locations: List<VisibleLocation>,
    friendNames: Map<String, String>,
    selectedOwnerId: String?,
    now: Instant,
    onSelect: (String?) -> Unit,
    onMapLoaded: () -> Unit,
    modifier: Modifier = Modifier,
) {
    LocationMapSurface(
        locations = locations,
        friendNames = friendNames,
        selectedOwnerId = selectedOwnerId,
        now = now,
        onSelect = onSelect,
        onMapLoaded = onMapLoaded,
        modifier = modifier,
    )
}

@Composable
private fun LocationMapSurface(
    locations: List<VisibleLocation>,
    friendNames: Map<String, String>,
    selectedOwnerId: String?,
    now: Instant,
    onSelect: (String?) -> Unit,
    onMapLoaded: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val currentOnSelect by rememberUpdatedState(onSelect)
    val currentOnMapLoaded by rememberUpdatedState(onMapLoaded)
    var mapView by remember { mutableStateOf<MapView?>(null) }
    var renderer by remember { mutableStateOf<LocationMapRenderer?>(null) }
    var cameraInitialized by remember { mutableStateOf(false) }
    val mapLifecycle = remember(mapView) { mapView?.let(::MapViewLifecycleBridge) }
    val markerNow = remember(now.epochSecond / 60) { now }
    val markers = remember(locations, friendNames, selectedOwnerId, markerNow) {
        locations.map { location ->
            val presentation = presentLocation(location, markerNow)
            val status = when (presentation.freshness) {
                LocationFreshness.FRESH -> when (presentation.motionState) {
                    LocationMotionState.MOVING -> context.getString(R.string.location_now_moving_status)
                    LocationMotionState.STATIONARY -> context.getString(R.string.location_stationary_status)
                    LocationMotionState.UNKNOWN -> context.getString(R.string.location_now_status)
                }
                LocationFreshness.DELAYED,
                LocationFreshness.OFFLINE,
                -> lastReportedText(context, presentation.lastRelevantTime, markerNow)
            }
            LocationMapMarker(
                ownerId = location.ownerId,
                title = friendNames[location.ownerId] ?: location.ownerId,
                position = LatLng(location.latitude, location.longitude),
                freshness = presentation.freshness,
                currentPlace = presentation.currentPlace,
                status = status,
                selected = location.ownerId == selectedOwnerId,
            )
        }
    }
    val accessibleMarkers = markers.joinToString(separator = "；") { marker ->
        if (marker.currentPlace == null) {
            "${marker.title}，${marker.status}"
        } else {
            "${marker.title}，${marker.currentPlace.name}，${marker.status}"
        }
    }

    AndroidView(
        modifier = modifier
            .fillMaxSize()
            .semantics {
                contentDescription = if (accessibleMarkers.isBlank()) {
                    context.getString(R.string.location_map_description)
                } else {
                    "${context.getString(R.string.location_map_description)}；$accessibleMarkers"
                }
            }
            .testTag("location-map"),
        factory = { viewContext ->
            MapView(viewContext).apply {
                val createdView = this
                onCreate(Bundle())
                mapView = this
                getMapAsync { map ->
                    map.uiSettings.isMapToolbarEnabled = false
                    map.setMapStyle(
                        MapStyleOptions.loadRawResourceStyle(viewContext, R.raw.map_style_dark),
                    )
                    val density = viewContext.resources.displayMetrics.density
                    map.setPadding(
                        0,
                        (locationMapTopPadding.value * density).toInt(),
                        0,
                        (locationMapBottomPadding.value * density).toInt(),
                    )
                    map.setOnMarkerClickListener { marker ->
                        val ownerId = marker.tag as? String
                        if (ownerId != null) currentOnSelect(ownerId)
                        ownerId != null
                    }
                    map.setOnMapLoadedCallback { currentOnMapLoaded() }
                    renderer = LocationMapRenderer(createdView, map)
                }
            }
        },
        update = {},
        onRelease = { view ->
            renderer?.takeIf { it.view === view }?.let { current ->
                current.markersByOwner.values.forEach(Marker::remove)
                current.markersByOwner.clear()
                renderer = null
            }
            val bridge = mapLifecycle
            if (bridge != null) bridge.destroy() else view.onDestroy()
            if (mapView === view) {
                mapView = null
                cameraInitialized = false
            }
        },
    )

    LaunchedEffect(renderer, markers) {
        val current = renderer ?: return@LaunchedEffect
        val nextOwnerIds = markers.mapTo(mutableSetOf()) { it.ownerId }
        val removedOwnerIds = current.markersByOwner.keys.filterNot(nextOwnerIds::contains)
        removedOwnerIds.forEach { ownerId ->
            current.markersByOwner.remove(ownerId)?.remove()
        }

        markers.forEach { marker ->
            val bitmap = locationMarkerBitmap(context, marker)
            val icon = BitmapDescriptorFactory.fromBitmap(bitmap)
            val existing = current.markersByOwner[marker.ownerId]
            if (existing == null) {
                val created = current.map.addMarker(
                    MarkerOptions()
                        .position(marker.position)
                        .title(marker.title)
                        .snippet(marker.status)
                        .icon(icon)
                        .anchor(0.5f, 1f)
                        .zIndex(if (marker.selected) 2f else 1f),
                )
                if (created != null) {
                    created.tag = marker.ownerId
                    current.markersByOwner[marker.ownerId] = created
                }
            } else {
                existing.position = marker.position
                existing.title = marker.title
                existing.snippet = marker.status
                existing.setIcon(icon)
                existing.setAnchor(0.5f, 1f)
                existing.zIndex = if (marker.selected) 2f else 1f
            }
        }
        if (!cameraInitialized && markers.isNotEmpty()) {
            current.map.moveCamera(
                CameraUpdateFactory.newLatLngZoom(markers.first().position, 13f),
            )
            cameraInitialized = true
        }
    }

    DisposableEffect(lifecycle, mapLifecycle) {
        val bridge = mapLifecycle ?: return@DisposableEffect onDispose {}
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> bridge.start()
                Lifecycle.Event.ON_RESUME -> bridge.resume()
                Lifecycle.Event.ON_PAUSE -> bridge.pause()
                Lifecycle.Event.ON_STOP -> bridge.stop()
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        // addObserver synchronously replays events up to the current state; avoid double-forwarding
        // onStart/onResume when the owner is already STARTED/RESUMED at subscription time.
        if (lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) bridge.start()
        if (lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) bridge.resume()
        onDispose {
            lifecycle.removeObserver(observer)
            bridge.stop()
        }
    }
}

private class MapViewLifecycleBridge(private val view: MapView) {
    private var started = false
    private var resumed = false
    private var destroyed = false

    fun start() {
        if (!destroyed && !started) {
            view.onStart()
            started = true
        }
    }

    fun resume() {
        if (destroyed || resumed) return
        start()
        view.onResume()
        resumed = true
    }

    fun pause() {
        if (!destroyed && resumed) {
            view.onPause()
            resumed = false
        }
    }

    fun stop() {
        if (destroyed) return
        pause()
        if (started) {
            view.onStop()
            started = false
        }
    }

    fun destroy() {
        if (destroyed) return
        stop()
        view.onDestroy()
        destroyed = true
    }
}

private data class LocationMapMarker(
    val ownerId: String,
    val title: String,
    val position: LatLng,
    val freshness: LocationFreshness,
    val currentPlace: PlaceSummary?,
    val status: String,
    val selected: Boolean,
)

private class LocationMapRenderer(
    val view: MapView,
    val map: GoogleMap,
) {
    val markersByOwner = mutableMapOf<String, Marker>()
}

private fun locationMarkerBitmap(context: Context, marker: LocationMapMarker): Bitmap {
    val density = context.resources.displayMetrics.density
    fun px(dp: Float) = dp * density

    val textPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = OrbitColors.onSurface.toArgb()
        textSize = px(12f)
        typeface = android.graphics.Typeface.create("sans-serif-medium", android.graphics.Typeface.NORMAL)
    }
    val placeName = marker.currentPlace?.name
    val labelWidth = maxOf(
        placeName?.let { textPaint.measureText(it) + px(48f) } ?: 0f,
        textPaint.measureText(marker.status) + px(24f),
        px(76f),
    ).coerceAtMost(px(240f))
    val width = labelWidth.toInt().coerceAtLeast(1)
    val top = px(4f)
    val placeHeight = if (placeName == null) 0f else px(30f)
    val statusTop = top + placeHeight + if (placeName == null) 0f else px(4f)
    val statusHeight = px(26f)
    val pinTop = statusTop + statusHeight + px(5f)
    val height = (pinTop + px(22f)).toInt().coerceAtLeast(1)
    val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
    val canvas = Canvas(bitmap)
    val backgroundPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = OrbitColors.surface.toArgb()
        style = Paint.Style.FILL
    }
    val outlinePaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = OrbitColors.primary.toArgb()
        style = Paint.Style.STROKE
        strokeWidth = px(1.5f)
    }
    val statusColor = when (marker.freshness) {
        LocationFreshness.FRESH -> OrbitFreshnessColors.fresh.toArgb()
        LocationFreshness.DELAYED -> OrbitFreshnessColors.delayed.toArgb()
        LocationFreshness.OFFLINE -> OrbitFreshnessColors.offline.toArgb()
    }
    val centerX = width / 2f

    if (placeName != null) {
        val place = checkNotNull(marker.currentPlace)
        val placeRect = RectF(0f, top, width.toFloat(), top + placeHeight)
        canvas.drawRoundRect(placeRect, px(10f), px(10f), backgroundPaint)
        if (marker.selected) canvas.drawRoundRect(placeRect, px(10f), px(10f), outlinePaint)
        val iconSize = px(18f).toInt()
        ContextCompat.getDrawable(context, placeIconResource(place.iconKey))?.let { icon ->
            icon.setTint(OrbitColors.primary.toArgb())
            val left = px(8f).toInt()
            val iconTop = (top + (placeHeight - iconSize) / 2f).toInt()
            icon.setBounds(left, iconTop, left + iconSize, iconTop + iconSize)
            icon.draw(canvas)
        }
        textPaint.textAlign = Paint.Align.LEFT
        val shownName = ellipsize(placeName, textPaint, labelWidth - px(40f))
        val baseline = top + (placeHeight - (textPaint.ascent() + textPaint.descent())) / 2f
        canvas.drawText(shownName, px(32f), baseline, textPaint)
    }

    val statusRect = RectF(0f, statusTop, width.toFloat(), statusTop + statusHeight)
    canvas.drawRoundRect(statusRect, px(9f), px(9f), backgroundPaint)
    if (marker.selected) canvas.drawRoundRect(statusRect, px(9f), px(9f), outlinePaint)
    textPaint.color = statusColor
    textPaint.textAlign = Paint.Align.CENTER
    val shownStatus = ellipsize(marker.status, textPaint, labelWidth - px(16f))
    val statusBaseline = statusTop + (statusHeight - (textPaint.ascent() + textPaint.descent())) / 2f
    canvas.drawText(shownStatus, centerX, statusBaseline, textPaint)

    val pointCenterY = pinTop + px(9f)
    val pointPath = android.graphics.Path().apply {
        moveTo(centerX - px(8f), pointCenterY + px(4f))
        lineTo(centerX, pinTop + px(20f))
        lineTo(centerX + px(8f), pointCenterY + px(4f))
        close()
    }
    val pointPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = statusColor
        style = Paint.Style.FILL
    }
    canvas.drawPath(pointPath, pointPaint)
    canvas.drawCircle(centerX, pointCenterY, px(9f), pointPaint)
    val centerPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = OrbitColors.surface.toArgb()
        style = Paint.Style.FILL
    }
    canvas.drawCircle(centerX, pointCenterY, px(6f), centerPaint)
    val initialPaint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
        color = OrbitColors.primary.toArgb()
        textAlign = Paint.Align.CENTER
        textSize = px(8f)
        typeface = android.graphics.Typeface.create("sans-serif-medium", android.graphics.Typeface.NORMAL)
    }
    marker.title.firstOrNull()?.uppercaseChar()?.toString()?.let { initial ->
        canvas.drawText(
            initial,
            centerX,
            pointCenterY - (initialPaint.ascent() + initialPaint.descent()) / 2f,
            initialPaint,
        )
    }
    return bitmap
}

private fun ellipsize(text: String, paint: Paint, availableWidth: Float): String {
    if (paint.measureText(text) <= availableWidth) return text
    var length = text.length
    while (length > 1 && paint.measureText("${text.take(length)}…") > availableWidth) {
        length -= 1
    }
    return "${text.take(length)}…"
}

private fun placeIconResource(iconKey: String): Int = when (iconKey) {
    "home" -> R.drawable.ic_place_home
    "work" -> R.drawable.ic_place_work
    "school" -> R.drawable.ic_place_school
    else -> R.drawable.ic_place_custom
}

private fun placeIconDescription(iconKey: String): Int = when (iconKey) {
    "home" -> R.string.location_place_home_icon
    "work" -> R.string.location_place_work_icon
    "school" -> R.string.location_place_school_icon
    else -> R.string.location_place_custom_icon
}

private fun LocationSnapshot.allLocations(): List<VisibleLocation> =
    listOfNotNull(ownLocation) + friends

private fun freshnessString(freshness: LocationFreshness): Int = when (freshness) {
    LocationFreshness.FRESH -> R.string.location_fresh
    LocationFreshness.DELAYED -> R.string.location_delayed
    LocationFreshness.OFFLINE -> R.string.location_offline
}

private fun motionString(motion: LocationMotionState): Int = when (motion) {
    LocationMotionState.MOVING -> R.string.location_moving
    LocationMotionState.STATIONARY -> R.string.location_stationary
    LocationMotionState.UNKNOWN -> R.string.location_unknown_motion
}

private fun lastReportedText(context: Context, at: Instant, now: Instant): String {
    val seconds = Duration.between(at, now).seconds.coerceAtLeast(0)
    val age = when {
        seconds < 60 -> context.getString(R.string.location_ago_seconds, seconds)
        seconds < 3_600 -> context.getString(R.string.location_ago_minutes, seconds / 60)
        seconds < 86_400 -> context.getString(R.string.location_ago_hours, seconds / 3_600)
        else -> context.getString(R.string.location_ago_days, seconds / 86_400)
    }
    return context.getString(R.string.location_last_reported, age)
}

private fun hasLocationPermission(context: Context): Boolean =
    ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) ==
        PackageManager.PERMISSION_GRANTED ||
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION) ==
        PackageManager.PERMISSION_GRANTED
