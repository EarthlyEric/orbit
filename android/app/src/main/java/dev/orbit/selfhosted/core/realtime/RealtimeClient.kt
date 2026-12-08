package dev.orbit.selfhosted.core.realtime

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.URI
import java.time.Instant
import java.util.UUID
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import org.json.JSONTokener
import kotlin.random.Random

data class RealtimeTicket(val value: String, val expiresAt: Instant)

enum class RealtimeConnectionState {
    CONNECTING,
    CONNECTED,
    RECONNECTING,
}

interface RealtimeConnection {
    suspend fun runReconnecting(
        context: AuthServerContext,
        expectedUserId: String,
        onState: (RealtimeConnectionState) -> Unit,
        onSnapshotInvalidated: () -> Unit,
        onNotificationInvalidated: () -> Unit = {},
        onOwnerLocationUnavailable: (String) -> Unit = {},
    )
}

class RealtimeClient(
    private val authRepository: AuthRepository,
    private val httpClient: OkHttpClient = newHttpClient(),
    private val webSocketClient: OkHttpClient = newWebSocketClient(),
    private val now: () -> Instant = Instant::now,
) : RealtimeConnection {
    override suspend fun runReconnecting(
        context: AuthServerContext,
        expectedUserId: String,
        onState: (RealtimeConnectionState) -> Unit,
        onSnapshotInvalidated: () -> Unit,
        onNotificationInvalidated: () -> Unit,
        onOwnerLocationUnavailable: (String) -> Unit,
    ) {
        var backoffMillis = INITIAL_BACKOFF_MILLIS
        var firstAttempt = true
        while (currentCoroutineContext().isActive) {
            onState(
                if (firstAttempt) {
                    RealtimeConnectionState.CONNECTING
                } else {
                    RealtimeConnectionState.RECONNECTING
                },
            )
            firstAttempt = false
            var connectedForMillis = 0L
            try {
                connectedForMillis =
                    connectOnce(
                        context,
                        expectedUserId,
                        onState,
                        onSnapshotInvalidated,
                        onNotificationInvalidated,
                        onOwnerLocationUnavailable,
                    )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (unauthorized: AuthUnauthorizedException) {
                throw unauthorized
            } catch (forbidden: AuthForbiddenException) {
                throw forbidden
            } catch (_: Exception) {
                onState(RealtimeConnectionState.RECONNECTING)
            }
            currentCoroutineContext().ensureActive()
            val delayMillis = if (RealtimeProtocol.isStableConnection(connectedForMillis)) {
                INITIAL_BACKOFF_MILLIS
            } else {
                backoffMillis
            }
            backoffMillis = RealtimeProtocol.nextBackoffMillis(backoffMillis, connectedForMillis)
            delay(delayMillis + Random.nextLong(0, BACKOFF_JITTER_MILLIS))
        }
    }

    private suspend fun connectOnce(
        context: AuthServerContext,
        expectedUserId: String,
        onState: (RealtimeConnectionState) -> Unit,
        onSnapshotInvalidated: () -> Unit,
        onNotificationInvalidated: () -> Unit,
        onOwnerLocationUnavailable: (String) -> Unit,
    ): Long {
        val ticket = issueTicket(context, expectedUserId)
        if (!RealtimeProtocol.isTicketExpiryAcceptable(ticket.expiresAt, now())) {
            throw RealtimeProtocolException()
        }
        val completion = CompletableDeferred<Unit>()
        val subscriptionReadyAtNanos = AtomicLong(0L)
        val socket = webSocketClient.newWebSocket(
            Request.Builder().url(webSocketUrl(context).toString()).build(),
            object : WebSocketListener() {
                private var sentSubscription = false
                private var subscribed = false

                override fun onOpen(webSocket: WebSocket, response: Response) {
                    if (!webSocket.send(authFrame(ticket.value))) {
                        webSocket.cancel()
                        completion.complete(Unit)
                    }
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    if (text.toByteArray(Charsets.UTF_8).size > MAX_SERVER_FRAME_BYTES) {
                        webSocket.close(PROTOCOL_ERROR, "frame too large")
                        completion.complete(Unit)
                        return
                    }
                    val envelope = try {
                        parseEnvelope(text)
                    } catch (_: Exception) {
                        webSocket.close(PROTOCOL_ERROR, "invalid frame")
                        completion.complete(Unit)
                        return
                    }
                    when (envelope.type) {
                        "session.ready" -> {
                            if (sentSubscription || !webSocket.send(subscriptionFrame())) {
                                webSocket.close(PROTOCOL_ERROR, "invalid session state")
                                completion.complete(Unit)
                            } else {
                                sentSubscription = true
                            }
                        }
                        "subscription.ready" -> {
                            if (!sentSubscription || subscribed ||
                                envelope.payload.optString("channel") != FRIENDS_LATEST_CHANNEL
                            ) {
                                webSocket.close(PROTOCOL_ERROR, "invalid subscription")
                                completion.complete(Unit)
                            } else {
                                subscribed = true
                                onState(RealtimeConnectionState.CONNECTED)
                                subscriptionReadyAtNanos.set(System.nanoTime())
                                onSnapshotInvalidated()
                            }
                        }
                        "location.updated", "location.removed", "sharing.revoked" -> {
                            val fields = envelope.payload.keys().asSequence().toSet()
                            if (!subscribed) {
                                webSocket.close(PROTOCOL_ERROR, "event before subscription")
                                completion.complete(Unit)
                            } else if (envelope.type == "location.updated") {
                                onSnapshotInvalidated()
                            } else {
                                val ownerId = envelope.payload.optString("owner_id")
                                val dispatched = RealtimeProtocol.dispatchOwnerUnavailableEvent(
                                    eventType = envelope.type,
                                    fields = fields,
                                    ownerId = ownerId,
                                    grantRevision = envelope.payload.opt("grant_revision"),
                                    onOwnerLocationUnavailable = onOwnerLocationUnavailable,
                                    onSnapshotInvalidated = onSnapshotInvalidated,
                                )
                                if (!dispatched) {
                                    val reason = if (envelope.type == "location.removed") {
                                        "invalid location removal"
                                    } else {
                                        "invalid sharing revocation"
                                    }
                                    webSocket.close(PROTOCOL_ERROR, reason)
                                    completion.complete(Unit)
                                }
                            }
                        }
                        "notification.created" -> {
                            val payloadKeys = envelope.payload.keys().asSequence().toSet()
                            val notificationId = envelope.payload.optString("notification_id")
                            // Inbox events target the authenticated session, not the friends.latest channel.
                            if (!sentSubscription ||
                                !RealtimeProtocol.isValidNotificationCreatedPayload(payloadKeys, notificationId)
                            ) {
                                webSocket.close(PROTOCOL_ERROR, "invalid notification event")
                                completion.complete(Unit)
                            } else {
                                onNotificationInvalidated()
                            }
                        }
                        "pong" -> {
                            if (!subscribed) {
                                webSocket.close(PROTOCOL_ERROR, "pong before subscription")
                                completion.complete(Unit)
                            }
                        }
                        else -> {
                            webSocket.close(PROTOCOL_ERROR, "unsupported event")
                            completion.complete(Unit)
                        }
                    }
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    onState(RealtimeConnectionState.RECONNECTING)
                    completion.complete(Unit)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    onState(RealtimeConnectionState.RECONNECTING)
                    completion.complete(Unit)
                }
            },
        )
        try {
            completion.await()
        } finally {
            socket.close(NORMAL_CLOSURE, "screen closed")
            socket.cancel()
        }
        val connectedAt = subscriptionReadyAtNanos.get()
        return if (connectedAt == 0L) {
            0L
        } else {
            TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - connectedAt)
        }
    }

    private suspend fun issueTicket(context: AuthServerContext, expectedUserId: String): RealtimeTicket =
        withContext(Dispatchers.IO) {
            authRepository.withAuthenticatedAccess(context, expectedUserId) { _, accessToken ->
                createTicket(context, accessToken)
            }
        }

    private fun createTicket(context: AuthServerContext, accessToken: String): RealtimeTicket {
        val url = apiUrl(context, TICKET_PATH)
        val request = Request.Builder()
            .url(url.toString())
            .header("Authorization", "Bearer $accessToken")
            .header("Accept", "application/json")
            .header("Cache-Control", "no-store")
            .post("{}".toRequestBody(JSON_MEDIA_TYPE))
            .build()
        httpClient.newCall(request).execute().use { response ->
            if (!hasNoStore(response.header("Cache-Control"))) {
                throw RealtimeProtocolException()
            }
            when (response.code) {
                200 -> Unit
                401 -> throw AuthUnauthorizedException()
                403 -> throw AuthForbiddenException()
                429 -> throw AuthRateLimitedException()
                else -> throw RealtimeProtocolException()
            }
            val responseBody = response.body ?: throw RealtimeProtocolException()
            if (responseBody.contentLength() > MAX_HTTP_RESPONSE_BYTES) throw RealtimeProtocolException()
            val bytes = responseBody.byteStream().use { input ->
                readBounded(input, MAX_HTTP_RESPONSE_BYTES)
            }
            val tokener = JSONTokener(bytes.toString(Charsets.UTF_8))
            val json = tokener.nextValue() as? JSONObject ?: throw RealtimeProtocolException()
            if (tokener.nextClean() != 0.toChar()) throw RealtimeProtocolException()
            val ticket = json.getString("ticket")
            if (!OPAQUE_TICKET.matches(ticket)) throw RealtimeProtocolException()
            return RealtimeTicket(ticket, Instant.parse(json.getString("expires_at")))
        }
    }

    private fun apiUrl(context: AuthServerContext, path: String): URI =
        RealtimeProtocol.apiUrl(context, path)

    internal fun webSocketUrl(context: AuthServerContext): URI =
        RealtimeProtocol.webSocketUrl(context)

    private fun hasNoStore(value: String?): Boolean =
        value.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun parseEnvelope(text: String): ServerEnvelope {
        val tokener = JSONTokener(text)
        val json = tokener.nextValue() as? JSONObject ?: throw RealtimeProtocolException()
        if (tokener.nextClean() != 0.toChar() || json.optInt("v") != 1) {
            throw RealtimeProtocolException()
        }
        val type = json.optString("type")
        val payload = json.optJSONObject("payload") ?: throw RealtimeProtocolException()
        return ServerEnvelope(type, payload)
    }

    internal fun authFrame(ticket: String): String = RealtimeProtocol.authFrame(ticket)

    internal fun subscriptionFrame(): String =
        RealtimeProtocol.subscriptionFrame()

    private data class ServerEnvelope(val type: String, val payload: JSONObject)

    private fun readBounded(input: InputStream, maxBytes: Int): ByteArray {
        val output = ByteArrayOutputStream()
        val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            if (output.size() + count > maxBytes) throw RealtimeProtocolException()
            output.write(buffer, 0, count)
        }
        return output.toByteArray()
    }

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val TICKET_PATH = "/realtime/ticket"
        const val WS_PATH = "/ws"
        const val FRIENDS_LATEST_CHANNEL = "friends.latest"
        const val MAX_HTTP_RESPONSE_BYTES = 8 * 1024
        const val MAX_SERVER_FRAME_BYTES = 256 * 1024
        const val INITIAL_BACKOFF_MILLIS = 1_000L
        const val MAX_BACKOFF_MILLIS = 30_000L
        const val BACKOFF_JITTER_MILLIS = 500L
        const val NORMAL_CLOSURE = 1000
        const val PROTOCOL_ERROR = 1002
        val OPAQUE_TICKET = Regex("^[A-Za-z0-9_-]{43}$")
        val JSON_MEDIA_TYPE = "application/json; charset=utf-8".toMediaType()

        fun newHttpClient(): OkHttpClient = OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .cache(null)
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(8, TimeUnit.SECONDS)
            .callTimeout(8, TimeUnit.SECONDS)
            .build()

        fun newWebSocketClient(): OkHttpClient = OkHttpClient.Builder()
            .followRedirects(false)
            .followSslRedirects(false)
            .cache(null)
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(0, TimeUnit.MILLISECONDS)
            .build()
    }
}

