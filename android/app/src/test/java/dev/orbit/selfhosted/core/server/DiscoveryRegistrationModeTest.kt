package dev.orbit.selfhosted.core.server

import dev.orbit.selfhosted.core.FakeHttpConnection
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DiscoveryRegistrationModeTest {
    private fun discoveryJson(extra: String = "") = """
        {"instance_id":"$INSTANCE","product":"orbit","api_versions":[1],
         "api_base_path":"/api/v1","server_version":"0.4.0-test","auth_modes":["password"]$extra}
    """.trimIndent()

    private fun check(body: String): DiscoveryCheck = runBlocking {
        HttpOrbitServerDiscoveryClient(OrbitClientBuild("debug", "")) { url -> FakeHttpConnection(url, 200, body) }
            .check("https://orbit.example.invalid")
    }

    @Test
    fun acceptsKnownRegistrationModeHint() {
        val result = check(discoveryJson(""","registration_mode":"open""""))
        assertEquals("open", (result as DiscoveryCheck.Compatible).server.registrationMode)
    }

    @Test
    fun olderServersWithoutTheFieldStayCompatible() {
        val result = check(discoveryJson())
        assertNull((result as DiscoveryCheck.Compatible).server.registrationMode)
    }

    @Test
    fun rejectsUnknownModeOrWrongType() {
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
            check(discoveryJson(""","registration_mode":"everyone"""")),
        )
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
            check(discoveryJson(""","registration_mode":true""")),
        )
    }

    @Test
    fun repositoryRemembersModeFromLastSuccessfulCheckOnly() = runBlocking {
        var mode: String? = "open"
        val store = MemoryStore()
        val repository = ServerProfileRepository(store, OrbitServerDiscoveryClient {
            DiscoveryCheck.Compatible(
                OrbitServerDiscovery(
                    instanceId = INSTANCE,
                    product = "orbit",
                    apiVersions = listOf(1),
                    apiBasePath = "/api/v1",
                    serverVersion = "0.4.0-test",
                    authModes = listOf("password"),
                    registrationMode = mode,
                ),
            )
        })
        val saved = repository.saveProfile(null, "Synthetic", "https://orbit.example.invalid")
        assertNull(repository.registrationMode(saved))

        repository.testConnection(saved.profileId)
        assertEquals("open", repository.registrationMode(saved))

        mode = null
        repository.testConnection(saved.profileId)
        assertNull(repository.registrationMode(saved))
    }

    private class MemoryStore : ServerProfileStore {
        private val state = MutableStateFlow<List<ServerProfile>>(emptyList())
        override val profiles: Flow<List<ServerProfile>> = state
        override suspend fun upsert(profile: ServerProfile) {
            state.value = state.value.filterNot { it.profileId == profile.profileId } + profile
        }
        override suspend fun delete(profileId: String) {
            state.value = state.value.filterNot { it.profileId == profileId }
        }
        override suspend fun setDefault(profileId: String) {
            state.value = state.value.map { it.copy(isDefault = it.profileId == profileId) }
        }
    }

    private companion object {
        const val INSTANCE = "c72afe01-00b0-4000-8000-000000000001"
    }
}
