package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.device.ServerDeviceIdentity
import java.util.UUID
import java.util.concurrent.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

sealed interface LocationUploadOutcome {
    data class Uploaded(val receipt: LocationIngestReceipt) : LocationUploadOutcome
    data object Queued : LocationUploadOutcome
}

data class LocationQueueFlushResult(
    val uploaded: Int,
    val discarded: Int,
    val remaining: Int,
)

class LocationRepository(
    private val authRepository: AuthRepository,
    private val remote: LocationRemote,
    private val queueStore: LocationQueueStore,
    private val installationId: InstallationIdProvider,
    private val nowMillis: () -> Long = System::currentTimeMillis,
) : LocationSnapshotSource {
    suspend fun uploadFix(
        context: AuthServerContext,
        expectedUserId: String,
        fix: LocationFix,
        batterySharingEnabled: Boolean,
    ): LocationUploadOutcome = withContext(Dispatchers.IO) {
        val scope = scope(context, expectedUserId)
        val sample = LocationSampleFactory.create(
            fix = fix,
            deviceId = scope.deviceId,
            nowMillis = nowMillis(),
            batterySharingEnabled = batterySharingEnabled,
        ) ?: throw LocationSampleRejectedException()

        val flushed = flush(context, expectedUserId, scope)
        if (flushed.remaining > 0) {
            queueStore.enqueue(scope, sample, nowMillis())
            return@withContext LocationUploadOutcome.Queued
        }
        if (flushed.uploaded > 0) delay(MINIMUM_UPLOAD_SPACING_MILLIS)
        sendOrQueue(context, expectedUserId, scope, sample)
    }

    suspend fun flush(context: AuthServerContext, expectedUserId: String): LocationQueueFlushResult =
        withContext(Dispatchers.IO) {
            val scope = scope(context, expectedUserId)
            flush(context, expectedUserId, scope)
        }

    suspend fun ownLatest(context: AuthServerContext, expectedUserId: String): VisibleLocation? =
        withContext(Dispatchers.IO) {
            withAuthenticated(context, expectedUserId) { operation, accessToken ->
                remote.ownLatest(operation, accessToken)
            }
        }

    suspend fun friendsLatest(context: AuthServerContext, expectedUserId: String): List<VisibleLocation> =
        withContext(Dispatchers.IO) {
            withAuthenticated(context, expectedUserId) { operation, accessToken ->
                remote.friendsLatest(operation, accessToken)
            }
        }

    override suspend fun loadSnapshot(
        context: AuthServerContext,
        expectedUserId: String,
    ): LocationSnapshot {
        val own = ownLatest(context, expectedUserId)
        val friends = friendsLatest(context, expectedUserId)
        return LocationSnapshot(own, friends)
    }

    suspend fun clearScope(context: AuthServerContext, expectedUserId: String) = withContext(Dispatchers.IO) {
        remote.cancel(context)
        queueStore.clear(scope(context, expectedUserId))
    }

    fun cancel(context: AuthServerContext) {
        remote.cancel(context)
    }

    private suspend fun flush(
        context: AuthServerContext,
        expectedUserId: String,
        scope: LocationQueueScope,
    ): LocationQueueFlushResult {
        var uploaded = 0
        var discarded = 0
        val now = nowMillis()
        val samples = queueStore.read(scope, now).sortedBy { it.recordedAt }
        for (sample in samples.take(MAX_FLUSH_BATCH)) {
            try {
                val operation = remote.beginOperation(context)
                authRepository.withAuthenticatedAccess(context, expectedUserId) { _, accessToken ->
                    remote.ingest(operation, accessToken, sample)
                }
                queueStore.remove(scope, sample.clientEventId, nowMillis())
                uploaded += 1
                if (uploaded < MAX_FLUSH_BATCH && uploaded < samples.size) {
                    delay(MINIMUM_UPLOAD_SPACING_MILLIS)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: AuthUnauthorizedException) {
                queueStore.clear(scope)
                throw error
            } catch (error: AuthForbiddenException) {
                queueStore.clear(scope)
                throw error
            } catch (_: LocationTransientException) {
                break
            } catch (_: AuthRateLimitedException) {
                break
            } catch (_: LocationRequestRejectedException) {
                queueStore.remove(scope, sample.clientEventId, nowMillis())
                discarded += 1
            }
        }
        val remaining = queueStore.read(scope, nowMillis()).size
        return LocationQueueFlushResult(
            uploaded = uploaded,
            discarded = discarded,
            remaining = remaining,
        )
    }

    private suspend fun sendOrQueue(
        context: AuthServerContext,
        expectedUserId: String,
        scope: LocationQueueScope,
        sample: LocationSample,
    ): LocationUploadOutcome {
        try {
            val receipt = authRepository.withAuthenticatedAccess(context, expectedUserId) { _, accessToken ->
                remote.ingest(remote.beginOperation(context), accessToken, sample)
            }
            return LocationUploadOutcome.Uploaded(receipt)
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthUnauthorizedException) {
            queueStore.clear(scope)
            throw error
        } catch (error: AuthForbiddenException) {
            queueStore.clear(scope)
            throw error
        } catch (_: LocationTransientException) {
            queueStore.enqueue(scope, sample, nowMillis())
            return LocationUploadOutcome.Queued
        } catch (_: AuthRateLimitedException) {
            queueStore.enqueue(scope, sample, nowMillis())
            return LocationUploadOutcome.Queued
        }
    }

    private suspend fun <T> withAuthenticated(
        context: AuthServerContext,
        expectedUserId: String,
        action: suspend (LocationRemoteOperation, String) -> T,
    ): T {
        val locationOperation = remote.beginOperation(context)
        return authRepository.withAuthenticatedAccess(context, expectedUserId) { _, accessToken ->
            action(locationOperation, accessToken)
        }
    }

    private fun scope(context: AuthServerContext, expectedUserId: String): LocationQueueScope {
        require(UUID.fromString(context.instanceId).toString() == context.instanceId.lowercase())
        require(UUID.fromString(expectedUserId).toString() == expectedUserId.lowercase())
        val installId = installationId.getOrCreate()
        val deviceId = ServerDeviceIdentity.derive(context, expectedUserId, installId)
        return LocationQueueScope(
            instanceId = context.instanceId,
            baseUrl = context.baseUrl,
            userId = expectedUserId,
            deviceId = deviceId,
        )
    }

    private companion object {
        const val MAX_FLUSH_BATCH = 5
        const val MINIMUM_UPLOAD_SPACING_MILLIS = 1_100L
    }
}