internal object RealtimeProtocol {
    fun dispatchOwnerUnavailableEvent(
        eventType: String,
        fields: Set<String>,
        ownerId: String,
        grantRevision: Any?,
        onOwnerLocationUnavailable: (String) -> Unit,
        onSnapshotInvalidated: () -> Unit,
    ): Boolean {
        val valid = when (eventType) {
            "location.removed" -> isValidLocationRemovedPayload(fields, ownerId)
            "sharing.revoked" -> isValidSharingRevokedPayload(fields, ownerId, grantRevision)
            else -> false
        }
        if (!valid) return false
        onOwnerLocationUnavailable(ownerId)
        onSnapshotInvalidated()
        return true
    }

    fun isValidLocationRemovedPayload(fields: Set<String>, ownerId: String): Boolean =
        fields == setOf("owner_id") && OPAQUE_NOTIFICATION_ID.matches(ownerId)

    fun isValidSharingRevokedPayload(fields: Set<String>, ownerId: String, grantRevision: Any?): Boolean =
        fields == setOf("owner_id", "grant_revision") &&
            OPAQUE_NOTIFICATION_ID.matches(ownerId) &&
            ((grantRevision is Int && grantRevision >= 0) ||
                (grantRevision is Long && grantRevision >= 0L))

    fun isValidNotificationCreatedPayload(fields: Set<String>, notificationId: String): Boolean =
        fields == setOf("notification_id") && OPAQUE_NOTIFICATION_ID.matches(notificationId)

