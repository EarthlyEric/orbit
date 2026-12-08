package dev.orbit.selfhosted.core.notification

import android.app.Activity
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import org.unifiedpush.android.connector.MessagingReceiver
import org.unifiedpush.android.connector.UnifiedPush
import org.unifiedpush.android.connector.data.PushEndpoint
import org.unifiedpush.android.connector.data.PushMessage
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AndroidInstallationIdProvider
import dev.orbit.selfhosted.core.auth.AndroidKeystoreTokenStore
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.device.DeviceRepository
import dev.orbit.selfhosted.core.device.HttpDeviceRemote
import dev.orbit.selfhosted.core.device.PushSubscriptionInput
import dev.orbit.selfhosted.core.location.HttpLocationRemote
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.nio.charset.StandardCharsets
import java.util.UUID

internal data class PushRegistrationContext(
    val server: AuthServerContext,
    val userId: String,
    val deviceId: String,
)

internal enum class PushRegistrationStatus {
    REGISTERING,
    REGISTERED,
    TEMP_UNAVAILABLE,
    FAILED,
    UNREGISTERED,
    MESSAGE_RECEIVED,
    MESSAGE_ACKED,
}

internal object UnifiedPushInstances {
    fun forDevice(server: AuthServerContext, deviceId: String): String =
        "orbit-${server.instanceId}-${deviceId.lowercase()}"
}

internal class PushRegistrationStore(context: Context) {
    private val preferences: SharedPreferences =
        context.applicationContext.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    fun save(instance: String, registration: PushRegistrationContext) {
        preferences.edit()
            .putString("$instance.instance_id", registration.server.instanceId)
            .putString("$instance.base_url", registration.server.baseUrl)
            .putString("$instance.api_base_path", registration.server.apiBasePath)
            .putString("$instance.user_id", registration.userId)
            .putString("$instance.device_id", registration.deviceId)
            .apply()
    }

    fun read(instance: String): PushRegistrationContext? {
        val instanceId = preferences.getString("$instance.instance_id", null) ?: return null
        val baseUrl = preferences.getString("$instance.base_url", null) ?: return null
        val apiBasePath = preferences.getString("$instance.api_base_path", null) ?: return null
        val userId = preferences.getString("$instance.user_id", null) ?: return null
        val deviceId = preferences.getString("$instance.device_id", null) ?: return null
        return runCatching {
            UUID.fromString(instanceId)
            UUID.fromString(userId)
            UUID.fromString(deviceId)
            PushRegistrationContext(
                server = AuthServerContext(instanceId, baseUrl, apiBasePath),
                userId = userId,
                deviceId = deviceId,
            )
        }.getOrNull()
    }

    fun remove(instance: String) {
        preferences.edit()
            .remove("$instance.instance_id")
            .remove("$instance.base_url")
            .remove("$instance.api_base_path")
            .remove("$instance.user_id")
            .remove("$instance.device_id")
            .apply()
    }

    fun setStatus(instance: String, status: PushRegistrationStatus) {
        preferences.edit()
            .putString("$instance.status", status.name)
            .apply()
    }

    fun status(instance: String): PushRegistrationStatus? =
        preferences.getString("$instance.status", null)?.let { value ->
            runCatching { PushRegistrationStatus.valueOf(value) }.getOrNull()
        }

    private companion object {
        const val PREFERENCES = "orbit_unifiedpush_registration"
    }
}

internal class UnifiedPushCoordinator(
    private val authRepository: AuthRepository,
    private val deviceRepository: DeviceRepository,
    private val store: PushRegistrationStore,
) {
    suspend fun register(
        activity: Activity,
        server: AuthServerContext,
        profile: AuthenticatedProfile,
    ) {
        val deviceId = deviceRepository.currentDeviceId(server, profile.id)
        val vapidPublicKey = deviceRepository.pushVapidPublicKey(server, profile.id)
        val instance = UnifiedPushInstances.forDevice(server, deviceId)
        store.save(instance, PushRegistrationContext(server, profile.id, deviceId))
        store.setStatus(instance, PushRegistrationStatus.REGISTERING)
        withContext(Dispatchers.Main.immediate) {
            UnifiedPush.tryUseCurrentOrDefaultDistributor(activity) { available ->
                if (available) {
                    runCatching {
                        UnifiedPush.register(
                            activity,
                            instance,
                            "Orbit",
                            vapidPublicKey,
                        )
                    }.onFailure { store.setStatus(instance, PushRegistrationStatus.FAILED) }
                } else {
                    store.setStatus(instance, PushRegistrationStatus.TEMP_UNAVAILABLE)
                }
            }
        }
    }

    suspend fun unregister(
        context: Context,
        server: AuthServerContext,
        userId: String,
        deviceId: String,
    ) {
        val instance = UnifiedPushInstances.forDevice(server, deviceId)
        runCatching { deviceRepository.deletePushSubscription(server, userId, deviceId) }
        store.remove(instance)
        withContext(Dispatchers.Main.immediate) {
            runCatching { UnifiedPush.unregister(context, instance) }
        }
    }
}

