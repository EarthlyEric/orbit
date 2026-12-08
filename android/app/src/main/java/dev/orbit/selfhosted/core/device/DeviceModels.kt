package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.time.Instant

data class RegisteredDeviceInfo(
    val id: String,
    val name: String,
    val platform: String,
    val appVersion: String?,
    val isPrimary: Boolean,
    val status: String,
    val lastSeenAt: Instant?,
    val batteryPercent: Int?,
    val batteryShared: Boolean,
)

data class DevicePreferencesUpdate(
    val isPrimary: Boolean? = null,
    val batteryShared: Boolean? = null,
)

data class PushSubscriptionInput(
    val endpoint: String,
    val p256dh: String,
    val auth: String,
)

data class DeviceRemoteOperation(
    val context: AuthServerContext,
    val generation: Long,
)

interface DeviceRemote {
    fun beginOperation(context: AuthServerContext): DeviceRemoteOperation
    fun cancel(context: AuthServerContext)
    fun list(operation: DeviceRemoteOperation, accessToken: String): List<RegisteredDeviceInfo>
    fun update(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
        update: DevicePreferencesUpdate,
    ): RegisteredDeviceInfo
    fun revoke(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
    )
    fun pushVapidPublicKey(
        operation: DeviceRemoteOperation,
        accessToken: String,
    ): String = throw DeviceRemoteException()
    fun putPushSubscription(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
        subscription: PushSubscriptionInput,
    ): Unit = throw DeviceRemoteException()
    fun deletePushSubscription(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
    ): Unit = throw DeviceRemoteException()
}

class DeviceRemoteException(cause: Throwable? = null) : Exception(cause)
class DeviceNotFoundException : Exception()
class DeviceConflictException : Exception()
