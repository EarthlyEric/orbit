package dev.orbit.selfhosted.core.social

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRemoteOperation
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.DeviceRegistrationRequest
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.RegisteredDevice
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.FakeHttpConnection
import java.util.UUID
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class SocialRepositoryTest {
    @Test
    fun latestSharingIsExplicitAndOptionalScopesStayOff() = runBlocking {
        val profile = AuthenticatedProfile(OWNER_ID, "Synthetic Owner", "owner")
        val auth = authRepository(profile)
        assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val remote = FakeSocialRemote()
        val repository = SocialRepository(auth, remote)

        repository.setLatestSharing(SERVER, OWNER_ID, VIEWER_ID, enabled = true)
        repository.setLatestSharing(SERVER, OWNER_ID, VIEWER_ID, enabled = false)

        val update = remote.updates.single().third
        assertEquals(VIEWER_ID, remote.updates.single().second)
        assertTrue(update.canViewLatest)
        assertFalse(update.canViewBattery)
        assertFalse(update.canViewHistory)
        assertFalse(update.canReceiveGeofence)
        assertFalse(update.canViewPlace)
        assertEquals(listOf(VIEWER_ID), remote.revokedViewerIds)
        assertEquals(listOf(SERVER, SERVER), remote.operations.map { it.context })
    }

    @Test
    fun sharingOwnerMustMatchAuthenticatedAccount() = runBlocking {
        val profile = AuthenticatedProfile(OWNER_ID, "Synthetic User", "user")
        val auth = authRepository(profile)
        assertTrue(auth.login(SERVER, "user@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val remote = FakeSocialRemote()
        val repository = SocialRepository(auth, remote)

        val result = runCatching {
            repository.setLatestSharing(SERVER, OTHER_USER_ID, VIEWER_ID, enabled = true)
        }.exceptionOrNull()

        assertTrue(result is AuthUnauthorizedException)
        assertTrue(remote.updates.isEmpty())
        assertTrue(remote.revokedViewerIds.isEmpty())
        assertTrue(remote.operations.isEmpty())
    }

    @Test
    fun updatingOnePlaceScopePreservesOtherActiveGrantScopes() = runBlocking {
        val profile = AuthenticatedProfile(OWNER_ID, "Synthetic Owner", "owner")
        val auth = authRepository(profile)
        assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val remote = FakeSocialRemote()
        val repository = SocialRepository(auth, remote)
        val current = SharingGrant(
            ownerId = OWNER_ID,
            viewerId = VIEWER_ID,
            status = "active",
            revision = 7,
            canViewLatest = true,
            canViewBattery = true,
            canViewHistory = false,
            canReceiveGeofence = true,
            canViewPlace = false,
            viewerDisplayName = "Synthetic viewer",
        )

        repository.updateGrant(
            SERVER,
            OWNER_ID,
            VIEWER_ID,
            SharingGrantUpdate(
                canViewLatest = true,
                canViewBattery = current.canViewBattery,
                canViewHistory = current.canViewHistory,
                canReceiveGeofence = current.canReceiveGeofence,
                canViewPlace = true,
            ),
        )

        assertEquals(
            SharingGrantUpdate(
                canViewLatest = true,
                canViewBattery = true,
                canViewHistory = false,
                canReceiveGeofence = true,
                canViewPlace = true,
            ),
            remote.updates.single().third,
        )
    }

    @Test
    fun enablingLatestSharingPreservesActiveOptionalScopes() = runBlocking {
        val profile = AuthenticatedProfile(OWNER_ID, "Synthetic Owner", "owner")
        val auth = authRepository(profile)
        assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val remote = FakeSocialRemote()
        val repository = SocialRepository(auth, remote)
        val current = SharingGrant(
            ownerId = OWNER_ID,
            viewerId = VIEWER_ID,
            status = "active",
            revision = 7,
            canViewLatest = true,
            canViewBattery = true,
            canViewHistory = true,
            canReceiveGeofence = true,
            canViewPlace = true,
            viewerDisplayName = "Synthetic viewer",
        )

        repository.setLatestSharing(SERVER, OWNER_ID, VIEWER_ID, enabled = true, currentGrant = current)

        assertEquals(
            SharingGrantUpdate(true, true, true, true, true),
            remote.updates.single().third,
        )
    }

    @Test
    fun resumingAPausedGrantUsesTheResumeEndpointAndKeepsScopes() = runBlocking {
        val profile = AuthenticatedProfile(OWNER_ID, "Synthetic Owner", "owner")
        val auth = authRepository(profile)
        assertTrue(auth.login(SERVER, "owner@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val remote = FakeSocialRemote()
        val repository = SocialRepository(auth, remote)
        val paused = SharingGrant(
            ownerId = OWNER_ID,
            viewerId = VIEWER_ID,
            status = "paused",
            revision = 8,
            canViewLatest = true,
            canViewBattery = false,
            canViewHistory = true,
            canReceiveGeofence = false,
            canViewPlace = true,
            viewerDisplayName = "Synthetic viewer",
            pauseReason = PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN,
        )

        val resumed = repository.setLatestSharing(SERVER, OWNER_ID, VIEWER_ID, enabled = true, currentGrant = paused)

        // ADR 0030 §5: POST .../resume keeps the stored scopes server-side; no PUT is sent.
        assertEquals(listOf(VIEWER_ID), remote.resumedViewerIds)
        assertTrue(remote.updates.isEmpty())
        assertEquals("active", resumed?.status)
    }

    @Test
    fun resumeRequestPostsToTheViewerResumePathWithoutBody() {
        var seen: FakeHttpConnection? = null
        val body = """{"owner_id":"$OWNER_ID","viewer_id":"$VIEWER_ID","status":"active","revision":9,""" +
            """"can_view_latest":true,"can_view_battery":false,"can_view_history":true,""" +
            """"can_receive_geofence":false,"can_view_place":true}"""
        val remote = HttpSocialRemote { url -> FakeHttpConnection(url, 200, body).also { seen = it } }

        val grant = remote.resumeGrant(remote.beginOperation(SERVER), ACCESS_TOKEN, VIEWER_ID)

        assertEquals("active", grant.status)
        assertTrue(grant.canViewHistory)
        assertTrue(seen!!.url.toString().endsWith("/api/v1/sharing/grants/$VIEWER_ID/resume"))
        assertEquals("POST", seen!!.requestMethod)
        assertEquals(0, seen!!.sentBody.size())
        assertThrows(IllegalArgumentException::class.java) {
            remote.resumeGrant(remote.beginOperation(SERVER), ACCESS_TOKEN, "../$VIEWER_ID")
        }
    }

    @Test
    fun recoveryCooldownIsReportedOnForbiddenGrantChanges() {
        val body = """{"error":{"code":"ACCOUNT_RECOVERY_COOLDOWN","message":"x","request_id":"r","retry_after":3600}}"""
        val remote = HttpSocialRemote { url -> FakeHttpConnection(url, 403, body) }

        val error = assertThrows(AuthForbiddenException::class.java) {
            remote.putGrant(remote.beginOperation(SERVER), ACCESS_TOKEN, VIEWER_ID, SharingGrantUpdate(true))
        }

        assertTrue(error.isRecoveryCooldown)
        assertEquals(3600L, error.retryAfterSeconds)
    }

    @Test
    fun grantParserAcceptsPausedOnlyWithItsReason() {
        fun grants(status: String, reason: String?): String {
            val reasonField = reason?.let { ""","pause_reason":"$it"""" } ?: ""
            return """{"items":[{"owner_id":"$OWNER_ID","viewer_id":"$VIEWER_ID","status":"$status",""" +
                """"revision":3,"can_view_latest":true,"can_view_battery":false,"can_view_history":false,""" +
                """"can_receive_geofence":false,"can_view_place":false$reasonField}]}"""
        }
        fun remoteFor(body: String) = HttpSocialRemote { url -> FakeHttpConnection(url, 200, body) }

        val ok = remoteFor(grants("paused", PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN))
        val parsed = ok.listGrants(ok.beginOperation(SERVER), ACCESS_TOKEN).single()
        assertEquals("paused", parsed.status)
        assertEquals(PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN, parsed.pauseReason)

        listOf(
            grants("paused", null),
            grants("paused", "something_else"),
            grants("active", PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN),
            grants("frozen", null),
        ).forEach { body ->
            val rejecting = remoteFor(body)
            assertThrows(AuthTransportException::class.java) {
                rejecting.listGrants(rejecting.beginOperation(SERVER), ACCESS_TOKEN)
            }
        }
    }

    private fun authRepository(profile: AuthenticatedProfile): AuthRepository =
        AuthRepository(
            remote = FakeAuthRemote(profile),
            tokenStore = FakeTokenStore(),
            installationId = InstallationIdProvider { DEVICE_ID },
            nowMillis = { 1_000_000L },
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
            operation: AuthRemoteOperation,
            accessToken: String,
            request: DeviceRegistrationRequest,
        ) = RegisteredDevice(request.deviceId, "active")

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
        val operations = mutableListOf<SocialRemoteOperation>()
        val updates = mutableListOf<Triple<String, String, SharingGrantUpdate>>()
        val revokedViewerIds = mutableListOf<String>()
        val resumedViewerIds = mutableListOf<String>()

        override fun beginOperation(context: AuthServerContext): SocialRemoteOperation =
            SocialRemoteOperation(context, generation++).also(operations::add)

        override fun cancel(context: AuthServerContext) = Unit
        override fun listFriends(operation: SocialRemoteOperation, accessToken: String) = emptyList<Friendship>()
        override fun invite(operation: SocialRemoteOperation, accessToken: String, addresseeId: String) =
            friendship("pending")
        override fun accept(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            friendship("accepted")
        override fun decline(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            friendship("declined")
        override fun block(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) =
            friendship("blocked")
        override fun remove(operation: SocialRemoteOperation, accessToken: String, friendshipId: String) = Unit
        override fun listGrants(operation: SocialRemoteOperation, accessToken: String) = emptyList<SharingGrant>()

        override fun putGrant(
            operation: SocialRemoteOperation,
            accessToken: String,
            viewerId: String,
            update: SharingGrantUpdate,
        ): SharingGrant {
            updates += Triple(accessToken, viewerId, update)
            return SharingGrant(
                ownerId = OWNER_ID,
                viewerId = viewerId,
                status = "active",
                revision = 1,
                canViewLatest = update.canViewLatest,
                canViewBattery = update.canViewBattery,
                canViewHistory = update.canViewHistory,
                canReceiveGeofence = update.canReceiveGeofence,
                canViewPlace = update.canViewPlace,
                viewerDisplayName = "Synthetic viewer",
            )
        }

        override fun revokeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String) {
            revokedViewerIds += viewerId
        }

        override fun resumeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String): SharingGrant {
            resumedViewerIds += viewerId
            return SharingGrant(
                ownerId = OWNER_ID,
                viewerId = viewerId,
                status = "active",
                revision = 9,
                canViewLatest = true,
                canViewBattery = false,
                canViewHistory = true,
                canReceiveGeofence = false,
                canViewPlace = true,
                viewerDisplayName = "Synthetic viewer",
            )
        }

        private fun friendship(status: String) = Friendship(
            id = UUID.randomUUID().toString(),
            requesterId = OWNER_ID,
            addresseeId = VIEWER_ID,
            status = status,
            displayName = "Synthetic friend",
        )
    }

    private companion object {
        const val OWNER_ID = "c72afe01-00b0-4000-8000-000000000001"
        const val VIEWER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val OTHER_USER_ID = "d0929d44-ac54-44f6-8041-86831eb8dc57"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = OWNER_ID,
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
    }
}