class UnifiedPushMessagingReceiver : MessagingReceiver() {
    override fun onNewEndpoint(context: Context, endpoint: PushEndpoint, instance: String) {
        val registration = PushRegistrationStore(context).read(instance) ?: return
        val keys = endpoint.pubKeySet ?: return
        val store = PushRegistrationStore(context)
        val success = runBlocking(Dispatchers.IO) {
            val auth = newAuthRepository(context)
            runCatching {
                auth.withAuthenticatedAccess(registration.server, registration.userId) { _, token ->
                    HttpDeviceRemote().putPushSubscription(
                        HttpDeviceRemote().beginOperation(registration.server),
                        token,
                        registration.deviceId,
                        PushSubscriptionInput(endpoint.url, keys.pubKey, keys.auth),
                    )
                }
            }.isSuccess
        }
        store.setStatus(
            instance,
            if (success) PushRegistrationStatus.REGISTERED else PushRegistrationStatus.FAILED,
        )
    }

    override fun onMessage(context: Context, message: PushMessage, instance: String) {
        if (!message.decrypted) return
        val notificationId = parseNotificationId(message.content) ?: return
        val registration = PushRegistrationStore(context).read(instance) ?: return
        val store = PushRegistrationStore(context)
        store.setStatus(instance, PushRegistrationStatus.MESSAGE_RECEIVED)
        val fetched = runBlocking(Dispatchers.IO) {
            runCatching {
                val notifications = NotificationRepository(
                    newAuthRepository(context),
                    HttpLocationRemote(),
                )
                notifications.inbox(registration.server, registration.userId)
                notifications.acknowledge(registration.server, registration.userId, notificationId)
            }.isSuccess
        }
        if (fetched) {
            store.setStatus(instance, PushRegistrationStatus.MESSAGE_ACKED)
            showGenericNotification(context)
        }
        NotificationInvalidationBus.emit(notificationId)
    }

    override fun onUnregistered(context: Context, instance: String) {
        val registration = PushRegistrationStore(context).read(instance)
        if (registration != null) {
            runBlocking(Dispatchers.IO) {
                runCatching {
                    val auth = newAuthRepository(context)
                    auth.withAuthenticatedAccess(registration.server, registration.userId) { _, token ->
                        HttpDeviceRemote().deletePushSubscription(
                            HttpDeviceRemote().beginOperation(registration.server),
                            token,
                            registration.deviceId,
                        )
                    }
                }
            }
        }
        PushRegistrationStore(context).setStatus(instance, PushRegistrationStatus.UNREGISTERED)
        PushRegistrationStore(context).remove(instance)
    }

    override fun onRegistrationFailed(
        context: Context,
        reason: org.unifiedpush.android.connector.FailedReason,
        instance: String,
    ) {
        PushRegistrationStore(context).setStatus(instance, PushRegistrationStatus.FAILED)
    }

    override fun onTempUnavailable(context: Context, instance: String) {
        PushRegistrationStore(context).setStatus(instance, PushRegistrationStatus.TEMP_UNAVAILABLE)
    }

    private fun newAuthRepository(context: Context): AuthRepository =
        AuthRepository(
            remote = dev.orbit.selfhosted.core.auth.HttpAuthRemote(),
            tokenStore = AndroidKeystoreTokenStore(context),
            installationId = AndroidInstallationIdProvider(context),
        )

    private fun showGenericNotification(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            manager.createNotificationChannel(
                NotificationChannel(
                    CHANNEL_ID,
                    context.getString(R.string.notification_channel_name),
                    NotificationManager.IMPORTANCE_DEFAULT,
                ),
            )
        }
        val notification = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            android.app.Notification.Builder(context, CHANNEL_ID)
        } else {
            android.app.Notification.Builder(context)
        }
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle(context.getString(R.string.notification_push_title))
            .setContentText(context.getString(R.string.notification_push_text))
            .setAutoCancel(true)
            .build()
        runCatching {
            manager.notify(NOTIFICATION_ID, notification)
        }
    }

    private companion object {
        const val CHANNEL_ID = "orbit_messages"
        const val NOTIFICATION_ID = 0x4f524254
    }
}

internal object NotificationInvalidationBus {
    private val events = kotlinx.coroutines.flow.MutableSharedFlow<String>(
        extraBufferCapacity = 16,
    )

    fun emit(notificationId: String) {
        events.tryEmit(notificationId)
    }

    fun events() = events
}

private fun parseNotificationId(bytes: ByteArray): String? {
    val payload = runCatching {
        JSONObject(String(bytes, StandardCharsets.UTF_8))
    }.getOrNull() ?: return null
    val keys = payload.keys().asSequence().toSet()
    if (keys != setOf("notification_id")) return null
    val value = payload.optString("notification_id")
    return runCatching {
        val uuid = UUID.fromString(value)
        if (uuid.toString() == value) value else null
    }.getOrNull()
}
