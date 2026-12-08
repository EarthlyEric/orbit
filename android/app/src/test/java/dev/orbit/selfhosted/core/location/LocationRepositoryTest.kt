package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import dev.orbit.selfhosted.core.device.ServerDeviceIdentity
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class LocationRepositoryTest {
    @Test
    fun offlineUploadQueuesOnlyInstanceScopedDerivedDeviceSample() = runBlocking {
        val fixture = fixture()
        fixture.locationRemote.failures += LocationTransientException()

        val outcome = fixture.locationRepository.uploadFix(
            fixture.context,
            fixture.profile.id,
            validFix(),
            batterySharingEnabled = false,
        )

        assertEquals(LocationUploadOutcome.Queued, outcome)
        val queuedScope = fixture.queue.samples.entries.single()
        val sample = queuedScope.value.single()
        val expectedDeviceId = ServerDeviceIdentity.derive(fixture.context, fixture.profile.id, INSTALLATION_ID)
        assertEquals(expectedDeviceId, sample.deviceId)
        assertNotEquals(INSTALLATION_ID, sample.deviceId)
        assertEquals(expectedDeviceId, queuedScope.key.deviceId)
    }

    @Test
    fun queuedSamplesFlushBeforeCurrentFixAndUseAuthenticatedRemote() = runBlocking {
        val fixture = fixture()
        val scope = fixture.locationRepository.scopeForTesting(fixture.context, fixture.profile.id)
        val oldSample = validSample(scope.deviceId, recordedAt = NOW - 30_000)
        fixture.queue.enqueue(scope, oldSample, NOW - 25_000)

        val outcome = fixture.locationRepository.uploadFix(
            fixture.context,
            fixture.profile.id,
            validFix(recordedAtMillis = NOW - 5_000),
            batterySharingEnabled = false,
        )

        assertEquals(2, fixture.locationRemote.uploadedSamples.size)
        assertEquals(oldSample.clientEventId, fixture.locationRemote.uploadedSamples[0].clientEventId)
        assertEquals(NOW - 5_000, fixture.locationRemote.uploadedSamples[1].recordedAt.toEpochMilli())
        assertTrue(fixture.queue.samples.isEmpty())
        assertTrue(outcome is LocationUploadOutcome.Uploaded)
    }

    @Test
    fun unauthorizedOrRevokedDeviceClearsPendingQueue() = runBlocking {
        val fixture = fixture()
        val scope = fixture.locationRepository.scopeForTesting(fixture.context, fixture.profile.id)
        fixture.queue.enqueue(scope, validSample(scope.deviceId), NOW)
        fixture.locationRemote.failures += AuthForbiddenException()

        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { fixture.locationRepository.flush(fixture.context, fixture.profile.id) }
        }
        assertTrue(fixture.queue.samples.isEmpty())
    }

    @Test
    fun normalSessionUnauthorizedClearsQueueAndAuthSession() = runBlocking {
        val fixture = fixture()
        val scope = fixture.locationRepository.scopeForTesting(fixture.context, fixture.profile.id)
        fixture.queue.enqueue(scope, validSample(scope.deviceId), NOW)
        fixture.locationRemote.failures += AuthUnauthorizedException()

        assertThrows(AuthUnauthorizedException::class.java) {
            runBlocking { fixture.locationRepository.flush(fixture.context, fixture.profile.id) }
        }
        assertTrue(fixture.queue.samples.isEmpty())
        assertTrue(fixture.tokenStore.sessions.isEmpty())
    }

    @Test
    fun staleFixIsRejectedBeforeNetworkOrQueue() = runBlocking {
        val fixture = fixture()
        assertThrows(LocationSampleRejectedException::class.java) {
            runBlocking {
                fixture.locationRepository.uploadFix(
                    fixture.context,
                    fixture.profile.id,
                    validFix(recordedAtMillis = NOW - LocationSampleFactory.MAX_QUEUE_SAMPLE_AGE_MILLIS - 1),
                    batterySharingEnabled = false,
                )
            }
        }
        assertTrue(fixture.locationRemote.uploadedSamples.isEmpty())
        assertTrue(fixture.queue.samples.isEmpty())
    }

    private fun fixture(): Fixture {
        val profile = AuthenticatedProfile(USER_ID, "Synthetic User", "user")
        val tokenStore = MemoryAuthTokenStore()
        val scope = AuthScope(CONTEXT.instanceId, CONTEXT.baseUrl, USER_ID, INSTALLATION_ID)
        tokenStore.activate(scope)
        tokenStore.save(
            scope,
            StoredAuthSession(
                accessToken = ACCESS_TOKEN,
                refreshToken = REFRESH_TOKEN,
                accessExpiresAtMillis = NOW + 60_000,
                refreshExpiresAtMillis = NOW + 60 * 60 * 1000,
            ),
        )
        val authRepository = AuthRepository(
            remote = FakeAuthRemote(profile),
            tokenStore = tokenStore,
            installationId = InstallationIdProvider { INSTALLATION_ID },
            nowMillis = { NOW },
            appVersion = "test",
        )
        val queue = MemoryLocationQueueStore()
        val remote = FakeLocationRemote()
        return Fixture(
            context = CONTEXT,
            profile = profile,
            tokenStore = tokenStore,
            queue = queue,
            locationRemote = remote,
            locationRepository = LocationRepository(
                authRepository = authRepository,
                remote = remote,
                queueStore = queue,
                installationId = InstallationIdProvider { INSTALLATION_ID },
                nowMillis = { NOW },
            ),
        )
    }

    private fun validFix(recordedAtMillis: Long = NOW - 10_000) = LocationFix(
        recordedAtMillis = recordedAtMillis,
        latitude = 25.033,
        longitude = 121.5654,
        accuracyMeters = 8f,
        speedMetersPerSecond = 3f,
        speedAccuracyMetersPerSecond = 2f,
        isMock = false,
    )

    private fun validSample(
        deviceId: String,
        recordedAt: Long = NOW - 20_000,
    ) = LocationSample(
        clientEventId = UUID.randomUUID().toString(),
        deviceId = deviceId,
        recordedAt = Instant.ofEpochMilli(recordedAt),
        latitude = 25.033,
        longitude = 121.5654,
        accuracyMeters = 8.0,
        speedMetersPerSecond = 3.0,
        speedAccuracyMetersPerSecond = 2.0,
        batteryPercent = null,
        isCharging = null,
        enqueuedAtMillis = NOW,
    )

    private data class Fixture(
        val context: AuthServerContext,
        val profile: AuthenticatedProfile,
        val tokenStore: MemoryAuthTokenStore,
        val queue: MemoryLocationQueueStore,
        val locationRemote: FakeLocationRemote,
        val locationRepository: LocationRepository,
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
    }

    private class MemoryAuthTokenStore : AuthTokenStore {
        val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String) =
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
            active.remove(Triple(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId))
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            active.remove(Triple(instanceId, canonicalBaseUrl, deviceId))
        }
    }

    private class MemoryLocationQueueStore : LocationQueueStore {
        val samples = mutableMapOf<LocationQueueScope, MutableList<LocationSample>>()

        override fun read(scope: LocationQueueScope, nowMillis: Long): List<LocationSample> =
            samples[scope].orEmpty().filter { sample ->
                nowMillis - sample.recordedAt.toEpochMilli() in 0..LocationSampleFactory.MAX_QUEUE_SAMPLE_AGE_MILLIS &&
                    nowMillis - sample.enqueuedAtMillis in 0..LocationSampleFactory.MAX_QUEUE_SAMPLE_AGE_MILLIS
            }

        override fun enqueue(scope: LocationQueueScope, sample: LocationSample, nowMillis: Long) {
            samples.getOrPut(scope, ::mutableListOf)
                .removeAll { it.clientEventId == sample.clientEventId }
            samples.getOrPut(scope, ::mutableListOf)
                .add(sample.copy(enqueuedAtMillis = nowMillis))
        }

        override fun remove(scope: LocationQueueScope, clientEventId: String, nowMillis: Long) {
            samples[scope]?.let { pending ->
                pending.removeAll { it.clientEventId == clientEventId }
                if (pending.isEmpty()) samples.remove(scope)
            }
        }

        override fun clear(scope: LocationQueueScope) {
            samples.remove(scope)
        }
    }

    private class FakeLocationRemote : LocationRemote {
        val failures = ArrayDeque<Exception>()
        val uploadedSamples = mutableListOf<LocationSample>()

        override fun beginOperation(context: AuthServerContext) = LocationRemoteOperation(context, 0L)
        override fun cancel(context: AuthServerContext) = Unit

        override fun ingest(
            operation: LocationRemoteOperation,
            accessToken: String,
            sample: LocationSample,
        ): LocationIngestReceipt {
            failures.removeFirstOrNull()?.let { throw it }
            uploadedSamples += sample
            return LocationIngestReceipt(sample.clientEventId, Instant.ofEpochMilli(NOW))
        }

        override fun ownLatest(operation: LocationRemoteOperation, accessToken: String): VisibleLocation? = null
        override fun friendsLatest(operation: LocationRemoteOperation, accessToken: String): List<VisibleLocation> = emptyList()
    }

    private fun LocationRepository.scopeForTesting(context: AuthServerContext, userId: String): LocationQueueScope =
        LocationQueueScope(
            instanceId = context.instanceId,
            baseUrl = context.baseUrl,
            userId = userId,
            deviceId = ServerDeviceIdentity.derive(context, userId, INSTALLATION_ID),
        )

    private companion object {
        val CONTEXT = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        const val USER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val INSTALLATION_ID = "4fda3c9a-7b59-4b8d-a8b6-3cf7d4f435b7"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        const val NOW = 1_800_000_000_000L
    }
}
