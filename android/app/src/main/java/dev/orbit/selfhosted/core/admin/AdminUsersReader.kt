package dev.orbit.selfhosted.core.admin

import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import dev.orbit.selfhosted.core.device.OkHttpDeviceTransport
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

data class AdminUserSummary(
    val id: String,
    val displayName: String,
    val status: String,
    val createdAt: Instant,
)

data class AdminUsersSnapshot(
    val items: List<AdminUserSummary>,
    val nextCursor: String?,
)

interface AdminUsersReader {
    suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminUsersSnapshot

    fun cancel(context: AuthServerContext)
}

class AdminUsersException(cause: Throwable? = null) :
    Exception("Admin user summaries are unavailable", cause)

class HttpAdminUsersReader(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminUsersReader {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminUsersSnapshot {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthElevationRejectedException()
        if (cursor != null && !CANONICAL_UUID.matches(cursor)) throw AdminUsersException()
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
                throw AdminUsersException(error)
            }
            callerContext.ensureActive()
            if (generation.get() != expectedGeneration) {
                throw CancellationException("Admin request context changed")
            }
            if (!hasNoStore(response.cacheControl)) throw AdminUsersException()
            when (response.statusCode) {
                200 -> parse(response.body)
                401 -> throw AuthElevationRejectedException()
                403 -> throw AuthForbiddenException()
                else -> throw AdminUsersException()
            }
        }
    }

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    private fun parse(body: ByteArray): AdminUsersSnapshot {
        if (body.size > MAX_RESPONSE_BYTES) throw AdminUsersException()
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (error: JSONException) {
            throw AdminUsersException(error)
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) {
            throw AdminUsersException()
        }
        val values = payload.optJSONArray("items") ?: throw AdminUsersException()
        if (values.length() > PAGE_LIMIT) throw AdminUsersException()
        val ids = mutableSetOf<String>()
        val items = (0 until values.length()).map { index ->
            parseItem(values, index).also { item ->
                if (!ids.add(item.id)) throw AdminUsersException()
            }
        }
        if (items.zipWithNext().any { (previous, current) ->
                previous.createdAt < current.createdAt ||
                    (previous.createdAt == current.createdAt && previous.id <= current.id)
            }
        ) {
            throw AdminUsersException()
        }
        val nextCursor = when (val value = payload.opt("next_cursor")) {
            JSONObject.NULL -> null
            is String -> value
            else -> throw AdminUsersException()
        }
        if (nextCursor != null &&
            (!CANONICAL_UUID.matches(nextCursor) || items.lastOrNull()?.id != nextCursor)
        ) {
            throw AdminUsersException()
        }
        return AdminUsersSnapshot(items, nextCursor)
    }

    private fun parseItem(items: JSONArray, index: Int): AdminUserSummary {
        val item = try {
            items.getJSONObject(index)
        } catch (error: JSONException) {
            throw AdminUsersException(error)
        }
        if (item.keys().asSequence().toSet() != USER_FIELDS) throw AdminUsersException()

        val id = item.string("id")
        if (!CANONICAL_UUID.matches(id)) throw AdminUsersException()
        val displayName = item.string("display_name")
        if (displayName.isBlank() || displayName.length > MAX_DISPLAY_NAME_LENGTH) {
            throw AdminUsersException()
        }
        val status = item.string("status")
        if (status !in USER_STATUSES) throw AdminUsersException()
        val createdAt = try {
            Instant.parse(item.string("created_at"))
        } catch (error: Exception) {
            throw AdminUsersException(error)
        }
        return AdminUserSummary(id, displayName, status, createdAt)
    }

    private fun buildUrl(context: AuthServerContext, cursor: String?): URI {
        val base = runCatching { URI(context.baseUrl) }
            .getOrElse { throw AdminUsersException() }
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
            throw AdminUsersException()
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
                "$prefix$API_BASE_PATH$USERS_PATH",
                query,
                null,
            )
        }.getOrElse { throw AdminUsersException() }
    }

    private fun JSONObject.string(name: String): String =
        opt(name) as? String ?: throw AdminUsersException()

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val USERS_PATH = "/admin/users"
        const val PAGE_LIMIT = 50
        const val MAX_RESPONSE_BYTES = 64 * 1024
        const val MAX_DISPLAY_NAME_LENGTH = 64
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val CANONICAL_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val USER_STATUSES = setOf("active", "suspended")
        val RESPONSE_FIELDS = setOf("items", "next_cursor")
        val USER_FIELDS = setOf("id", "display_name", "status", "created_at")
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
