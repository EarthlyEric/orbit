package dev.orbit.selfhosted.feature.location

import android.os.ParcelFileDescriptor
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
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
import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.LocationSnapshot
import dev.orbit.selfhosted.core.location.LocationSnapshotSource
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import dev.orbit.selfhosted.core.realtime.RealtimeConnection
import dev.orbit.selfhosted.core.realtime.RealtimeConnectionState
import dev.orbit.selfhosted.core.realtime.RealtimeProtocol
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialRemote
import dev.orbit.selfhosted.core.social.SocialRemoteOperation
import dev.orbit.selfhosted.core.social.SocialRepository
import java.time.Instant
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LocationHomePageRevocationTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun sharingRevokedDuringRefreshImmediatelyRemovesOwnerAndRejectsStaleSnapshot() =
        runRevocationRace("sharing.revoked")

    @Test
    fun locationRemovedDuringRefreshImmediatelyRemovesOwnerAndRejectsStaleSnapshot() =
        runRevocationRace("location.removed")

    private fun runRevocationRace(eventType: String) = runBlocking {
        val captureUi = eventType == "sharing.revoked" &&
            InstrumentationRegistry.getArguments().getString("captureOrbitUi") == "true"
        val auth = AuthRepository(
            remote = FakeAuthRemote(PROFILE),
            tokenStore = FakeTokenStore(),
            installationId = InstallationIdProvider { DEVICE_ID },
            nowMillis = { TEST_NOW.toEpochMilli() },
        )
        assertTrue(
            auth.login(SERVER, "viewer@example.invalid", "synthetic password") is
                AuthSessionState.SignedIn,
        )

        val authorizedSnapshot = snapshotWithFriendPlace()
        val staleSnapshot = snapshotWithFriendPlace()
        val currentSnapshot = LocationSnapshot(ownLocation = null, friends = emptyList())
        val locationSource = GatedLocationSnapshotSource(
            initialSnapshot = authorizedSnapshot,
            staleSnapshot = staleSnapshot,
            currentSnapshot = currentSnapshot,
        )
        val realtime = FakeRealtimeConnection()
        val social = SocialRepository(auth, FakeSocialRemote())
        val devices = DeviceRepository(
            authRepository = auth,
            remote = FakeDeviceRemote(),
            installationId = InstallationIdProvider { DEVICE_ID },
        )

        compose.setContent {
            val content: @androidx.compose.runtime.Composable () -> Unit = {
                LocationHomePage(
                    server = SERVER,
                    profile = PROFILE,
                    locationSource = locationSource,
                    socialRepository = social,
                    deviceRepository = devices,
                    realtimeClient = realtime,
                    onOpenPlaces = {},
                    onOpenSafety = {},
                    onOpenDevices = {},
                    onOpenHistory = {},
                    onSessionExpired = {},
                    onCancelRequests = {},
                    onBack = {},
                    mapsApiKeyConfigured = captureUi,
                )
            }
            if (captureUi) {
                OrbitTheme {
                    Surface(Modifier.fillMaxSize()) { content() }
                }
            } else {
                content()
            }
        }

        if (captureUi) {
            compose.onNodeWithTag("google-maps-disclosure-accept")
                .performClick()
            compose.waitUntil(20_000) {
                compose.onAllNodesWithTag("location-map").fetchSemanticsNodes().isNotEmpty()
            }
            captureUi("orbit-map-background.png", waitMillis = 3_000)
        }
        compose.waitUntil(10_000) {
            locationSource.loadCount.get() == 1 &&
                compose.onAllNodesWithTag("location-marker-$FRIEND_ID")
                    .fetchSemanticsNodes().isNotEmpty() &&
                realtime.connectionReady.isCompleted
        }
        compose.onNodeWithTag("location-marker-$FRIEND_ID")
            .performScrollTo()
            .performClick()
        compose.onNodeWithTag("current-place-name").assertIsDisplayed()
        if (captureUi) {
            captureUi("orbit-map-first.png", waitMillis = 2_000)
            compose.onNodeWithTag("selected-location-details").performScrollTo()
            captureUi("orbit-map-details.png")
        }

        compose.onNodeWithTag("location-refresh").performClick()
        compose.waitUntil(10_000) {
            locationSource.loadCount.get() == 2 &&
                locationSource.staleLoadStarted.isCompleted
        }

        compose.runOnIdle {
            assertTrue(realtime.dispatchValidOwnerUnavailable(eventType))
        }
        compose.waitForIdle()
        assertOwnerAndPlaceHidden()

        compose.runOnIdle {
            assertTrue(locationSource.releaseStaleSnapshot.complete(staleSnapshot))
        }
        compose.waitUntil(10_000) {
            locationSource.loadCount.get() == 3 &&
                locationSource.retryLoadStarted.isCompleted
        }
        // The stale response has completed, but the revision-guarded retry is still blocked.
        assertOwnerAndPlaceHidden()

        compose.runOnIdle {
            assertTrue(locationSource.releaseCurrentSnapshot.complete(currentSnapshot))
        }
        compose.waitUntil(10_000) {
            locationSource.loadCount.get() == 3 &&
                compose.onAllNodesWithTag("location-empty").fetchSemanticsNodes().isNotEmpty()
        }
        assertOwnerAndPlaceHidden()
    }

    private fun assertOwnerAndPlaceHidden() {
        compose.onAllNodesWithTag("location-marker-$FRIEND_ID").assertCountEquals(0)
        compose.onAllNodesWithTag("current-place-name").assertCountEquals(0)
        compose.onAllNodesWithTag("selected-location-details").assertCountEquals(0)
    }

    private fun captureUi(fileName: String, waitMillis: Long = 2_000) {
        compose.waitForIdle()
        Thread.sleep(waitMillis)
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.uiAutomation.executeShellCommand(
            "screencap -p /sdcard/$fileName",
        ).use { descriptor: ParcelFileDescriptor ->
            ParcelFileDescriptor.AutoCloseInputStream(descriptor).readBytes()
        }
    }

    private fun snapshotWithFriendPlace(): LocationSnapshot {
        val timestamp = Instant.now()
        val friend = VisibleLocation(
            ownerId = FRIEND_ID,
            latitude = 51.5,
            longitude = -0.12,
            accuracyMeters = 5.0,
            recordedAt = timestamp,
            freshness = LocationFreshness.FRESH,
            motionState = LocationMotionState.STATIONARY,
            lastReportedAt = timestamp,
            speedKph = null,
            batteryPercent = null,
            isCharging = null,
            currentPlace = PlaceSummary(
                id = PLACE_ID,
                name = "Synthetic Home",
                iconKey = "home",
            ),
        )
        return LocationSnapshot(ownLocation = null, friends = listOf(friend))
    }

    private class GatedLocationSnapshotSource(
        private val initialSnapshot: LocationSnapshot,
        private val staleSnapshot: LocationSnapshot,
        private val currentSnapshot: LocationSnapshot,
    ) : LocationSnapshotSource {
        val loadCount = AtomicInteger()
        val staleLoadStarted = CompletableDeferred<Unit>()
        val releaseStaleSnapshot = CompletableDeferred<LocationSnapshot>()
        val retryLoadStarted = CompletableDeferred<Unit>()
        val releaseCurrentSnapshot = CompletableDeferred<LocationSnapshot>()

        override suspend fun loadSnapshot(
            context: AuthServerContext,
            expectedUserId: String,
        ): LocationSnapshot = when (loadCount.incrementAndGet()) {
            1 -> initialSnapshot
            2 -> {
                staleLoadStarted.complete(Unit)
                releaseStaleSnapshot.await()
            }
            3 -> {
                retryLoadStarted.complete(Unit)
                releaseCurrentSnapshot.await()
            }
            else -> error("Unexpected extra location snapshot request")
        }
    }

    private class FakeRealtimeConnection : RealtimeConnection {
        val connectionReady = CompletableDeferred<Unit>()
        private var onOwnerLocationUnavailable: ((String) -> Unit)? = null
        private var onSnapshotInvalidated: (() -> Unit)? = null

        override suspend fun runReconnecting(
            context: AuthServerContext,
            expectedUserId: String,
            onState: (RealtimeConnectionState) -> Unit,
            onSnapshotInvalidated: () -> Unit,
            onNotificationInvalidated: () -> Unit,
            onOwnerLocationUnavailable: (String) -> Unit,
        ) {
            this.onOwnerLocationUnavailable = onOwnerLocationUnavailable
            this.onSnapshotInvalidated = onSnapshotInvalidated
            onState(RealtimeConnectionState.CONNECTED)
            connectionReady.complete(Unit)
            try {
                awaitCancellation()
            } finally {
                this.onOwnerLocationUnavailable = null
                this.onSnapshotInvalidated = null
            }
        }

        fun dispatchValidOwnerUnavailable(eventType: String): Boolean {
            val ownerCallback = checkNotNull(onOwnerLocationUnavailable)
            val invalidationCallback = checkNotNull(onSnapshotInvalidated)
            val fields = if (eventType == "sharing.revoked") {
                setOf("owner_id", "grant_revision")
            } else {
                setOf("owner_id")
            }
            return RealtimeProtocol.dispatchOwnerUnavailableEvent(
                eventType = eventType,
                fields = fields,
                ownerId = FRIEND_ID,
                grantRevision = if (eventType == "sharing.revoked") 7L else null,
                onOwnerLocationUnavailable = ownerCallback,
                onSnapshotInvalidated = invalidationCallback,
            )
        }
    }

    private class FakeAuthRemote(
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

        override fun cancel(context: AuthServerContext) = Unit
    }

    private class FakeTokenStore : AuthTokenStore {
        private val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()

        override fun activeUserId(
            instanceId: String,
            canonicalBaseUrl: String,
            deviceId: String,
        ): String? = active[Triple(instanceId, canonicalBaseUrl, deviceId)]

        override fun read(scope: AuthScope): StoredAuthSession? = sessions[scope]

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

        override fun beginOperation(context: AuthServerContext) =
            SocialRemoteOperation(context, generation++)

        override fun cancel(context: AuthServerContext) = Unit

        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) = listOf(
            Friendship(
                id = FRIENDSHIP_ID,
                requesterId = PROFILE.id,
                addresseeId = FRIEND_ID,
                status = "accepted",
                displayName = "Synthetic friend",
            ),
        )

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
            listOf(
                SharingGrant(
                    ownerId = FRIEND_ID,
                    viewerId = PROFILE.id,
                    status = "active",
                    revision = 7,
                    canViewLatest = true,
                    canViewBattery = false,
                    canViewHistory = false,
                    canReceiveGeofence = false,
                    canViewPlace = true,
                    viewerDisplayName = "Synthetic viewer",
                ),
            )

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

        override fun beginOperation(context: AuthServerContext) =
            DeviceRemoteOperation(context, generation++)

        override fun cancel(context: AuthServerContext) = Unit

        override fun list(operation: DeviceRemoteOperation, accessToken: String) =
            emptyList<RegisteredDeviceInfo>()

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
        const val FRIEND_ID = "e07ee0b4-c4db-46d5-b744-903b71a703d2"
        const val FRIENDSHIP_ID = "f124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val PLACE_ID = "d124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val TEST_NOW: Instant = Instant.parse("2026-11-26T12:00:00Z")
        val SERVER = AuthServerContext(
            instanceId = OWNER_ID,
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val PROFILE = AuthenticatedProfile(OWNER_ID, "Synthetic viewer", "user")
    }
}
