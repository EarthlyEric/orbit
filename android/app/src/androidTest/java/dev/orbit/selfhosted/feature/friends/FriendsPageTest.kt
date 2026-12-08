package dev.orbit.selfhosted.feature.friends

import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialRemote
import dev.orbit.selfhosted.core.social.SocialRemoteOperation
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.captureOrbitUiIfRequested
import dev.orbit.selfhosted.OrbitScreenshotFrame
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class FriendsPageTest {
    private val server = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid/orbit",
        apiBasePath = "/api/v1",
    )
    private val profile = AuthenticatedProfile(
        id = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
        displayName = "Synthetic owner",
        role = "owner",
    )
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun acceptedFriendStartsWithLatestSharingOffAndNoLocationUi() {
        runBlocking {
            val auth = AuthRepository(
                remote = FakeAuthRemote(profile),
                tokenStore = FakeTokenStore(),
                installationId = InstallationIdProvider { DEVICE_ID },
                nowMillis = { 1_000_000L },
            )
            assertTrue(
                auth.login(server, "owner@example.invalid", "synthetic password") is
                    AuthSessionState.SignedIn,
            )
            val social = SocialRepository(auth, FakeSocialRemote())
            compose.setContent {
                OrbitScreenshotFrame {
                    FriendsPage(
                        server = server,
                        profile = profile,
                        repository = social,
                        onBack = {},
                    )
                }
            }

            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("friends-share-$VIEWER_ID").fetchSemanticsNodes().isNotEmpty()
            }
            compose.onNodeWithTag("friends-share-$VIEWER_ID")
                .assertIsDisplayed()
                .assertIsOff()
            compose.onNodeWithText("看不到你的位置").assertIsDisplayed()
            compose.onAllNodesWithTag("friends-place-$VIEWER_ID").assertCountEquals(0)
            captureOrbitUiIfRequested(compose, "orbit-friends.png")
            compose.onNodeWithTag("friends-add").performClick()
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("friends-my-id").fetchSemanticsNodes().isNotEmpty()
            }
            captureOrbitUiIfRequested(compose, "orbit-friends-add.png")
        }
    }

    @Test
    fun manualRefreshLoadsNewIncomingInvitation() {
        runBlocking {
            val auth = AuthRepository(
                remote = FakeAuthRemote(profile),
                tokenStore = FakeTokenStore(),
                installationId = InstallationIdProvider { DEVICE_ID },
                nowMillis = { 1_000_000L },
            )
            assertTrue(
                auth.login(server, "owner@example.invalid", "synthetic password") is
                    AuthSessionState.SignedIn,
            )
            val remote = FakeSocialRemote()
            val social = SocialRepository(auth, remote)
            compose.setContent {
                FriendsPage(
                    server = server,
                    profile = profile,
                    repository = social,
                    onBack = {},
                )
            }

            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("friends-share-$VIEWER_ID").fetchSemanticsNodes().isNotEmpty()
            }
            remote.showIncomingInvitation = true
            compose.onNodeWithTag("friends-refresh").performClick()
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("friends-accept-$FRIENDSHIP_ID")
                    .fetchSemanticsNodes().isNotEmpty()
            }
            assertTrue(
                compose.onAllNodesWithText(
                    "Synthetic inviter",
                    substring = true,
                ).fetchSemanticsNodes().isNotEmpty(),
            )
        }
    }

    @Test
    fun placeAndGeofenceScopesAreSeparateAndPreserveExistingGrant() {
        runBlocking {
            val auth = AuthRepository(
                remote = FakeAuthRemote(profile),
                tokenStore = FakeTokenStore(),
                installationId = InstallationIdProvider { DEVICE_ID },
                nowMillis = { 1_000_000L },
            )
            assertTrue(
                auth.login(server, "owner@example.invalid", "synthetic password") is
                    AuthSessionState.SignedIn,
            )
            val remote = FakeSocialRemote()
            val social = SocialRepository(auth, remote)
            compose.setContent {
                FriendsPage(
                    server = server,
                    profile = profile,
                    repository = social,
                    onBack = {},
                )
            }

            val placeTag = "friends-place-$VIEWER_ID"
            val geofenceTag = "friends-geofence-$VIEWER_ID"
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("friends-share-$VIEWER_ID").fetchSemanticsNodes().isNotEmpty()
            }
            // Extra scopes are not offered until latest-location sharing is on.
            compose.onAllNodesWithTag(placeTag).assertCountEquals(0)
            compose.onAllNodesWithTag(geofenceTag).assertCountEquals(0)
            compose.onNodeWithTag("friends-share-$VIEWER_ID").performClick()
            compose.waitUntil(5_000) {
                remote.updates.size == 1 && remote.updates.single().canViewLatest
            }
            assertFalse(remote.updates.single().canViewPlace)
            assertFalse(remote.updates.single().canReceiveGeofence)
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag(placeTag).fetchSemanticsNodes().isNotEmpty() &&
                    compose.onAllNodesWithTag(geofenceTag).fetchSemanticsNodes().isNotEmpty()
            }
            compose.onNodeWithTag(placeTag).assertIsOff()
            compose.onNodeWithTag(geofenceTag).assertIsOff()

            compose.onNodeWithTag(placeTag).performClick()
            compose.waitUntil(5_000) {
                remote.updates.size == 2 && remote.updates.last().canViewPlace
            }
            assertTrue(remote.updates.last().canViewLatest)
            compose.onNodeWithTag(geofenceTag).assertIsOff().performClick()
            compose.waitUntil(5_000) {
                remote.updates.size == 3 && remote.updates.last().canReceiveGeofence
            }
            val update = remote.updates.last()
            assertTrue(update.canViewLatest)
            assertTrue(update.canViewPlace)
            compose.onNodeWithTag(placeTag).assertIsOn()
            compose.onNodeWithTag(geofenceTag).assertIsOn()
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
            request: dev.orbit.selfhosted.core.auth.DeviceRegistrationRequest,
        ) = dev.orbit.selfhosted.core.auth.RegisteredDevice(request.deviceId, "active")

        override fun cancel(context: AuthServerContext) = Unit
    }

    private class FakeTokenStore : AuthTokenStore {
        private val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String? =
            active[Triple(instanceId, canonicalBaseUrl, deviceId)]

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
        var showIncomingInvitation = false
        var grant: SharingGrant? = null
        val updates = mutableListOf<SharingGrantUpdate>()

        override fun beginOperation(context: AuthServerContext) =
            SocialRemoteOperation(context, generation++)

        override fun cancel(context: AuthServerContext) = Unit

        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) =
            if (showIncomingInvitation) {
                listOf(
                    Friendship(
                        id = FRIENDSHIP_ID,
                        requesterId = VIEWER_ID,
                        addresseeId = OWNER_ID,
                        status = "pending",
                        displayName = "Synthetic inviter",
                    ),
                )
            } else {
                listOf(
                    Friendship(
                        id = FRIENDSHIP_ID,
                        requesterId = OWNER_ID,
                        addresseeId = VIEWER_ID,
                        status = "accepted",
                        displayName = "Synthetic friend",
                    ),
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

        override fun remove(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            throw UnsupportedOperationException()

        override fun listGrants(operation: SocialRemoteOperation, accessToken: String) =
            listOfNotNull(grant)

        override fun putGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
            update: SharingGrantUpdate,
        ): SharingGrant {
            updates += update
            return SharingGrant(
                ownerId = OWNER_ID,
                viewerId = viewerId,
                status = "active",
                revision = updates.size.toLong(),
                canViewLatest = update.canViewLatest,
                canViewBattery = update.canViewBattery,
                canViewHistory = update.canViewHistory,
                canReceiveGeofence = update.canReceiveGeofence,
                canViewPlace = update.canViewPlace,
                viewerDisplayName = "Synthetic friend",
            ).also { grant = it }
        }

        override fun revokeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String) =
            Unit.also { grant = null }
    }

    private companion object {
        const val OWNER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val VIEWER_ID = "e07ee0b4-c4db-46d5-b744-903b71a703d2"
        const val FRIENDSHIP_ID = "f124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
    }
}
