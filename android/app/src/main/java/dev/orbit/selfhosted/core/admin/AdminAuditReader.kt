package dev.orbit.selfhosted.core.admin

import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import dev.orbit.selfhosted.core.device.OkHttpDeviceTransport
import java.math.BigInteger
import java.net.URI
import java.time.Instant
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

data class AdminAuditEvent(
    val id: String,
    val actorId: String,
    val action: String,
    val targetType: String,
    val targetId: String,
    val result: String,
    val requestId: String,
    val occurredAt: Instant,
)

data class AdminAuditSnapshot(
    val items: List<AdminAuditEvent>,
    val nextCursor: String?,
)

interface AdminAuditReader {
    suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminAuditSnapshot

    fun cancel(context: AuthServerContext)
}

class AdminAuditException(cause: Throwable? = null) :
    Exception("Admin audit events are unavailable", cause)

class HttpAdminAuditReader(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminAuditReader {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminAuditSnapshot {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthElevationRejectedException()
        if (cursor != null && !isValidCursor(cursor)) throw AdminAuditException()

        val contextKey = contextKey(context)
        val generation = generations.computeIfAbsent(contextKey) { AtomicLong() }
        val expectedGeneration = generation.get()
        val callerContext = currentCoroutineContext()

        return withContext(ioDispatcher) {
            val response = try {
                transport.execute(
                    contextKey = contextKey,
                    url = buildUrl(context, cursor),
                    method = "GET",
                    headers = mapOf(
                        "Accept" to "application/json",
                        "Authorization" to "Bearer $elevationToken",
                        "Cache-Control" to "no-store",
                    ),
                    body = null,
                    maxResponseBytes = MAX_RESPONSE_BYTES,
                    shouldCancel = {
                        !callerContext.isActive || generation.get() != expectedGeneration
                    },
                )
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: Exception) {
                callerContext.ensureActive()
                if (generation.get() != expectedGeneration) {
                    throw CancellationException("Admin request context changed")
                }
                throw AdminAuditException(error)
            }
            callerContext.ensureActive()
            if (generation.get() != expectedGeneration) {
                throw CancellationException("Admin request context changed")
            }
            if (!hasNoStore(response.cacheControl)) throw AdminAuditException()
            when (response.statusCode) {
                200 -> parse(response.body, cursor)
                401 -> throw AuthElevationRejectedException()
                403 -> throw AuthForbiddenException()
                else -> throw AdminAuditException()
            }
        }
    }

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    private fun parse(body: ByteArray, requestedCursor: String?): AdminAuditSnapshot {
        if (body.size > MAX_RESPONSE_BYTES) throw AdminAuditException()
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (error: JSONException) {
            throw AdminAuditException(error)
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) {
            throw AdminAuditException()
        }

        val rawNextCursor = payload.opt("next_cursor")
        val nextCursor = when (rawNextCursor) {
            JSONObject.NULL -> null
            is String -> rawNextCursor.takeIf(::isValidCursor) ?: throw AdminAuditException()
            else -> throw AdminAuditException()
        }
        val values = payload.optJSONArray("items") ?: throw AdminAuditException()
        if (values.length() > PAGE_LIMIT) throw AdminAuditException()
        val items = (0 until values.length()).map { index -> parseItem(values, index) }

        if (items.zipWithNext().any { (previous, next) ->
                BigInteger(previous.id) <= BigInteger(next.id)
            }
        ) {
            throw AdminAuditException()
        }
        if (requestedCursor != null &&
            items.any { BigInteger(it.id) >= BigInteger(requestedCursor) }
        ) {
            throw AdminAuditException()
        }
        if (nextCursor != null && items.lastOrNull()?.id != nextCursor) {
            throw AdminAuditException()
        }

        return AdminAuditSnapshot(items, nextCursor)
    }

    private fun parseItem(items: JSONArray, index: Int): AdminAuditEvent {
        val item = try {
            items.getJSONObject(index)
        } catch (error: JSONException) {
            throw AdminAuditException(error)
        }
        if (item.keys().asSequence().toSet() != EVENT_FIELDS) throw AdminAuditException()

        val id = item.string("id")
        if (!isValidCursor(id)) throw AdminAuditException()
        val actorId = item.string("actor_id")
        val targetId = item.string("target_id")
        if (!isUuid(actorId) || !isUuid(targetId)) throw AdminAuditException()

        val action = item.string("action")
        if (action !in AUDIT_ACTIONS) throw AdminAuditException()
        val targetType = item.string("target_type")
        if (targetType !in AUDIT_TARGET_TYPES ||
            (targetType == "server_settings") != (action == "admin.registration_policy.changed")
        ) {
            throw AdminAuditException()
        }
        val result = item.string("result")
        if (result !in AUDIT_RESULTS) throw AdminAuditException()
        val requestId = item.string("request_id")
        if (requestId.length > MAX_REQUEST_ID_LENGTH ||
            requestId.any { it.code !in PRINTABLE_ASCII_MIN..PRINTABLE_ASCII_MAX }
        ) {
            throw AdminAuditException()
        }
        val occurredAt = runCatching { Instant.parse(item.string("occurred_at")) }
            .getOrElse { throw AdminAuditException() }

        return AdminAuditEvent(
            id = id,
            actorId = actorId,
            action = action,
            targetType = targetType,
            targetId = targetId,
            result = result,
            requestId = requestId,
            occurredAt = occurredAt,
        )
    }

    private fun buildUrl(context: AuthServerContext, cursor: String?): URI {
        val base = runCatching { URI(context.baseUrl) }
            .getOrElse { throw AdminAuditException() }
        val rawPath = base.rawPath.orEmpty()
        val segments = rawPath.split('/')
        if (!base.scheme.equals("https", ignoreCase = true) ||
            base.host.isNullOrBlank() ||
            base.rawUserInfo != null ||
            base.rawQuery != null ||
            base.rawFragment != null ||
            context.apiBasePath != API_BASE_PATH ||
            !isUuid(context.instanceId) ||
            ENCODED_PATH_SEPARATOR.containsMatchIn(rawPath) ||
            ENCODED_DOT.containsMatchIn(rawPath) ||
            segments.any { it == "." || it == ".." }
        ) {
            throw AdminAuditException()
        }
        val prefix = rawPath.trimEnd('/')
        val query = buildString {
            append("limit=")
            append(PAGE_LIMIT)
            if (cursor != null) {
                append("&cursor=")
                append(cursor)
            }
        }
        return runCatching {
            URI(
                "https",
                null,
                base.host.lowercase(),
                if (base.port == 443) -1 else base.port,
                "$prefix$API_BASE_PATH$AUDIT_PATH",
                query,
                null,
            )
        }.getOrElse { throw AdminAuditException() }
    }

    private fun JSONObject.string(name: String): String =
        opt(name) as? String ?: throw AdminAuditException()

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private fun isValidCursor(value: String): Boolean =
        CURSOR.matches(value) && value.toLongOrNull()?.let { it > 0 } == true

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val AUDIT_PATH = "/admin/audit-events"
        const val PAGE_LIMIT = 50
        const val MAX_RESPONSE_BYTES = 64 * 1024
        const val MAX_REQUEST_ID_LENGTH = 128
        const val PRINTABLE_ASCII_MIN = 0x21
        const val PRINTABLE_ASCII_MAX = 0x7e
        const val TARGET_TYPE_USER = "user"
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val CURSOR = Regex("^[1-9][0-9]*$")
        val RESPONSE_FIELDS = setOf("items", "next_cursor")
        val EVENT_FIELDS = setOf(
            "id",
            "actor_id",
            "action",
            "target_type",
            "target_id",
            "result",
            "request_id",
            "occurred_at",
        )
        val AUDIT_ACTIONS = setOf(
            "admin.user.role_changed",
            "admin.owner.transferred",
            "admin.user.suspended",
            "admin.user.reactivated",
            "admin.user.invitation_permission_changed",
            "admin.registration_policy.changed",
            "auth.recovery_codes.regenerated",
            "auth.password_recovered",
            "admin.user.password_reset_issued",
            "admin.user.password_reset_revoked",
            "auth.mfa_reset",
            "auth.device_link.approved",
        )
        val AUDIT_TARGET_TYPES = setOf("user", "server_settings")
        val AUDIT_RESULTS = setOf("success", "denied", "failed")
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
