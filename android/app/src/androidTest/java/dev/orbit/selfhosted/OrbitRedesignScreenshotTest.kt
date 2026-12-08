package dev.orbit.selfhosted

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRemoteOperation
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
import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.LocationSnapshot
import dev.orbit.selfhosted.core.location.LocationSnapshotSource
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import dev.orbit.selfhosted.core.realtime.RealtimeConnection
import dev.orbit.selfhosted.core.realtime.RealtimeConnectionState
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialRemote
import dev.orbit.selfhosted.core.social.SocialRemoteOperation
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.feature.location.DeviceSettingsPage
import dev.orbit.selfhosted.feature.location.LocationConsentSheet
import dev.orbit.selfhosted.feature.location.LocationHomePage
import java.time.Instant
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Renders the redesigned screens that no feature test covers with synthetic data only
 * (fictional names, fictional coordinates) and saves screenshots when
 * `captureOrbitUi=true`. Without that argument it only checks the screens render.
 */
@RunWith(AndroidJUnit4::class)
class OrbitRedesignScreenshotTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun mapHomeListsPeopleAndExpandsDetails() = runBlocking {
        val auth = signedInAuth()
        val now = Instant.now()
        val snapshot = LocationSnapshot(
            ownLocation = location(OWNER_ID, now.minusSeconds(20), LocationMotionState.STATIONARY, battery = 82),
            friends = listOf(
                location(FRIEND_A, now.minusSeconds(8), LocationMotionState.MOVING, speed = 14.5, battery = 64),
                location(
                    FRIEND_B,
                    now.minusSeconds(95),
                    LocationMotionState.STATIONARY,
                    place = PlaceSummary(PLACE_ID, "Home", "home"),
                    battery = 41,
                    charging = true,
                ),
                location(
                    FRIEND_C,
                    now.minusSeconds(3 * 3_600),
                    LocationMotionState.UNKNOWN,
                    freshness = LocationFreshness.OFFLINE,
                ),
            ),
        )
        compose.setContent {
            MainScaffold("map") {
                LocationHomePage(
                    server = SERVER,
                    profile = PROFILE,
                    locationSource = StaticSnapshot(snapshot),
                    socialRepository = SocialRepository(auth, FakeSocialRemote()),
                    deviceRepository = DeviceRepository(auth, FakeDeviceRemote(), InstallationIdProvider { DEVICE_ID }),
                    realtimeClient = ConnectedRealtime(),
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
        compose.waitUntil(10_000) {
            compose.onAllNodesWithTag("location-marker-$FRIEND_C").fetchSemanticsNodes().isNotEmpty()
        }
        captureOrbitUiIfRequested(compose, "orbit-map-home.png")
        compose.onNodeWithTag("location-marker-$FRIEND_B").performScrollTo().performClick()
        compose.onNodeWithTag("current-place-name").assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-map-person.png")
    }

    @Test
    fun locationConsentSheet() {
        compose.setContent {
            OrbitScreenshotFrame {
                LocationConsentSheet(onDismiss = {}, onAccept = {})
            }
        }
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("location-consent-accept").fetchSemanticsNodes().isNotEmpty()
        }
        captureOrbitUiIfRequested(compose, "orbit-location-consent.png")
    }

    @Test
    fun deviceSettingsListsDevices() = runBlocking {
        val auth = signedInAuth()
        compose.setContent {
            OrbitScreenshotFrame {
                DeviceSettingsPage(
                    server = SERVER,
                    profile = PROFILE,
                    repository = DeviceRepository(auth, FakeDeviceRemote(), InstallationIdProvider { DEVICE_ID }),
                    onCurrentDeviceChanged = {},
                    onBack = {},
                )
            }
        }
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("device-$OTHER_DEVICE_ID").fetchSemanticsNodes().isNotEmpty()
        }
        captureOrbitUiIfRequested(compose, "orbit-devices-page.png")
    }

    @Composable
    private fun MainScaffold(route: String, content: @Composable () -> Unit) {
        OrbitScreenshotFrame {
            Scaffold(bottomBar = { OrbitMainNavigation(currentRoute = route, onSelect = {}) }) { padding ->
                Box(Modifier.fillMaxSize().padding(padding)) { content() }
            }
        }
    }

