package dev.orbit.selfhosted.feature.places

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.test.ext.junit.runners.AndroidJUnit4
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
import dev.orbit.selfhosted.core.place.GeofenceOption
import dev.orbit.selfhosted.core.place.GeofenceSubscription
import dev.orbit.selfhosted.core.place.OwnedPlace
import dev.orbit.selfhosted.core.place.PlaceDataSource
import dev.orbit.selfhosted.core.place.PlaceInput
import dev.orbit.selfhosted.core.place.PlaceUpdate
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialRemote
import dev.orbit.selfhosted.core.social.SocialRemoteOperation
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.captureOrbitUiIfRequested
import dev.orbit.selfhosted.OrbitScreenshotFrame
import java.time.Instant
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class PlacesPageTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun friendSubscriptionUsesOnlyOpaquePlaceIdAndViewerAlias() {
        runBlocking {
            val auth = AuthRepository(
                remote = FakeAuthRemote(PROFILE),
                tokenStore = FakeTokenStore(),
                installationId = InstallationIdProvider { DEVICE_ID },
                nowMillis = { 1_000_000L },
            )
            assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
            val places = FakePlaceDataSource()
            val social = SocialRepository(auth, FakeSocialRemote())
            compose.setContent {
                OrbitScreenshotFrame {
                    PlacesPage(
                        server = SERVER,
                        profile = PROFILE,
                        repository = places,
                        socialRepository = social,
                        onSessionExpired = {},
                        onBack = {},
                    )
                }
            }

            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("places-friend-$VIEWER_ID").fetchSemanticsNodes().isNotEmpty()
            }
            captureOrbitUiIfRequested(compose, "orbit-places.png")
            if (androidx.test.platform.app.InstrumentationRegistry.getArguments()
                    .getString("captureOrbitUi") == "true"
            ) {
                compose.onNodeWithTag("place-row-$OWN_PLACE_ID").performClick()
                compose.waitUntil(5_000) {
                    compose.onAllNodesWithTag("place-save").fetchSemanticsNodes().isNotEmpty()
                }
                captureOrbitUiIfRequested(compose, "orbit-place-editor.png")
                androidx.test.espresso.Espresso.pressBack()
                compose.waitUntil(5_000) {
                    compose.onAllNodesWithTag("place-save").fetchSemanticsNodes().isEmpty()
                }
            }
            compose.onNodeWithTag("places-friend-$VIEWER_ID").performScrollTo().performClick()
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("subscribe-place-1").fetchSemanticsNodes().isNotEmpty()
            }
            captureOrbitUiIfRequested(compose, "orbit-places-friend.png")
            compose.onNodeWithTag("geofence-alias-1")
                .performScrollTo()
                .performTextInput("My private alias")
            compose.onNodeWithTag("subscribe-place-1").performScrollTo().performClick()
            compose.waitUntil(5_000) { places.subscriptions.size == 1 }

            val subscription = places.subscriptions.single()
            assertEquals(OWNER_ID, subscription.viewerId)
            assertEquals(VIEWER_ID, subscription.ownerId)
            assertEquals(PLACE_ID, subscription.placeId)
            assertEquals("My private alias", subscription.alias)
            compose.onNodeWithText("Synthetic friend").assertIsDisplayed()
            assertTrue(compose.onAllNodesWithText("Owner Secret Home").fetchSemanticsNodes().isEmpty())
        }
    }

    private class FakePlaceDataSource : PlaceDataSource {
        val subscriptions = mutableListOf<SubscriptionRequest>()
        override suspend fun listOwned(context: AuthServerContext, userId: String) = listOf(
            OwnedPlace(
                id = OWN_PLACE_ID,
                name = "Synthetic Home",
                iconKey = "home",
                latitude = 51.5,
                longitude = -0.12,
                radiusMeters = 150,
                priority = 0,
                enabled = true,
                createdAt = Instant.parse("2026-11-20T12:00:00Z"),
                updatedAt = Instant.parse("2026-11-20T12:00:00Z"),
            ),
            OwnedPlace(
                id = "b9d1c3a0-0000-4000-8000-000000000002",
                name = "Synthetic Office",
                iconKey = "work",
                latitude = 51.51,
                longitude = -0.1,
                radiusMeters = 200,
                priority = 0,
                enabled = false,
                createdAt = Instant.parse("2026-11-20T12:00:00Z"),
                updatedAt = Instant.parse("2026-11-20T12:00:00Z"),
            ),
        )
        override suspend fun create(context: AuthServerContext, userId: String, input: PlaceInput) =
            throw UnsupportedOperationException()
        override suspend fun update(context: AuthServerContext, userId: String, placeId: String, update: PlaceUpdate) =
            throw UnsupportedOperationException()
        override suspend fun delete(context: AuthServerContext, userId: String, placeId: String) = Unit
        override suspend fun options(context: AuthServerContext, viewerId: String, ownerId: String) =
            listOf(GeofenceOption(PLACE_ID))
        override suspend fun subscriptions(context: AuthServerContext, viewerId: String, ownerId: String) =
            emptyList<GeofenceSubscription>()
        override suspend fun setSubscription(
            context: AuthServerContext,
            viewerId: String,
            ownerId: String,
            placeId: String,
            alias: String,
            enabled: Boolean,
        ): GeofenceSubscription {
            subscriptions += SubscriptionRequest(viewerId, ownerId, placeId, alias, enabled)
            return GeofenceSubscription(placeId, alias, enabled, Instant.parse("2026-11-25T12:00:00Z"))
        }
        override suspend fun deleteSubscription(
            context: AuthServerContext,
            viewerId: String,
            ownerId: String,
            placeId: String,
        ) = Unit
        override fun cancel(context: AuthServerContext) = Unit
    }

    private data class SubscriptionRequest(
        val viewerId: String,
        val ownerId: String,
        val placeId: String,
        val alias: String,
        val enabled: Boolean,
    )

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
        override fun beginOperation(context: AuthServerContext) =
            SocialRemoteOperation(context, generation++)
        override fun cancel(context: AuthServerContext) = Unit
        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) = listOf(
            Friendship(
                id = FRIENDSHIP_ID,
                requesterId = PROFILE.id,
                addresseeId = VIEWER_ID,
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
        override fun listGrants(operation: SocialRemoteOperation, accessToken: String) = emptyList<SharingGrant>()
        override fun putGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
            update: SharingGrantUpdate,
        ): SharingGrant = throw UnsupportedOperationException()
        override fun revokeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String) = Unit
    }

    private companion object {
        const val OWNER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val VIEWER_ID = "e07ee0b4-c4db-46d5-b744-903b71a703d2"
        const val FRIENDSHIP_ID = "f124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val PLACE_ID = "d124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val OWN_PLACE_ID = "b9d1c3a0-0000-4000-8000-000000000001"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = OWNER_ID,
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val PROFILE = AuthenticatedProfile(OWNER_ID, "Synthetic owner", "owner")
    }
}
