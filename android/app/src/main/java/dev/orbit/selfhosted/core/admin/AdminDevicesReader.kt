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

data class AdminDeviceSummary(
    val deviceRef: String,
    val platform: String,
    val appVersion: String?,
    val status: String,
    val lastSeenAt: Instant?,
    val batteryPct: Int?,
)

data class AdminDevicesSnapshot(
    val items: List<AdminDeviceSummary>,
    val nextCursor: String?,
)

interface AdminDevicesReader {
    suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminDevicesSnapshot

    fun cancel(context: AuthServerContext)
}

class AdminDevicesException(cause: Throwable? = null) :
    Exception("Admin device summaries are unavailable", cause)

class HttpAdminDevicesReader(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminDevicesReader {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
        cursor: String?,
    ): AdminDevicesSnapshot {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthElevationRejectedException()
        if (cursor != null && !DEVICE_REF.matches(cursor)) throw AdminDevicesException()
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
                throw AdminDevicesException(error)
            }
            callerContext.ensureActive()
            if (generation.get() != expectedGeneration) {
                throw CancellationException("Admin request context changed")
            }
            if (!hasNoStore(response.cacheControl)) throw AdminDevicesException()
            when (response.statusCode) {
                200 -> parse(response.body)
                401 -> throw AuthElevationRejectedException()
                403 -> throw AuthForbiddenException()
                else -> throw AdminDevicesException()
            }
        }
    }

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    private fun parse(body: ByteArray): AdminDevicesSnapshot {
        if (body.size > MAX_RESPONSE_BYTES) throw AdminDevicesException()
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (error: JSONException) {
            throw AdminDevicesException(error)
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) {
            throw AdminDevicesException()
        }
        val values = payload.optJSONArray("items") ?: throw AdminDevicesException()
        val refs = mutableSetOf<String>()
        val items = (0 until values.length()).map { index ->
            parseItem(values, index).also { item ->
                if (!refs.add(item.deviceRef)) throw AdminDevicesException()
            }
        }
        val nextCursor = when (val value = payload.opt("next_cursor")) {
            JSONObject.NULL -> null
            is String -> value
            else -> throw AdminDevicesException()
        }
        if (nextCursor != null &&
            (!DEVICE_REF.matches(nextCursor) || nextCursor !in refs)
        ) {
            throw AdminDevicesException()
        }
        return AdminDevicesSnapshot(items, nextCursor)
    }

    private fun parseItem(items: JSONArray, index: Int): AdminDeviceSummary {
        val item = try {
            items.getJSONObject(index)
        } catch (error: JSONException) {
            throw AdminDevicesException(error)
        }
        if (item.keys().asSequence().toSet() != DEVICE_FIELDS) {
            throw AdminDevicesException()
        }
        val deviceRef = item.string("device_ref")
        if (!DEVICE_REF.matches(deviceRef)) throw AdminDevicesException()
        val platform = item.string("platform")
        if (platform != PLATFORM_ANDROID) throw AdminDevicesException()
        val status = item.string("status")
        if (status !in DEVICE_STATUSES) throw AdminDevicesException()
        val appVersion = item.nullableString("app_version")
        if (appVersion != null && appVersion.length > MAX_APP_VERSION_LENGTH) {
            throw AdminDevicesException()
        }
        val lastSeenText = item.nullableString("last_seen_at")
        val lastSeenAt = lastSeenText?.let {
            runCatching { Instant.parse(it) }.getOrElse { throw AdminDevicesException() }
        }
        val batteryPct = item.nullableInteger("battery_pct")
        if (batteryPct != null && batteryPct !in MIN_BATTERY_PCT..MAX_BATTERY_PCT) {
            throw AdminDevicesException()
        }
        return AdminDeviceSummary(
            deviceRef = deviceRef,
            platform = platform,
            appVersion = appVersion,
            status = status,
            lastSeenAt = lastSeenAt,
            batteryPct = batteryPct,
        )
    }

    private fun buildUrl(context: AuthServerContext, cursor: String?): URI {
        val base = runCatching { URI(context.baseUrl) }
            .getOrElse { throw AdminDevicesException() }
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
            throw AdminDevicesException()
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
                "$prefix$API_BASE_PATH$DEVICES_PATH",
                query,
                null,
            )
        }.getOrElse { throw AdminDevicesException() }
    }

    private fun JSONObject.string(name: String): String =
        opt(name) as? String ?: throw AdminDevicesException()

    private fun JSONObject.nullableString(name: String): String? =
        when (val value = opt(name)) {
            JSONObject.NULL -> null
            is String -> value
            else -> throw AdminDevicesException()
        }

    private fun JSONObject.nullableInteger(name: String): Int? =
        when (val value = opt(name)) {
            JSONObject.NULL -> null
            is Number -> {
                val asDouble = value.toDouble()
                val asLong = value.toLong()
                if (!asDouble.isFinite() || asDouble != asLong.toDouble() ||
                    asLong !in Int.MIN_VALUE.toLong()..Int.MAX_VALUE.toLong()
                ) {
                    throw AdminDevicesException()
                }
                asLong.toInt()
            }
            else -> throw AdminDevicesException()
        }

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val DEVICES_PATH = "/admin/devices"
        const val PAGE_LIMIT = 50
        const val MAX_RESPONSE_BYTES = 64 * 1024
        const val MAX_APP_VERSION_LENGTH = 80
        const val MIN_BATTERY_PCT = 0
        const val MAX_BATTERY_PCT = 100
        const val PLATFORM_ANDROID = "android"
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val DEVICE_REF = Regex("^[0-9a-f]{64}$")
        val DEVICE_STATUSES = setOf("active", "revoked")
        val RESPONSE_FIELDS = setOf("items", "next_cursor")
        val DEVICE_FIELDS = setOf(
            "device_ref",
            "platform",
            "app_version",
            "status",
            "last_seen_at",
            "battery_pct",
        )
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
