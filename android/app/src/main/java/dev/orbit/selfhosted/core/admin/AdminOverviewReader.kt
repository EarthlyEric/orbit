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
import org.json.JSONException
import org.json.JSONObject

data class AdminOverviewSnapshot(
    val activeDevices: Long,
    val webSocketConnections: Long,
    val locationIngestLastFiveMinutes: Long,
    val generatedAt: Instant,
)

interface AdminOverviewReader {
    suspend fun read(context: AuthServerContext, elevationToken: String): AdminOverviewSnapshot

    fun cancel(context: AuthServerContext)
}

class AdminOverviewException(cause: Throwable? = null) :
    Exception("Admin overview is unavailable", cause)

class HttpAdminOverviewReader(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminOverviewReader {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
    ): AdminOverviewSnapshot {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthElevationRejectedException()
        val contextKey = contextKey(context)
        val generation = generations.computeIfAbsent(contextKey) { AtomicLong() }
        val expectedGeneration = generation.get()
        val callerContext = currentCoroutineContext()

        return withContext(ioDispatcher) {
            val response = try {
                transport.execute(
                    contextKey = contextKey,
                    url = buildUrl(context),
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
                throw AdminOverviewException(error)
            }
            callerContext.ensureActive()
            if (generation.get() != expectedGeneration) {
                throw CancellationException("Admin request context changed")
            }
            if (!hasNoStore(response.cacheControl)) throw AdminOverviewException()
            when (response.statusCode) {
                200 -> parse(response.body)
                401 -> throw AuthElevationRejectedException()
                403 -> throw AuthForbiddenException()
                else -> throw AdminOverviewException()
            }
        }
    }

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    private fun parse(body: ByteArray): AdminOverviewSnapshot {
        if (body.size > MAX_RESPONSE_BYTES) throw AdminOverviewException()
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (error: JSONException) {
            throw AdminOverviewException(error)
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) {
            throw AdminOverviewException()
        }
        val generatedAt = payload.opt("generated_at") as? String
            ?: throw AdminOverviewException()
        return AdminOverviewSnapshot(
            activeDevices = payload.nonNegativeInteger("active_devices"),
            webSocketConnections = payload.nonNegativeInteger("ws_connections"),
            locationIngestLastFiveMinutes = payload.nonNegativeInteger("location_ingest_5m"),
            generatedAt = runCatching { Instant.parse(generatedAt) }
                .getOrElse { throw AdminOverviewException() },
        )
    }

    private fun buildUrl(context: AuthServerContext): URI {
        val base = runCatching { URI(context.baseUrl) }
            .getOrElse { throw AdminOverviewException() }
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
            throw AdminOverviewException()
        }
        val prefix = rawPath.trimEnd('/')
        return runCatching {
            URI(
                "https",
                null,
                base.host.lowercase(),
                if (base.port == 443) -1 else base.port,
                "$prefix$API_BASE_PATH$OVERVIEW_PATH",
                null,
                null,
            )
        }.getOrElse { throw AdminOverviewException() }
    }

    private fun JSONObject.nonNegativeInteger(name: String): Long {
        val value = opt(name) as? Number ?: throw AdminOverviewException()
        val asLong = value.toLong()
        if (asLong < 0 || value.toDouble() != asLong.toDouble()) {
            throw AdminOverviewException()
        }
        return asLong
    }

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val OVERVIEW_PATH = "/admin/overview"
        const val MAX_RESPONSE_BYTES = 16 * 1024
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val RESPONSE_FIELDS = setOf(
            "active_devices",
            "ws_connections",
            "location_ingest_5m",
            "generated_at",
        )
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