    private suspend fun signedInAuth(): AuthRepository {
        val auth = AuthRepository(
            remote = FakeAuthRemote(),
            tokenStore = FakeTokenStore(),
            installationId = InstallationIdProvider { DEVICE_ID },
            nowMillis = { System.currentTimeMillis() },
        )
        assertTrue(auth.login(SERVER, "viewer@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        return auth
    }

    private fun location(
        ownerId: String,
        at: Instant,
        motion: LocationMotionState,
        speed: Double? = null,
        place: PlaceSummary? = null,
        battery: Int? = null,
        charging: Boolean? = null,
        freshness: LocationFreshness = LocationFreshness.FRESH,
    ) = VisibleLocation(
        ownerId = ownerId,
        latitude = 51.5 + ownerId.hashCode() % 100 / 10_000.0,
        longitude = -0.12,
        accuracyMeters = 12.0,
        recordedAt = at,
        freshness = freshness,
        motionState = motion,
        lastReportedAt = at,
        speedKph = speed,
        batteryPercent = battery,
        isCharging = charging,
        currentPlace = place,
    )

    private class StaticSnapshot(private val snapshot: LocationSnapshot) : LocationSnapshotSource {
        override suspend fun loadSnapshot(context: AuthServerContext, expectedUserId: String) = snapshot
    }

    private class ConnectedRealtime : RealtimeConnection {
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

    private class FakeAuthRemote : AuthRemote {
        override fun login(context: AuthServerContext, email: String, password: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)
        override fun currentUser(context: AuthServerContext, accessToken: String) = PROFILE
        override fun refresh(context: AuthServerContext, refreshToken: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)
        override fun logout(context: AuthServerContext, accessToken: String) = Unit
        override fun registerDevice(
            operation: AuthRemoteOperation,
            accessToken: String,
            request: DeviceRegistrationRequest,
        ) = RegisteredDevice(request.deviceId, "active")
        override fun cancel(context: AuthServerContext) = Unit
    }

    private class FakeTokenStore : AuthTokenStore {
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

    private class FakeSocialRemote : SocialRemote {
        private var generation = 0L
        override fun beginOperation(context: AuthServerContext) = SocialRemoteOperation(context, generation++)
        override fun cancel(context: AuthServerContext) = Unit
        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) =
            listOf(FRIEND_A to "Alex Chen", FRIEND_B to "Mina Lee", FRIEND_C to "Sam Park")
                .mapIndexed { index, (id, name) ->
                    Friendship(
                        id = "f0000000-0000-4000-8000-00000000000$index",
                        requesterId = OWNER_ID,
                        addresseeId = id,
                        status = "accepted",
                        displayName = name,
                    )
                }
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
            listOf(FRIEND_A, FRIEND_B, FRIEND_C).map { friendId ->
                SharingGrant(
                    ownerId = friendId,
                    viewerId = OWNER_ID,
                    status = "active",
                    revision = 1,
                    canViewLatest = true,
                    canViewBattery = true,
                    canViewHistory = false,
                    canReceiveGeofence = false,
                    canViewPlace = true,
                    viewerDisplayName = "Jordan Wu",
                )
            }
        override fun putGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
            update: SharingGrantUpdate,
        ): SharingGrant = throw UnsupportedOperationException()
        override fun revokeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String) = Unit
    }

    private class FakeDeviceRemote : DeviceRemote {
        private var generation = 0L
        override fun beginOperation(context: AuthServerContext) = DeviceRemoteOperation(context, generation++)
        override fun cancel(context: AuthServerContext) = Unit
        override fun list(operation: DeviceRemoteOperation, accessToken: String) = listOf(
            RegisteredDeviceInfo(
                id = DEVICE_ID,
                name = "Pixel 9",
                platform = "android",
                appVersion = "0.4.0",
                isPrimary = true,
                status = "active",
                lastSeenAt = Instant.now().minusSeconds(30),
                batteryPercent = 82,
                batteryShared = true,
            ),
            RegisteredDeviceInfo(
                id = OTHER_DEVICE_ID,
                name = "Galaxy Tab",
                platform = "android",
                appVersion = "0.3.2",
                isPrimary = false,
                status = "active",
                lastSeenAt = Instant.now().minusSeconds(4 * 86_400),
                batteryPercent = null,
                batteryShared = false,
            ),
        )
        override fun update(
            operation: DeviceRemoteOperation,
            accessToken: String,
            deviceId: String,
            update: DevicePreferencesUpdate,
        ): RegisteredDeviceInfo = throw UnsupportedOperationException()
        override fun revoke(operation: DeviceRemoteOperation, accessToken: String, deviceId: String) = Unit
    }

    private companion object {
        const val OWNER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val FRIEND_A = "e07ee0b4-c4db-46d5-b744-903b71a703d2"
        const val FRIEND_B = "e07ee0b4-c4db-46d5-b744-903b71a703d3"
        const val FRIEND_C = "e07ee0b4-c4db-46d5-b744-903b71a703d4"
        const val PLACE_ID = "d124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        const val OTHER_DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b4"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = OWNER_ID,
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val PROFILE = AuthenticatedProfile(OWNER_ID, "Jordan Wu", "user")
    }
}
