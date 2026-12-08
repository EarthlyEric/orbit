package dev.orbit.selfhosted.feature.notification

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performSemanticsAction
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
import dev.orbit.selfhosted.core.notification.InboxItem
import dev.orbit.selfhosted.core.notification.NotificationDataSource
import dev.orbit.selfhosted.core.notification.SosReceipt
import dev.orbit.selfhosted.core.notification.SosRecipient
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
import androidx.compose.ui.semantics.SemanticsActions

@RunWith(AndroidJUnit4::class)
class SafetyPageTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun inboxQuickMessageAndSosRequireExplicitActionsAndUseOnlyFixedPayloads() {
        runBlocking {
            val auth = AuthRepository(
                remote = FakeAuthRemote(PROFILE),
                tokenStore = FakeTokenStore(),
                installationId = InstallationIdProvider { DEVICE_ID },
                nowMillis = { 1_000_000L },
            )
            assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
            val notifications = FakeNotifications()
            val social = SocialRepository(auth, FakeSocialRemote())
            compose.setContent {
                OrbitScreenshotFrame {
                    SafetyPage(
                        server = SERVER,
                        profile = PROFILE,
                        notificationRepository = notifications,
                        socialRepository = social,
                        onSessionExpired = {},
                        onBack = {},
                    )
                }
            }

            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("quick-message-$VIEWER_ID").fetchSemanticsNodes().isNotEmpty()
            }
            captureOrbitUiIfRequested(compose, "orbit-safety.png")
            compose.onNodeWithTag("notification-read-$NOTIFICATION_ID")
                .performScrollTo()
                .performClick()
            compose.waitUntil(5_000) { notifications.readIds == listOf(NOTIFICATION_ID) }
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag("notification-read-$NOTIFICATION_ID")
                    .fetchSemanticsNodes().isEmpty()
            }

            compose.onNodeWithTag("quick-message-$VIEWER_ID").performScrollTo().performClick()
            captureOrbitUiIfRequested(compose, "orbit-safety-quick-message.png")
            compose.onNodeWithTag("quick-message-confirm").performClick()
            compose.waitUntil(5_000) { notifications.quickMessages.size == 1 }
            val quick = notifications.quickMessages.single()
            assertEquals(VIEWER_ID, quick.first)
            assertEquals("need_help", quick.second)
            assertTrue(quick.third)

            compose.onNodeWithTag("sos-recipient-$VIEWER_ID").performScrollTo().performClick()
            compose.onNodeWithTag("sos-recipient-$VIEWER_ID").assertIsSelected()
            compose.onNodeWithTag("sos-confirm-open").performScrollTo()
                .performSemanticsAction(SemanticsActions.OnClick)
            compose.waitUntil(5_000) {
                compose.onAllNodesWithTag(
                    "sos-confirm-send",
                    useUnmergedTree = true,
                ).fetchSemanticsNodes().isNotEmpty()
            }
            captureOrbitUiIfRequested(compose, "orbit-safety-sos-confirm.png")
            compose.onNodeWithTag("sos-confirm-send", useUnmergedTree = true).performClick()
            compose.waitUntil(5_000) { notifications.sosRequests.size == 1 }
            val sos = notifications.sosRequests.single()
            assertEquals(listOf(VIEWER_ID), sos.first)
            assertEquals("need_help", sos.second)
            assertTrue(sos.third)
            compose.onNodeWithTag("sos-receipt").performScrollTo().assertIsDisplayed()
            captureOrbitUiIfRequested(compose, "orbit-safety-sos-sent.png")
        }
    }

    private class FakeNotifications : NotificationDataSource {
        val readIds = mutableListOf<String>()
        val quickMessages = mutableListOf<Triple<String, String, Boolean>>()
        val sosRequests = mutableListOf<Triple<List<String>, String, Boolean>>()
        private var readAt: Instant? = null
        private val item = InboxItem(
            id = NOTIFICATION_ID,
            kind = "geofence_entered",
            placeAlias = "Work alias",
            messageKey = null,
            createdAt = Instant.parse("2026-11-25T12:00:00Z"),
            readAt = null,
        )

        override suspend fun inbox(context: AuthServerContext, userId: String) = listOf(item.copy(readAt = readAt))

        override suspend fun markRead(
            context: AuthServerContext,
            userId: String,
            notificationId: String,
        ): InboxItem {
            readIds += notificationId
            readAt = Instant.parse("2026-11-25T12:01:00Z")
            return item.copy(readAt = readAt)
        }

        override suspend fun sendSos(
            context: AuthServerContext,
            userId: String,
            recipientIds: List<String>,
            messageKey: String,
            confirmed: Boolean,
        ): SosReceipt {
            sosRequests += Triple(recipientIds, messageKey, confirmed)
            return SosReceipt(
                id = SOS_ID,
                status = "server_received",
                recipients = recipientIds.map { SosRecipient(it, "server_received") },
            )
        }

        override suspend fun sosStatus(context: AuthServerContext, userId: String, sosId: String) =
            SosReceipt(SOS_ID, "server_received", listOf(SosRecipient(VIEWER_ID, "recipient_viewed")))

        override suspend fun sendQuickMessage(
            context: AuthServerContext,
            userId: String,
            recipientId: String,
            messageKey: String,
            confirmed: Boolean,
        ): InboxItem {
            quickMessages += Triple(recipientId, messageKey, confirmed)
            return item
        }

        override fun cancel(context: AuthServerContext) = Unit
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
        const val NOTIFICATION_ID = "a124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        const val SOS_ID = "b124a66e-bda8-4ee8-9a38-f2f23dd255a1"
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