    // The server still enforces its 30-second TTL; allow bounded local/server clock skew here.
    fun isTicketExpiryAcceptable(expiresAt: Instant, now: Instant): Boolean =
        expiresAt.isAfter(now) &&
            !expiresAt.isAfter(now.plusSeconds(MAX_TICKET_SECONDS + MAX_TICKET_CLOCK_SKEW_SECONDS))

    fun isStableConnection(connectedForMillis: Long): Boolean =
        connectedForMillis >= STABLE_CONNECTION_MILLIS

    fun nextBackoffMillis(currentMillis: Long, connectedForMillis: Long): Long =
        if (isStableConnection(connectedForMillis)) {
            INITIAL_BACKOFF_MILLIS
        } else {
            (currentMillis * 2).coerceAtMost(MAX_BACKOFF_MILLIS)
        }

    fun apiUrl(context: AuthServerContext, path: String): URI {
        val base = safeBase(context)
        val prefix = base.rawPath.orEmpty().trimEnd('/')
        return URI(
            "https",
            null,
            base.host.lowercase(),
            if (base.port == 443) -1 else base.port,
            "$prefix${context.apiBasePath}$path",
            null,
            null,
        )
    }

    fun webSocketUrl(context: AuthServerContext): URI {
        val base = safeBase(context)
        val prefix = base.rawPath.orEmpty().trimEnd('/')
        return URI(
            "wss",
            null,
            base.host.lowercase(),
            if (base.port == 443) -1 else base.port,
            "$prefix${context.apiBasePath}/ws",
            null,
            null,
        )
    }

