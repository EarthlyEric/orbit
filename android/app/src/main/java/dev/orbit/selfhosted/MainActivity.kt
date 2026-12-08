package dev.orbit.selfhosted

import android.graphics.Color
import android.app.Activity
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Groups
import androidx.compose.material.icons.rounded.HealthAndSafety
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.Person
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import kotlinx.coroutines.launch
import dev.orbit.selfhosted.core.auth.AndroidInstallationIdProvider
import dev.orbit.selfhosted.core.auth.AndroidKeystoreTokenStore
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.admin.HttpAdminAuditReader
import dev.orbit.selfhosted.core.admin.HttpAdminDevicesReader
import dev.orbit.selfhosted.core.admin.HttpAdminOverviewReader
import dev.orbit.selfhosted.core.admin.HttpAdminServicesReader
import dev.orbit.selfhosted.core.admin.HttpAdminUsersReader
import dev.orbit.selfhosted.core.auth.HttpAuthRemote
import dev.orbit.selfhosted.core.auth.PendingResetLink
import dev.orbit.selfhosted.core.auth.parseOrbitResetLink
import dev.orbit.selfhosted.core.auth.PendingDeviceLink
import dev.orbit.selfhosted.core.auth.parseOrbitDeviceLink
import dev.orbit.selfhosted.core.device.DeviceRepository
import dev.orbit.selfhosted.core.device.HttpDeviceRemote
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitEmptyState
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.design.OrbitTheme
import dev.orbit.selfhosted.core.location.EncryptedLocationQueueStore
import dev.orbit.selfhosted.core.location.HttpLocationRemote
import dev.orbit.selfhosted.core.location.LocationRepository
import dev.orbit.selfhosted.core.location.LocationHistoryRepository
import dev.orbit.selfhosted.core.realtime.RealtimeClient
import dev.orbit.selfhosted.core.place.PlaceRepository
import dev.orbit.selfhosted.core.notification.NotificationRepository
import dev.orbit.selfhosted.core.notification.PushRegistrationStore
import dev.orbit.selfhosted.core.notification.UnifiedPushCoordinator
import dev.orbit.selfhosted.feature.auth.AuthLoginPage
import dev.orbit.selfhosted.feature.about.AboutPage
import dev.orbit.selfhosted.feature.admin.AdminAccessPage
import dev.orbit.selfhosted.feature.places.PlacesPage
import dev.orbit.selfhosted.feature.notification.SafetyPage
import dev.orbit.selfhosted.core.server.AndroidServerProfileStore
import dev.orbit.selfhosted.core.server.HttpOrbitServerDiscoveryClient
import dev.orbit.selfhosted.core.server.ServerProfileRepository
import dev.orbit.selfhosted.core.server.ServerProfilesSnapshot
import dev.orbit.selfhosted.core.social.HttpSocialRemote
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.feature.server.ServerProfilesPage
import dev.orbit.selfhosted.feature.friends.FriendsPage
import dev.orbit.selfhosted.feature.location.DeviceSettingsPage
import dev.orbit.selfhosted.feature.location.LocationHomePage
import dev.orbit.selfhosted.feature.location.LocationTrackingService
import dev.orbit.selfhosted.feature.history.HistoryPage
import dev.orbit.selfhosted.feature.invitation.InvitePage
import dev.orbit.selfhosted.core.invitation.HttpInvitationRemote
import dev.orbit.selfhosted.core.invitation.InvitationRepository

class MainActivity : ComponentActivity() {
    private var incomingLink by mutableStateOf<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        if (savedInstanceState == null) incomingLink = orbitLinkFrom(intent)
        setContent {
            OrbitApp(
                incomingLink = incomingLink,
                onIncomingLinkHandled = { incomingLink = null },
            )
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        orbitLinkFrom(intent)?.let { incomingLink = it }
    }
}

/**
 * Only `orbit://invite`, `orbit://server`, `orbit://reset` and `orbit://device-link` links are
 * passed on. Invite/server links are parsed by the server page; reset and device links by
 * [parseOrbitResetLink] / [parseOrbitDeviceLink] for the login ("我的") page.
 */
