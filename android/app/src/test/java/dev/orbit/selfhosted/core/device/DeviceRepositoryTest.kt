package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRemoteOperation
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
import java.time.Instant
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceRepositoryTest {
    @Test
    fun listAndUpdateUseAuthenticatedAccountAndDerivedCurrentDeviceId() = runBlocking {
        val (auth, _) = signedInRepository()
        val remote = FakeDeviceRemote()
        val devices = DeviceRepository(auth, remote, InstallationIdProvider { INSTALLATION_ID })

        val listed = devices.list(SERVER, USER_ID)
        val updated = devices.updateCurrent(
            SERVER,
            USER_ID,
            DevicePreferencesUpdate(batteryShared = true),
        )

        assertEquals(DEVICE_ID, listed.single().id)
        assertEquals(
            ServerDeviceIdentity.derive(SERVER, USER_ID, INSTALLATION_ID),
            remote.updatedDeviceId,
        )
        assertEquals(DevicePreferencesUpdate(batteryShared = true), remote.updatedPreferences)
        assertTrue(updated.batteryShared)
        assertEquals("A".repeat(43), remote.lastAccessToken)
        assertFalse(remote.lastAccessToken?.contains(INSTALLATION_ID) ?: true)
    }

    @Test
    fun revokeUsesScopedBearerAndSelectedDeviceOnly() = runBlocking {
        val (auth, _) = signedInRepository()
        val remote = FakeDeviceRemote()
        val devices = DeviceRepository(auth, remote, InstallationIdProvider { INSTALLATION_ID })

        devices.revoke(SERVER, USER_ID, DEVICE_ID)

        assertEquals(DEVICE_ID, remote.revokedDeviceId)
        assertEquals("A".repeat(43), remote.lastAccessToken)
    }

    private suspend fun signedInRepository(): Pair<AuthRepository, FakeAuthRemote> {
        val remote = FakeAuthRemote()
        val auth = AuthRepository(
            remote = remote,
            tokenStore = MemoryTokenStore(),
            installationId = InstallationIdProvider { INSTALLATION_ID },
            nowMillis = { NOW },
            appVersion = "0.4.0-test",
        )
        val result = auth.login(SERVER, "person@example.invalid", "synthetic-password")
        check(result is AuthSessionState.SignedIn)
        return auth to remote
    }

    private class FakeAuthRemote : AuthRemote {
        override fun login(context: AuthServerContext, email: String, password: String) =
            AuthTokenPair("A".repeat(43), "B".repeat(43), 900)

        override fun currentUser(context: AuthServerContext, accessToken: String) =
            AuthenticatedProfile(USER_ID, "Synthetic User", "user")

        override fun refresh(context: AuthServerContext, refreshToken: String) =
            AuthTokenPair("C".repeat(43), "D".repeat(43), 900)

        override fun logout(context: AuthServerContext, accessToken: String) = Unit

        override fun registerDevice(
            operation: AuthRemoteOperation,
            accessToken: String,
            request: DeviceRegistrationRequest,
        ) = RegisteredDevice(request.deviceId, "active")
    }

    private class MemoryTokenStore : AuthTokenStore {
        private val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<String, AuthScope>()

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String? =
            active[scopeKey(instanceId, canonicalBaseUrl, deviceId)]?.userId

        override fun read(scope: AuthScope): StoredAuthSession? = sessions[scope]

        override fun save(scope: AuthScope, session: StoredAuthSession) {
            sessions[scope] = session
        }

        override fun activate(scope: AuthScope) {
            active[scopeKey(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)] = scope
        }

        override fun clear(scope: AuthScope) {
            sessions.remove(scope)
            active.entries.removeAll { it.value == scope }
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            active.remove(scopeKey(instanceId, canonicalBaseUrl, deviceId))?.let(sessions::remove)
        }

        private fun scopeKey(instanceId: String, baseUrl: String, deviceId: String) =
            "$instanceId|$baseUrl|$deviceId"
    }

    private class FakeDeviceRemote : DeviceRemote {
        var updatedDeviceId: String? = null
        var updatedPreferences: DevicePreferencesUpdate? = null
        var revokedDeviceId: String? = null
        var lastAccessToken: String? = null

        override fun beginOperation(context: AuthServerContext) = DeviceRemoteOperation(context, 0)
        override fun cancel(context: AuthServerContext) = Unit
        override fun list(operation: DeviceRemoteOperation, accessToken: String): List<RegisteredDeviceInfo> {
            lastAccessToken = accessToken
            return listOf(device())
        }

        override fun update(
            operation: DeviceRemoteOperation,
            accessToken: String,
            deviceId: String,
            update: DevicePreferencesUpdate,
        ): RegisteredDeviceInfo {
            lastAccessToken = accessToken
            updatedDeviceId = deviceId
            updatedPreferences = update
            return device().copy(batteryShared = update.batteryShared ?: false)
        }

        override fun revoke(
            operation: DeviceRemoteOperation,
            accessToken: String,
            deviceId: String,
        ) {
            lastAccessToken = accessToken
            revokedDeviceId = deviceId
        }

        private fun device() = RegisteredDeviceInfo(
            id = DEVICE_ID,
            name = "Orbit phone",
            platform = "android",
            appVersion = "0.4.0-test",
            isPrimary = true,
            status = "active",
            lastSeenAt = Instant.ofEpochMilli(NOW),
            batteryPercent = null,
            batteryShared = false,
        )
    }

    private companion object {
        const val USER_ID = "c72afe01-00b0-4000-8000-000000000002"
        const val DEVICE_ID = "123e4567-e89b-42d3-a456-426614174000"
        const val INSTALLATION_ID = "223e4567-e89b-42d3-a456-426614174000"
        const val NOW = 1_800_000_000_000L
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/prefix",
            apiBasePath = "/api/v1",
        )
    }
}
