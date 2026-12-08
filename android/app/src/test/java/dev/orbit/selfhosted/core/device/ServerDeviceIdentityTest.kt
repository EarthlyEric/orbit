package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ServerDeviceIdentityTest {
    @Test
    fun derivationIsStableAndDoesNotExposeInstallationId() {
        val id = ServerDeviceIdentity.derive(context(), USER_ID, INSTALLATION_ID)
        assertEquals(id, ServerDeviceIdentity.derive(context(), USER_ID, INSTALLATION_ID))
        assertNotEquals(INSTALLATION_ID, id)
        val uuid = UUID.fromString(id)
        assertEquals(5, uuid.version())
        assertEquals(2, uuid.variant())
    }

    @Test
    fun derivationIsolatedByInstanceUrlAccountAndInstallation() {
        val base = ServerDeviceIdentity.derive(context(), USER_ID, INSTALLATION_ID)
        assertNotEquals(base, ServerDeviceIdentity.derive(context(instance = OTHER_INSTANCE), USER_ID, INSTALLATION_ID))
        assertNotEquals(base, ServerDeviceIdentity.derive(context(baseUrl = OTHER_BASE_URL), USER_ID, INSTALLATION_ID))
        assertNotEquals(base, ServerDeviceIdentity.derive(context(), OTHER_USER_ID, INSTALLATION_ID))
        assertNotEquals(base, ServerDeviceIdentity.derive(context(), USER_ID, OTHER_INSTALLATION_ID))
    }

    @Test
    fun rejectsNonHttpsOrMalformedScopeInputs() {
        assertTrue(runCatching {
            ServerDeviceIdentity.derive(context(baseUrl = "http://server.example"), USER_ID, INSTALLATION_ID)
        }.isFailure)
        assertTrue(runCatching {
            ServerDeviceIdentity.derive(context(), "not-a-uuid", INSTALLATION_ID)
        }.isFailure)
    }

    private fun context(
        instance: String = INSTANCE_ID,
        baseUrl: String = BASE_URL,
    ) = AuthServerContext(instance, baseUrl, "/api/v1")

    private companion object {
        const val INSTANCE_ID = "00000000-0000-4000-8000-000000000001"
        const val OTHER_INSTANCE = "00000000-0000-4000-8000-000000000002"
        const val USER_ID = "00000000-0000-4000-8000-000000000003"
        const val OTHER_USER_ID = "00000000-0000-4000-8000-000000000004"
        const val INSTALLATION_ID = "00000000-0000-4000-8000-000000000005"
        const val OTHER_INSTALLATION_ID = "00000000-0000-4000-8000-000000000006"
        const val BASE_URL = "https://orbit.example/alpha"
        const val OTHER_BASE_URL = "https://orbit.example/beta"
    }
}
