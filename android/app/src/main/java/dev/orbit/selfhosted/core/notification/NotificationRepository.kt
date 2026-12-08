package dev.orbit.selfhosted.core.notification

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.location.LocationRemoteOperation
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

data class InboxItem(
    val id: String,
    val kind: String,
    val placeAlias: String?,
    val messageKey: String?,
    val createdAt: Instant,
    val readAt: Instant?,
    /** The friend who reset their password; only for viewer_password_reset(_paused) (ADR 0030 §5). */
    val subjectUserId: String? = null,
)

const val KIND_PASSWORD_RESET = "password_reset"
const val KIND_VIEWER_PASSWORD_RESET = "viewer_password_reset"
const val KIND_VIEWER_PASSWORD_RESET_PAUSED = "viewer_password_reset_paused"

data class SosRecipient(val userId: String, val status: String)

data class SosReceipt(val id: String, val status: String, val recipients: List<SosRecipient>)

interface NotificationRemote {
    fun beginNotificationOperation(context: AuthServerContext): LocationRemoteOperation
    fun cancelNotifications(context: AuthServerContext)
    fun inbox(operation: LocationRemoteOperation, accessToken: String): List<InboxItem>
    fun markRead(operation: LocationRemoteOperation, accessToken: String, notificationId: String): InboxItem
    fun acknowledge(
        operation: LocationRemoteOperation,
        accessToken: String,
        notificationId: String,
    ) = Unit
    fun sendSos(
        operation: LocationRemoteOperation,
        accessToken: String,
        recipientIds: List<String>,
        messageKey: String,
        confirmed: Boolean,
    ): SosReceipt
    fun sosStatus(operation: LocationRemoteOperation, accessToken: String, sosId: String): SosReceipt
    fun sendQuickMessage(
        operation: LocationRemoteOperation,
        accessToken: String,
        recipientId: String,
        messageKey: String,
        confirmed: Boolean,
    ): InboxItem
}

interface NotificationDataSource {
    suspend fun inbox(context: AuthServerContext, userId: String): List<InboxItem>
    suspend fun markRead(context: AuthServerContext, userId: String, notificationId: String): InboxItem
    suspend fun sendSos(
        context: AuthServerContext,
        userId: String,
        recipientIds: List<String>,
        messageKey: String,
        confirmed: Boolean,
    ): SosReceipt
    suspend fun sosStatus(context: AuthServerContext, userId: String, sosId: String): SosReceipt
    suspend fun sendQuickMessage(
        context: AuthServerContext,
        userId: String,
        recipientId: String,
        messageKey: String,
        confirmed: Boolean,
    ): InboxItem

    fun cancel(context: AuthServerContext)
}

class NotificationRepository(
    private val authRepository: AuthRepository,
    private val remote: NotificationRemote,
) : NotificationDataSource {
    override suspend fun inbox(context: AuthServerContext, userId: String): List<InboxItem> =
        authenticated(context, userId) { operation, token -> remote.inbox(operation, token) }

    override suspend fun markRead(
        context: AuthServerContext,
        userId: String,
        notificationId: String,
    ): InboxItem = authenticated(context, userId) { operation, token ->
        remote.markRead(operation, token, notificationId)
    }

    suspend fun acknowledge(
        context: AuthServerContext,
        userId: String,
        notificationId: String,
    ) = authenticated(context, userId) { operation, token ->
        remote.acknowledge(operation, token, notificationId)
    }

    override suspend fun sendSos(
        context: AuthServerContext,
        userId: String,
        recipientIds: List<String>,
        messageKey: String,
        confirmed: Boolean,
    ): SosReceipt = authenticated(context, userId) { operation, token ->
        remote.sendSos(operation, token, recipientIds, messageKey, confirmed)
    }

    override suspend fun sosStatus(context: AuthServerContext, userId: String, sosId: String): SosReceipt =
        authenticated(context, userId) { operation, token -> remote.sosStatus(operation, token, sosId) }

    override suspend fun sendQuickMessage(
        context: AuthServerContext,
        userId: String,
        recipientId: String,
        messageKey: String,
        confirmed: Boolean,
    ): InboxItem = authenticated(context, userId) { operation, token ->
        remote.sendQuickMessage(operation, token, recipientId, messageKey, confirmed)
    }

    override fun cancel(context: AuthServerContext) = remote.cancelNotifications(context)

    private suspend fun <T> authenticated(
        context: AuthServerContext,
        userId: String,
        action: (LocationRemoteOperation, String) -> T,
    ): T = withContext(Dispatchers.IO) {
        authRepository.withAuthenticatedAccess(context, userId) { _, token ->
            action(remote.beginNotificationOperation(context), token)
        }
    }
}
