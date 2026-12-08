package dev.orbit.selfhosted.core.server

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.util.UUID
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import java.util.concurrent.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class ServerProfileRepositoryTest {
    @Test
    fun offlineProfilesRemainLocalAndCannotBeUsedForLogin() = runBlocking {
        val store = MemoryProfileStore()
        val repository = ServerProfileRepository(store, OrbitServerDiscoveryClient {
            DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE)
        })

        val profile = repository.saveProfile(null, " Home ", "https://orbit.example.invalid/team/")

        assertEquals("Home", profile.displayName)
        assertEquals("https://orbit.example.invalid/team", profile.baseUrl)
        assertNull(profile.instanceId)
        assertNull(repository.authContext(profile))
        assertEquals(
            ServerProfileTestResult.Failed(ServerConnectionFailure.OFFLINE),
            repository.testConnection(profile.profileId),
        )
        assertNull(store.profiles.first().single().instanceId)
        assertNull(repository.authContext(store.profiles.first().single()))
    }

    @Test
    fun compatibleDiscoveryBindsIdentityOnlyAfterSuccessAndUrlEditClearsIt() = runBlocking {
        val store = MemoryProfileStore()
        val discovery = OrbitServerDiscoveryClient {
            DiscoveryCheck.Compatible(discovered(INSTANCE_A))
        }
        val repository = ServerProfileRepository(store, discovery) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid/orbit/")

        assertNull(repository.authContext(profile))
        val connected = repository.testConnection(profile.profileId) as ServerProfileTestResult.Connected
        assertEquals(INSTANCE_A, connected.profile.instanceId)
        assertEquals(1, connected.profile.apiVersion)
        assertEquals(NOW, connected.profile.lastConnectedAtMillis)
        assertEquals(
            AuthServerContext(INSTANCE_A, "https://orbit.example.invalid/orbit", "/api/v1"),
            repository.authContext(connected.profile),
        )

        val edited = repository.saveProfile(
            connected.profile.profileId,
            "Renamed",
            "https://other.example.invalid/new-prefix",
        )
        assertNull(edited.instanceId)
        assertNull(edited.apiVersion)
        assertNull(edited.lastConnectedAtMillis)
        assertNull(repository.authContext(edited))
    }

    @Test
    fun verifiedMapStyleIsStoredPerInstanceAndClearedWhenBaseUrlChanges() = runBlocking {
        val store = MemoryProfileStore()
        val style = "https://tiles.example.invalid/style.json"
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient {
                DiscoveryCheck.Compatible(discovered(INSTANCE_A).copy(mapStyleUrl = style))
            },
        ) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        val connected = repository.testConnection(profile.profileId) as ServerProfileTestResult.Connected
        assertEquals(style, connected.profile.mapStyleUrl)
        assertEquals(style, store.profiles.first().single().mapStyleUrl)

        val changedUrl = repository.saveProfile(
            connected.profile.profileId,
            "Home",
            "https://other.example.invalid",
        )
        assertNull(changedUrl.mapStyleUrl)
    }

    @Test
    fun failedTlsRetestImmediatelyInvalidatesLoginVerification() = runBlocking {
        val store = MemoryProfileStore()
        var result: DiscoveryCheck = DiscoveryCheck.Compatible(discovered(INSTANCE_A))
        val repository = ServerProfileRepository(store, OrbitServerDiscoveryClient { result }) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        val connected = repository.testConnection(profile.profileId) as ServerProfileTestResult.Connected
        assertEquals(INSTANCE_A, repository.authContext(connected.profile)?.instanceId)

        result = DiscoveryCheck.Failed(ServerConnectionFailure.TLS_ERROR)
        assertEquals(
            ServerProfileTestResult.Failed(ServerConnectionFailure.TLS_ERROR),
            repository.testConnection(profile.profileId),
        )
        assertNull(repository.authContext(connected.profile))
        assertEquals(INSTANCE_A, store.profiles.first().single().instanceId)
    }

    @Test
    fun changedInstanceRequiresConfirmationAndCreatesSeparateProfile() = runBlocking {
        val store = MemoryProfileStore()
        var server = discovered(INSTANCE_A)
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Compatible(server) },
        ) { NOW }
        val existing = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        val first = repository.testConnection(existing.profileId) as ServerProfileTestResult.Connected
        assertEquals(INSTANCE_A, first.profile.instanceId)

        server = discovered(INSTANCE_B)
        val changed = repository.testConnection(existing.profileId) as ServerProfileTestResult.IdentityChanged
        assertEquals(INSTANCE_A, changed.existing.instanceId)
        assertNull(repository.authContext(changed.existing))
        assertEquals(1, store.profiles.first().size)

        val added = repository.confirmIdentityChange(
            existing.profileId,
            existing.baseUrl,
            changed.discovered,
        )!!
        val profiles = store.profiles.first()
        assertEquals(2, profiles.size)
        assertTrue(profiles.any { it.profileId == existing.profileId && it.instanceId == INSTANCE_A })
        assertNotEquals(existing.profileId, added.profileId)
        assertEquals(INSTANCE_B, added.instanceId)
        assertNull(repository.authContext(existing.copy(instanceId = INSTANCE_A, apiVersion = 1)))
        assertEquals(INSTANCE_B, repository.authContext(added)?.instanceId)
        assertFalse(added.isDefault)
    }

    @Test
    fun staleIdentityConfirmationCannotFollowAProfileUrlEdit() = runBlocking {
        val store = MemoryProfileStore()
        var server = discovered(INSTANCE_A)
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Compatible(server) },
        ) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        repository.testConnection(profile.profileId)
        server = discovered(INSTANCE_B)
        val changed = repository.testConnection(profile.profileId) as ServerProfileTestResult.IdentityChanged
        repository.saveProfile(profile.profileId, "Home", "https://new.example.invalid")

        assertNull(
            repository.confirmIdentityChange(
                profile.profileId,
                changed.existing.baseUrl,
                changed.discovered,
            ),
        )
        assertEquals(1, store.profiles.first().size)
    }

    @Test
    fun identityConfirmationRequiresCurrentUnmodifiedDiscoveryResult() = runBlocking {
        val store = MemoryProfileStore()
        var server = discovered(INSTANCE_A)
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Compatible(server) },
        ) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        repository.testConnection(profile.profileId)
        server = discovered(INSTANCE_B)
        val changed = repository.testConnection(profile.profileId) as ServerProfileTestResult.IdentityChanged

        assertNull(
            repository.confirmIdentityChange(
                profile.profileId,
                profile.baseUrl,
                changed.discovered.copy(serverVersion = "forged"),
            ),
        )
        assertEquals(1, store.profiles.first().size)
        assertNull(repository.authContext(changed.existing))

        val refreshed = repository.testConnection(profile.profileId) as ServerProfileTestResult.IdentityChanged
        val added = repository.confirmIdentityChange(
            profile.profileId,
            profile.baseUrl,
            refreshed.discovered,
        )
        assertEquals(INSTANCE_B, added?.instanceId)
    }

    @Test
    fun onlyOneProfileCanBeDefaultAndDeletingItDoesNotChooseAnother() = runBlocking {
        val store = MemoryProfileStore()
        val repository = ServerProfileRepository(store, OrbitServerDiscoveryClient {
            DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE)
        })
        val first = repository.saveProfile(null, "First", "https://first.example.invalid")
        val second = repository.saveProfile(null, "Second", "https://second.example.invalid")
        repository.setDefault(first.profileId)
        repository.setDefault(second.profileId)
        assertEquals(second.profileId, store.profiles.first().single { it.isDefault }.profileId)

        repository.deleteProfile(second.profileId)
        assertTrue(store.profiles.first().none { it.isDefault })
    }

    @Test
    fun cancellationDuringProfilePersistenceIsNotConvertedToStorageFailure() = runBlocking {
        val store = MemoryProfileStore()
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Compatible(discovered(INSTANCE_A)) },
        ) { NOW }
        val profile = repository.saveProfile(null, "Home", "https://orbit.example.invalid")
        store.upsertFailure = CancellationException("cancelled")

        try {
            repository.testConnection(profile.profileId)
            fail("expected cancellation to propagate")
        } catch (_: CancellationException) {
            assertNull(store.profiles.first().single().instanceId)
        }
    }

    private class MemoryProfileStore : ServerProfileStore {
        private val state = MutableStateFlow<List<ServerProfile>>(emptyList())
        var upsertFailure: Exception? = null
        override val profiles: Flow<List<ServerProfile>> = state

        override suspend fun upsert(profile: ServerProfile) {
            upsertFailure?.let { throw it }
            state.value = (state.value.filterNot { it.profileId == profile.profileId } + profile)
        }

        override suspend fun delete(profileId: String) {
            state.value = state.value.filterNot { it.profileId == profileId }
        }

        override suspend fun setDefault(profileId: String) {
            require(state.value.any { it.profileId == profileId })
            state.value = state.value.map { it.copy(isDefault = it.profileId == profileId) }
        }
    }

    private companion object {
        const val INSTANCE_A = "c72afe01-00b0-4000-8000-000000000001"
        const val INSTANCE_B = "b4b22bc6-3f98-4e4d-929d-90973af99f3b"
        const val NOW = 1_800_000_000_000L

        fun discovered(instanceId: String) = OrbitServerDiscovery(
            instanceId = instanceId,
            product = "orbit",
            apiVersions = listOf(1),
            apiBasePath = "/api/v1",
            serverVersion = "0.4.0-test",
            authModes = listOf("password"),
        )
    }
}
