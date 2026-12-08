package dev.orbit.selfhosted.feature.location

import android.os.ParcelFileDescriptor
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.DeviceRegistrationRequest
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.RegisteredDevice
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import dev.orbit.selfhosted.core.device.DevicePreferencesUpdate
import dev.orbit.selfhosted.core.device.DeviceRemote
import dev.orbit.selfhosted.core.device.DeviceRemoteOperation
import dev.orbit.selfhosted.core.device.DeviceRepository
import dev.orbit.selfhosted.core.device.RegisteredDeviceInfo
import dev.orbit.selfhosted.core.design.OrbitTheme
import dev.orbit.selfhosted.core.location.LocationSnapshot
import dev.orbit.selfhosted.core.location.LocationSnapshotSource
import dev.orbit.selfhosted.core.realtime.RealtimeConnection
import dev.orbit.selfhosted.core.realtime.RealtimeConnectionState
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialRemote
import dev.orbit.selfhosted.core.social.SocialRemoteOperation
import dev.orbit.selfhosted.core.social.SocialRepository
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LocationGuidanceScreenshotTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun captureLocationConsentGuidance() = runBlocking {
        val auth = AuthRepository(
            remote = GuidanceAuthRemote(PROFILE),
            tokenStore = GuidanceTokenStore(),
            installationId = InstallationIdProvider { DEVICE_ID },
        )
        assertTrue(
            auth.login(SERVER, "synthetic@example.invalid", "synthetic-password") is
                AuthSessionState.SignedIn,
        )
        val devices = DeviceRepository(
            authRepository = auth,
            remote = GuidanceDeviceRemote(),
            installationId = InstallationIdProvider { DEVICE_ID },
        )
        val social = SocialRepository(auth, GuidanceSocialRemote())

        compose.setContent {
            OrbitTheme {
                Surface(Modifier.fillMaxSize()) {
                    LocationHomePage(
                        server = SERVER,
                        profile = PROFILE,
                        locationSource = EmptyLocationSource(),
                        socialRepository = social,
                        deviceRepository = devices,
                        realtimeClient = GuidanceRealtimeConnection(),
                        onOpenPlaces = {},
                        onOpenSafety = {},
                        onOpenDevices = {},
                        onOpenHistory = {},
                        onSessionExpired = {},
                        onCancelRequests = {},
                        onBack = {},
                        mapsApiKeyConfigured = false,
                    )
                }
            }
        }

        compose.waitUntil(10_000) {
            compose.onAllNodesWithTag("location-empty").fetchSemanticsNodes().isNotEmpty()
        }
        captureIfRequested("orbit-location-home.png")
        compose.onNodeWithTag("location-tracking-toggle").performClick()
        compose.onNodeWithTag("location-consent-accept").assertIsDisplayed()
        captureIfRequested("orbit-guidance-consent.png")
    }

    @Test
    fun captureBatteryOptimizationGuidance() {
        compose.setContent {
            OrbitTheme {
                Surface(Modifier.fillMaxSize()) {
                    LocationGuidanceDialogs(
                        context = LocalContext.current,
                        showBatteryOptimizationGuidance = true,
                        showPermissionRecovery = false,
                        onDismissBatteryOptimization = {},
                        onOpenBatteryOptimizationSettings = {},
                        onContinueWithoutBatteryOptimization = {},
                        onDismissPermissionRecovery = {},
                        onRequestLocationPermission = {},
                        onOpenApplicationSettings = {},
                    )
                }
            }
        }
        captureIfRequested("orbit-guidance-battery.png")
    }

    @Test
    fun capturePermissionRecoveryGuidance() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        compose.setContent {
            OrbitTheme {
                Surface(Modifier.fillMaxSize()) {
                    LocationGuidanceDialogs(
                        context = context,
                        showBatteryOptimizationGuidance = false,
                        showPermissionRecovery = true,
                        onDismissBatteryOptimization = {},
                        onOpenBatteryOptimizationSettings = {},
                        onContinueWithoutBatteryOptimization = {},
                        onDismissPermissionRecovery = {},
                        onRequestLocationPermission = {},
                        onOpenApplicationSettings = {},
                    )
                }
            }
        }
        captureIfRequested("orbit-guidance-permission-recovery.png")
    }

    @Test
    fun captureDeviceSettings() = runBlocking {
        val auth = AuthRepository(
            remote = GuidanceAuthRemote(PROFILE),
            tokenStore = GuidanceTokenStore(),
            installationId = InstallationIdProvider { DEVICE_ID },
        )
        assertTrue(
            auth.login(SERVER, "synthetic@example.invalid", "synthetic-password") is
                AuthSessionState.SignedIn,
        )
        val devices = DeviceRepository(
            authRepository = auth,
            remote = GuidanceDeviceRemote(),
            installationId = InstallationIdProvider { DEVICE_ID },
        )

        compose.setContent {
            OrbitTheme {
                Surface(Modifier.fillMaxSize()) {
                    DeviceSettingsPage(
                        server = SERVER,
                        profile = PROFILE,
                        repository = devices,
                        onCurrentDeviceChanged = {},
                        onBack = {},
                    )
                }
            }
        }

        compose.waitUntil(10_000) {
            compose.onAllNodesWithTag("device-$DEVICE_ID").fetchSemanticsNodes().isNotEmpty()
        }
        captureIfRequested("orbit-devices.png")
    }

    private fun captureIfRequested(fileName: String) {
        if (InstrumentationRegistry.getArguments().getString("captureOrbitUi") != "true") return
        compose.waitForIdle()
        Thread.sleep(1_000)
        InstrumentationRegistry.getInstrumentation().uiAutomation
            .executeShellCommand("screencap -p /sdcard/$fileName")
            .use { descriptor: ParcelFileDescriptor ->
                ParcelFileDescriptor.AutoCloseInputStream(descriptor).readBytes()
            }
    }

    private class EmptyLocationSource : LocationSnapshotSource {
        override suspend fun loadSnapshot(
            context: AuthServerContext,
            expectedUserId: String,
        ): LocationSnapshot = LocationSnapshot(ownLocation = null, friends = emptyList())
    }

    private class GuidanceRealtimeConnection : RealtimeConnection {
        override suspend fun runReconnecting(
            context: AuthServerContext,
            expectedUserId: String,
            onState: (RealtimeConnectionState) -> Unit,
            onSnapshotInvalidated: () -> Unit,
            onNotificationInvalidated: () -> Unit,
            onOwnerLocationUnavailable: (String) -> Unit,
        ) {
            onState(RealtimeConnectionState.CONNECTED)
            awaitCancellation()
        }
    }

    private class GuidanceDeviceRemote : DeviceRemote {
        override fun beginOperation(context: AuthServerContext) = DeviceRemoteOperation(context, 0)

        override fun cancel(context: AuthServerContext) = Unit

        override fun list(operation: DeviceRemoteOperation, accessToken: String) =
            listOf(
                RegisteredDeviceInfo(
                    id = DEVICE_ID,
                    name = "Synthetic device",
                    platform = "android",
                    appVersion = "test",
                    isPrimary = true,
                    status = "active",
                    lastSeenAt = null,
                    batteryPercent = null,
                    batteryShared = false,
                ),
            )

        override fun update(
            operation: DeviceRemoteOperation,
            accessToken: String,
            deviceId: String,
            update: DevicePreferencesUpdate,
        ): RegisteredDeviceInfo = list(operation, accessToken).single()

        override fun revoke(
            operation: DeviceRemoteOperation,
            accessToken: String,
            deviceId: String,
        ) = Unit
    }

    private class GuidanceSocialRemote : SocialRemote {
        override fun beginOperation(context: AuthServerContext) = SocialRemoteOperation(context, 0)

        override fun cancel(context: AuthServerContext) = Unit

        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) =
            emptyList<Friendship>()

        override fun invite(operation: SocialRemoteOperation, accessToken: String, addresseeId: String) =
            throw UnsupportedOperationException()

        override fun accept(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            throw UnsupportedOperationException()

        override fun decline(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            throw UnsupportedOperationException()

        override fun block(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            throw UnsupportedOperationException()

        override fun remove(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) = Unit

        override fun listGrants(operation: SocialRemoteOperation, accessToken: String) =
            emptyList<SharingGrant>()

        override fun putGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
            update: SharingGrantUpdate,
        ): SharingGrant = throw UnsupportedOperationException()

        override fun revokeGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
        ) = Unit
    }

    private class GuidanceAuthRemote(
        private val profile: AuthenticatedProfile,
    ) : AuthRemote {
        override fun login(context: AuthServerContext, email: String, password: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)

        override fun currentUser(context: AuthServerContext, accessToken: String) = profile

        override fun refresh(context: AuthServerContext, refreshToken: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)

        override fun logout(context: AuthServerContext, accessToken: String) = Unit

        override fun registerDevice(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            request: DeviceRegistrationRequest,
        ) = RegisteredDevice(request.deviceId, "active")
    }

    private class GuidanceTokenStore : AuthTokenStore {
        private val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String) =
            active[Triple(instanceId, canonicalBaseUrl, deviceId)]

        override fun read(scope: AuthScope) = sessions[scope]

        override fun save(scope: AuthScope, session: StoredAuthSession) {
            sessions[scope] = session
        }

        override fun activate(scope: AuthScope) {
            active[Triple(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)] = scope.userId
        }

        override fun clear(scope: AuthScope) {
            sessions.remove(scope)
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            active.remove(Triple(instanceId, canonicalBaseUrl, deviceId))
        }
    }

    private companion object {
        const val USER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = USER_ID,
            baseUrl = "https://orbit.example.invalid",
            apiBasePath = "/api/v1",
        )
        val PROFILE = AuthenticatedProfile(USER_ID, "Synthetic viewer", "user")
    }
}