private fun orbitLinkFrom(intent: Intent?): String? {
    if (intent?.action != Intent.ACTION_VIEW) return null
    val data = intent.data ?: return null
    if (data.scheme != "orbit" || data.host !in setOf("invite", "server", "reset", "device-link")) return null
    return data.toString().takeIf { it.length <= 2048 }
}

private data class OrbitMainTab(
    val route: String,
    val label: Int,
    val icon: ImageVector,
)

private val orbitMainTabs = listOf(
    OrbitMainTab("map", R.string.nav_map, Icons.Rounded.Map),
    OrbitMainTab("friends", R.string.nav_friends, Icons.Rounded.Groups),
    OrbitMainTab("places", R.string.nav_places, Icons.Rounded.LocationOn),
    OrbitMainTab("safety", R.string.nav_safety, Icons.Rounded.HealthAndSafety),
    OrbitMainTab("login", R.string.nav_my, Icons.Rounded.Person),
)

@Composable
fun OrbitApp(
    incomingLink: String? = null,
    onIncomingLinkHandled: () -> Unit = {},
) {
    OrbitTheme {
        Surface(modifier = Modifier.fillMaxSize()) {
            val context = LocalContext.current.applicationContext
            val installationId = remember(context) {
                AndroidInstallationIdProvider(context)
            }
            val authRepository = remember(context, installationId) {
                AuthRepository(
                    remote = HttpAuthRemote(),
                    tokenStore = AndroidKeystoreTokenStore(context),
                    installationId = installationId,
                    appVersion = BuildConfig.VERSION_NAME,
                )
            }
            val adminOverviewReader = remember {
                HttpAdminOverviewReader()
            }
            val adminServicesReader = remember {
                HttpAdminServicesReader()
            }
            val adminAuditReader = remember {
                HttpAdminAuditReader()
            }
            val adminDevicesReader = remember {
                HttpAdminDevicesReader()
            }
            val adminUsersReader = remember {
                HttpAdminUsersReader()
            }
            val serverProfileRepository = remember(context) {
                ServerProfileRepository(
                    store = AndroidServerProfileStore(context),
                    discoveryClient = HttpOrbitServerDiscoveryClient(),
                )
            }
            val socialRepository = remember(authRepository) {
                SocialRepository(authRepository, HttpSocialRemote())
            }
            val deviceRepository = remember(authRepository, installationId) {
                DeviceRepository(authRepository, HttpDeviceRemote(), installationId)
            }
            val pushCoordinator = remember(authRepository, deviceRepository, context) {
                UnifiedPushCoordinator(
                    authRepository = authRepository,
                    deviceRepository = deviceRepository,
                    store = PushRegistrationStore(context),
                )
            }
            val locationRepository = remember(authRepository, context, installationId) {
                LocationRepository(
                    authRepository = authRepository,
                    remote = HttpLocationRemote(),
                    queueStore = EncryptedLocationQueueStore(context),
                    installationId = installationId,
                )
            }
            val historyRemote = remember { HttpLocationRemote() }
            val historyRepository = remember(authRepository, historyRemote) {
                LocationHistoryRepository(authRepository, historyRemote)
            }
            val placeRemote = remember { HttpLocationRemote() }
            val placeRepository = remember(authRepository, placeRemote) {
                PlaceRepository(authRepository, placeRemote)
            }
            val notificationRemote = remember { HttpLocationRemote() }
            val notificationRepository = remember(authRepository, notificationRemote) {
                NotificationRepository(authRepository, notificationRemote)
            }
            val realtimeClient = remember(authRepository) { RealtimeClient(authRepository) }
            val invitationRepository = remember(authRepository) {
                InvitationRepository(authRepository, HttpInvitationRemote())
            }
            val scope = rememberCoroutineScope()
            val profileSnapshot by serverProfileRepository.snapshots.collectAsState(
                initial = ServerProfilesSnapshot.Loading,
            )
            val profiles = (profileSnapshot as? ServerProfilesSnapshot.Loaded)?.profiles.orEmpty()
            var selectedProfileId by rememberSaveable { mutableStateOf<String?>(null) }
            var requireFreshLoginForInstanceId by rememberSaveable { mutableStateOf<String?>(null) }
            var activeProfile by remember { mutableStateOf<AuthenticatedProfile?>(null) }
            var registrationInviteCode by remember { mutableStateOf<String?>(null) }
            var pendingResetLink by remember { mutableStateOf<PendingResetLink?>(null) }
            var pendingDeviceLink by remember { mutableStateOf<PendingDeviceLink?>(null) }
            LaunchedEffect(profileSnapshot) {
                if (profileSnapshot is ServerProfilesSnapshot.Loaded) {
                    if (selectedProfileId == null) {
                        selectedProfileId = profiles.firstOrNull { it.isDefault }?.profileId
                    } else if (profiles.none { it.profileId == selectedProfileId }) {
                        selectedProfileId = null
                    }
                }
            }
            val selectedProfile = profiles.firstOrNull { it.profileId == selectedProfileId }
            val selectedServer: AuthServerContext? =
                selectedProfile?.let(serverProfileRepository::authContext)
            val nav = rememberNavController()
            fun clearActiveLocationScope() {
                val oldProfile = activeProfile
                val oldServer = selectedServer
                if (oldProfile != null && oldServer != null) {
                    LocationTrackingService.stop(context)
                        scope.launch {
                            runCatching {
                                pushCoordinator.unregister(
                                    context = context,
                                    server = oldServer,
                                    userId = oldProfile.id,
                                    deviceId = deviceRepository.currentDeviceId(oldServer, oldProfile.id),
                                )
                            }
                            locationRepository.cancel(oldServer)
                        deviceRepository.cancel(oldServer)
                        historyRepository.cancel(oldServer)
                        socialRepository.cancel(oldServer)
                        placeRepository.cancel(oldServer)
                        notificationRepository.cancel(oldServer)
                        invitationRepository.cancel(oldServer)
                        runCatching { locationRepository.clearScope(oldServer, oldProfile.id) }
                    }
                }
                activeProfile = null
            }
            val currentRoute = nav.currentBackStackEntryAsState().value?.destination?.route
            // Wait until the NavHost has a route: on a cold start it is already "servers",
            // and navigating early would stack a second server page after the first consumed the link.
            val incomingResetLink = incomingLink?.startsWith("orbit://reset") == true
            val incomingDeviceLink = incomingLink?.startsWith("orbit://device-link") == true
            LaunchedEffect(incomingLink, currentRoute) {
                if (incomingLink != null && !incomingResetLink && !incomingDeviceLink &&
                    currentRoute != null && currentRoute != "servers"
                ) {
                    nav.navigate("servers") { launchSingleTop = true }
                }
            }
            // ADR 0030 §3: an administrator reset link selects the saved server with the same
            // instance_id and opens the reset form with the code filled in. It never adds a
            // server and never sends anything until the user submits the form.
            LaunchedEffect(incomingLink, currentRoute, profileSnapshot) {
                val link = incomingLink
                if (link == null || !incomingResetLink || currentRoute == null ||
                    profileSnapshot !is ServerProfilesSnapshot.Loaded
                ) {
                    return@LaunchedEffect
                }
                onIncomingLinkHandled()
                val parsed = parseOrbitResetLink(link)
                val profile = parsed?.let { reset -> profiles.firstOrNull { it.instanceId == reset.instanceId } }
                pendingResetLink = when {
                    parsed == null -> PendingResetLink.Invalid
                    profile == null -> PendingResetLink.UnknownServer
                    else -> PendingResetLink.Code(parsed.code)
                }
                if (profile != null && profile.profileId != selectedProfileId) {
                    val currentInstanceId = selectedProfile?.instanceId
                    requireFreshLoginForInstanceId =
                        profile.instanceId.takeIf { currentInstanceId != null && currentInstanceId != it }
                    selectedProfileId = profile.profileId
                    clearActiveLocationScope()
                }
                nav.navigate("login") { launchSingleTop = true }
            }
            // ADR 0030 §6: a scanned device link is only ever approved for the server that is
            // selected right now (same instance_id). It never switches servers, and nothing is
            // sent until the signed-in user confirms on the approval page.
            LaunchedEffect(incomingLink, currentRoute, profileSnapshot) {
                val link = incomingLink
                if (link == null || !incomingDeviceLink || currentRoute == null ||
                    profileSnapshot !is ServerProfilesSnapshot.Loaded
                ) {
                    return@LaunchedEffect
                }
                onIncomingLinkHandled()
                val parsed = parseOrbitDeviceLink(link)
                pendingDeviceLink = when {
                    parsed == null -> PendingDeviceLink.Invalid
                    parsed.instanceId != selectedProfile?.instanceId -> PendingDeviceLink.OtherServer
                    else -> PendingDeviceLink.Code(parsed.code)
                }
                nav.navigate("login") { launchSingleTop = true }
            }
            val showMainNavigation = activeProfile != null &&
                currentRoute in orbitMainTabs.map(OrbitMainTab::route)
            val openMainTab: (String) -> Unit = { route ->
                if (route != currentRoute) {
                    nav.navigate(route) {
                        popUpTo("map") { saveState = true }
                        launchSingleTop = true
                        restoreState = true
                    }
                }
            }
            Scaffold(
                modifier = Modifier.fillMaxSize(),
                contentWindowInsets = WindowInsets(0),
                bottomBar = {
                    if (showMainNavigation) {
                        OrbitMainNavigation(
                            currentRoute = currentRoute,
                            onSelect = openMainTab,
                        )
                    }
                },
            ) { contentPadding ->
                NavHost(
                    navController = nav,
                    startDestination = "servers",
                    modifier = Modifier
                        .fillMaxSize()
                        .then(
                            if (showMainNavigation) Modifier.padding(contentPadding) else Modifier,
                        )
                        .then(
                            if (currentRoute == "map") Modifier else Modifier.safeDrawingPadding(),
                        ),
                ) {
                composable("servers") {
                    ServerProfilesPage(
                        repository = serverProfileRepository,
                        selectedProfileId = selectedProfileId,
                        onUseForLogin = { profile ->
                            registrationInviteCode = null
                            val currentInstanceId = selectedProfile?.instanceId
                            requireFreshLoginForInstanceId =
                                profile.instanceId.takeIf {
                                    currentInstanceId != null && currentInstanceId != it
                                }
                            selectedProfileId = profile.profileId
                            clearActiveLocationScope()
                            nav.navigate("login") { launchSingleTop = true }
                        },
                        onAbout = { nav.navigate("about") },
                        incomingLink = incomingLink?.takeUnless { incomingResetLink },
                        onIncomingLinkHandled = onIncomingLinkHandled,
                        onUseForRegistration = { profile, code ->
                            registrationInviteCode = code
                            val currentInstanceId = selectedProfile?.instanceId
                            requireFreshLoginForInstanceId =
                                profile.instanceId.takeIf {
                                    currentInstanceId != null && currentInstanceId != it
                                }
                            selectedProfileId = profile.profileId
                            clearActiveLocationScope()
                            nav.navigate("login") { launchSingleTop = true }
                        },
                    )
                }
                composable("login") {
                    AuthLoginPage(
                        server = selectedServer,
                        repository = authRepository,
                        serverDisplayName = selectedProfile?.displayName,
                        registrationInviteCode = registrationInviteCode,
                        registrationOpen = selectedProfile
                            ?.let(serverProfileRepository::registrationMode) == "open",
                        requireFreshLogin =
                            selectedProfile?.instanceId == requireFreshLoginForInstanceId,
                        onFreshLoginRequirementHandled = { requireFreshLoginForInstanceId = null },
                        adminEntryEnabled = true,
                        openMapOnSignIn = activeProfile == null,
                        onOpenFriends = { profile ->
                            activeProfile = profile
                            nav.navigate("friends") { launchSingleTop = true }
                        },
                        onOpenMap = { profile ->
                            activeProfile = profile
                            nav.navigate("map") { launchSingleTop = true }
                        },
                        onOpenHistory = { profile ->
                            activeProfile = profile
                            nav.navigate("history") { launchSingleTop = true }
                        },
                        onOpenPlaces = { profile ->
                            activeProfile = profile
                            nav.navigate("places") { launchSingleTop = true }
                        },
                        onOpenSafety = { profile ->
                            activeProfile = profile
                            nav.navigate("safety") { launchSingleTop = true }
                        },
                        onOpenDevices = { profile ->
                            activeProfile = profile
                            nav.navigate("devices") { launchSingleTop = true }
                        },
                        onOpenAdmin = { profile ->
                            activeProfile = profile
                            nav.navigate("admin") { launchSingleTop = true }
                        },
                        onOpenAbout = { profile ->
                            activeProfile = profile
                            nav.navigate("about") { launchSingleTop = true }
                        },
                        onOpenInvitations = { profile ->
                            activeProfile = profile
                            nav.navigate("invitations") { launchSingleTop = true }
                        },
                        onSessionAvailable = { profile ->
                            registrationInviteCode = null
                            val activity = context as? Activity
                            val server = selectedServer
                            if (activity != null && server != null) {
                                scope.launch {
                                    runCatching {
                                        pushCoordinator.register(activity, server, profile)
                                    }
                                }
                            }
                        },
                        onBeforeLogout = { profile ->
                            val server = selectedServer
                            if (server != null) {
                                pushCoordinator.unregister(
                                    context = context,
                                    server = server,
                                    userId = profile.id,
                                    deviceId = deviceRepository.currentDeviceId(server, profile.id),
                                )
                            }
                        },
                        onClearAuthenticatedProfile = {
                            registrationInviteCode = null
                            clearActiveLocationScope()
                        },
                        resetLink = pendingResetLink,
                        onResetLinkHandled = { pendingResetLink = null },
                        deviceLink = pendingDeviceLink,
                        onDeviceLinkHandled = { pendingDeviceLink = null },
                    ) {
                        clearActiveLocationScope()
                        nav.popBackStack()
                    }
                }
                composable("friends") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        FriendsPage(
                            server = server,
                            profile = profile,
                            repository = socialRepository,
                            onBack = { nav.popBackStack() },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.login_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                activeProfile = null
                                nav.navigate("login") { popUpTo("friends") { inclusive = true } }
                            },
                        )
                    }
                }
                composable("admin") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        AdminAccessPage(
                            server = server,
                            profile = profile,
                            repository = authRepository,
                            overviewReader = adminOverviewReader,
                            usersReader = adminUsersReader,
                            servicesReader = adminServicesReader,
                            auditReader = adminAuditReader,
                            devicesReader = adminDevicesReader,
                            onBack = { nav.popBackStack() },
                            onSessionExpired = {
                                activeProfile = null
                                if (!nav.popBackStack("login", inclusive = false)) {
                                    nav.navigate("login") { launchSingleTop = true }
                                }
                            },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.admin_title,
                            notice = R.string.admin_access_denied,
                            action = R.string.back,
                            onClick = {
                                activeProfile = null
                                nav.navigate("login") {
                                    popUpTo("admin") { inclusive = true }
                                    launchSingleTop = true
                                }
                            },
                        )
                    }
                }
                composable("map") {
                    val route = activeProfile?.let { profile ->
                        selectedServer?.let { server -> profile to server }
                    }
                    if (route != null) {
                        val (profile, server) = route
                        LocationHomePage(
                            server = server,
                            mapsApiKeyConfigured = BuildConfig.MAPS_API_KEY_CONFIGURED,
                            profile = profile,
                            locationSource = locationRepository,
                            socialRepository = socialRepository,
                            deviceRepository = deviceRepository,
                            realtimeClient = realtimeClient,
                            onOpenPlaces = { nav.navigate("places") { launchSingleTop = true } },
                            onOpenSafety = { nav.navigate("safety") { launchSingleTop = true } },
                            onOpenDevices = { nav.navigate("devices") { launchSingleTop = true } },
                            onOpenHistory = { nav.navigate("history") { launchSingleTop = true } },
                            onSessionExpired = {
                                clearActiveLocationScope()
                                if (!nav.popBackStack("login", inclusive = false)) {
                                    nav.navigate("login") { launchSingleTop = true }
                                }
                            },
                            onCancelRequests = {
                                scope.launch {
                                    locationRepository.cancel(server)
                                    deviceRepository.cancel(server)
                                }
                            },
                            onBack = { nav.popBackStack() },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.location_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                clearActiveLocationScope()
                                nav.navigate("login") {
                                    popUpTo("map") { inclusive = true }
                                    launchSingleTop = true
                                }
                            },
                        )
                    }
                }
                composable("places") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        PlacesPage(
                            server = server,
                            profile = profile,
                            repository = placeRepository,
                            socialRepository = socialRepository,
                            onSessionExpired = {
                                clearActiveLocationScope()
                                if (!nav.popBackStack("login", inclusive = false)) {
                                    nav.navigate("login") { launchSingleTop = true }
                                }
                            },
                            onBack = { nav.popBackStack() },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.m5_places_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                clearActiveLocationScope()
                                nav.navigate("login") {
                                    popUpTo("places") { inclusive = true }
                                    launchSingleTop = true
                                }
                            },
                        )
                    }
                }
                composable("safety") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        SafetyPage(
                            server = server,
                            profile = profile,
                            notificationRepository = notificationRepository,
                            socialRepository = socialRepository,
                            realtimeClient = realtimeClient,
                            onSessionExpired = {
                                clearActiveLocationScope()
                                if (!nav.popBackStack("login", inclusive = false)) {
                                    nav.navigate("login") { launchSingleTop = true }
                                }
                            },
                            onBack = { nav.popBackStack() },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.m5_safety_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                clearActiveLocationScope()
                                nav.navigate("login") {
                                    popUpTo("safety") { inclusive = true }
                                    launchSingleTop = true
                                }
                            },
                        )
                    }
                }
                composable("history") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        HistoryPage(
                            server = server,
                            profile = profile,
                            repository = historyRepository,
                            onSessionExpired = {
                                clearActiveLocationScope()
                                if (!nav.popBackStack("login", inclusive = false)) {
                                    nav.navigate("login") { launchSingleTop = true }
                                }
                            },
                            onBack = {
                                historyRepository.cancel(server)
                                nav.popBackStack()
                            },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.history_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                selectedServer?.let(historyRepository::cancel)
                                nav.popBackStack()
                            },
                        )
                    }
                }
                composable("devices") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        DeviceSettingsPage(
                            server = server,
                            profile = profile,
                            repository = deviceRepository,
                            onCurrentDeviceChanged = { device ->
                                if (!device.isPrimary || device.status != "active") {
                                    LocationTrackingService.stop(context)
                                } else {
                                    LocationTrackingService.updateBatterySharing(context, device.batteryShared)
                                }
                            },
                            onBack = {
                                scope.launch { deviceRepository.cancel(server) }
                                nav.popBackStack()
                            },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.location_device_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = { nav.popBackStack() },
                        )
                    }
                }
                composable("invitations") {
                    val profile = activeProfile
                    val server = selectedServer
                    if (profile != null && server != null) {
                        InvitePage(
                            server = server,
                            profile = profile,
                            repository = invitationRepository,
                            onBack = { nav.popBackStack() },
                        )
                    } else {
                        BootstrapPage(
                            title = R.string.login_title,
                            notice = R.string.login_server_required,
                            action = R.string.back,
                            onClick = {
                                activeProfile = null
                                nav.navigate("login") { popUpTo("invitations") { inclusive = true } }
                            },
                        )
                    }
                }
                composable("about") {
                    AboutPage(onBack = { nav.popBackStack() })
                }
                }
            }
        }
    }
}