    fun authFrame(ticket: String): String {
        if (!OPAQUE_TICKET.matches(ticket)) throw RealtimeProtocolException()
        return """{"v":1,"type":"auth","ticket":"$ticket"}"""
    }

    fun subscriptionFrame(): String =
        """{"v":1,"type":"subscribe","channel":"friends.latest"}"""

    private fun safeBase(context: AuthServerContext): URI {
        val base = runCatching { URI(context.baseUrl) }.getOrElse { throw RealtimeProtocolException() }
        val rawPath = base.rawPath.orEmpty()
        if (!base.scheme.equals("https", ignoreCase = true) ||
            base.host.isNullOrBlank() ||
            base.rawUserInfo != null ||
            base.rawQuery != null ||
            base.rawFragment != null ||
            context.apiBasePath != API_BASE_PATH ||
            !isUuid(context.instanceId) ||
            PATH_TRAVERSAL.containsMatchIn(rawPath) ||
            rawPath.split('/').any { it == "." || it == ".." }
        ) {
            throw RealtimeProtocolException()
        }
        return base
    }

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private const val API_BASE_PATH = "/api/v1"
    private const val MAX_TICKET_SECONDS = 30L
    private const val MAX_TICKET_CLOCK_SKEW_SECONDS = 5L
    private const val INITIAL_BACKOFF_MILLIS = 1_000L
    private const val MAX_BACKOFF_MILLIS = 30_000L
    private const val STABLE_CONNECTION_MILLIS = 60_000L
    private val OPAQUE_TICKET = Regex("^[A-Za-z0-9_-]{43}$")
    private val OPAQUE_NOTIFICATION_ID =
        Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
    private val PATH_TRAVERSAL = Regex("%2e|%2f|%5c", RegexOption.IGNORE_CASE)
}

class RealtimeProtocolException(cause: Throwable? = null) : IOException(cause)
