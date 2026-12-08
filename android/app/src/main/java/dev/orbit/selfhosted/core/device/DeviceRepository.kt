package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.InstallationIdProvider

class DeviceRepository(
    private val authRepository: AuthRepository,
    private val remote: DeviceRemote,
    private val installationId: InstallationIdProvider,
) {
    fun currentDeviceId(context: AuthServerContext, expectedUserId: String): String =
        ServerDeviceIdentity.derive(
            context,
            expectedUserId,
            installationId.getOrCreate(),
        )

    suspend fun list(context: AuthServerContext, expectedUserId: String): List<RegisteredDeviceInfo> =
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            remote.list(remote.beginOperation(context), token)
        }

    suspend fun updateCurrent(
        context: AuthServerContext,
        expectedUserId: String,
        update: DevicePreferencesUpdate,
    ): RegisteredDeviceInfo =
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            val currentDeviceId = currentDeviceId(context, expectedUserId)
            remote.update(remote.beginOperation(context), token, currentDeviceId, update)
        }

    suspend fun updatePreferences(
        context: AuthServerContext,
        expectedUserId: String,
        deviceId: String,
        update: DevicePreferencesUpdate,
    ): RegisteredDeviceInfo =
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            remote.update(remote.beginOperation(context), token, deviceId, update)
        }

    suspend fun revoke(
        context: AuthServerContext,
        expectedUserId: String,
        deviceId: String,
    ) {
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            remote.revoke(remote.beginOperation(context), token, deviceId)
        }
    }

    suspend fun pushVapidPublicKey(
        context: AuthServerContext,
        expectedUserId: String,
    ): String = authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
        remote.pushVapidPublicKey(remote.beginOperation(context), token)
    }

    suspend fun putPushSubscription(
        context: AuthServerContext,
        expectedUserId: String,
        deviceId: String,
        subscription: PushSubscriptionInput,
    ) {
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            remote.putPushSubscription(remote.beginOperation(context), token, deviceId, subscription)
        }
    }

    suspend fun deletePushSubscription(
        context: AuthServerContext,
        expectedUserId: String,
        deviceId: String,
    ) {
        authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            remote.deletePushSubscription(remote.beginOperation(context), token, deviceId)
        }
    }

    fun cancel(context: AuthServerContext) = remote.cancel(context)
}