@Composable
internal fun OrbitMainNavigation(
    currentRoute: String?,
    onSelect: (String) -> Unit,
) {
    NavigationBar(
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
        modifier = Modifier.testTag("main-navigation"),
    ) {
        orbitMainTabs.forEach { tab ->
            NavigationBarItem(
                selected = currentRoute == tab.route,
                onClick = { onSelect(tab.route) },
                icon = {
                    Icon(
                        imageVector = tab.icon,
                        contentDescription = stringResource(tab.label),
                    )
                },
                label = { Text(stringResource(tab.label)) },
                modifier = Modifier.testTag("nav-${tab.route}"),
            )
        }
    }
}

@Composable
private fun BootstrapPage(
    title: Int,
    notice: Int,
    action: Int,
    onClick: () -> Unit,
    secondaryAction: Int? = null,
    onSecondaryClick: () -> Unit = {},
) {
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = onClick,
        )
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            OrbitCard(modifier = Modifier.fillMaxWidth()) {
                OrbitEmptyState(
                    title = stringResource(title),
                    description = stringResource(notice),
                    action = {
                        OrbitButton(
                            text = stringResource(action),
                            onClick = onClick,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    },
                )
            }
            if (secondaryAction != null) {
                OrbitButton(
                    text = stringResource(secondaryAction),
                    onClick = onSecondaryClick,
                    modifier = Modifier.fillMaxWidth(),
                    style = OrbitButtonStyle.Secondary,
                )
            }
        }
    }
}
