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

data class AdminServiceStatus(
    val name: String,
    val status: String,
    val updatedAt: Instant,
)

data class AdminServicesSnapshot(
    val items: List<AdminServiceStatus>,
)

interface AdminServicesReader {
    suspend fun read(context: AuthServerContext, elevationToken: String): AdminServicesSnapshot

    fun cancel(context: AuthServerContext)
}

class AdminServicesException(cause: Throwable? = null) :
    Exception("Admin services status is unavailable", cause)

class HttpAdminServicesReader(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminServicesReader {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override suspend fun read(
        context: AuthServerContext,
        elevationToken: String,
    ): AdminServicesSnapshot {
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
                throw AdminServicesException(error)
            }
            callerContext.ensureActive()
            if (generation.get() != expectedGeneration) {
                throw CancellationException("Admin request context changed")
            }
            if (!hasNoStore(response.cacheControl)) throw AdminServicesException()
            when (response.statusCode) {
                200 -> parse(response.body)
                401 -> throw AuthElevationRejectedException()
                403 -> throw AuthForbiddenException()
                else -> throw AdminServicesException()
            }
        }
    }

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    private fun parse(body: ByteArray): AdminServicesSnapshot {
        if (body.size > MAX_RESPONSE_BYTES) throw AdminServicesException()
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (error: JSONException) {
            throw AdminServicesException(error)
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) {
            throw AdminServicesException()
        }
        val values = payload.optJSONArray("items") ?: throw AdminServicesException()
        if (values.length() != SERVICE_NAMES.size) throw AdminServicesException()
        val items = (0 until values.length()).map { index ->
            parseItem(values, index)
        }
        if (items.map(AdminServiceStatus::name).toSet() != SERVICE_NAMES) {
            throw AdminServicesException()
        }
        return AdminServicesSnapshot(items.sortedBy { SERVICE_ORDER.indexOf(it.name) })
    }

    private fun parseItem(items: JSONArray, index: Int): AdminServiceStatus {
        val item = try {
            items.getJSONObject(index)
        } catch (error: JSONException) {
            throw AdminServicesException(error)
        }
        if (item.keys().asSequence().toSet() != SERVICE_FIELDS) {
            throw AdminServicesException()
        }
        val name = item.opt("name") as? String
            ?: throw AdminServicesException()
        if (name !in SERVICE_NAMES) throw AdminServicesException()
        val status = item.opt("status") as? String
            ?: throw AdminServicesException()
        if (status !in SERVICE_STATUSES) throw AdminServicesException()
        val updatedAt = item.opt("updated_at") as? String
            ?: throw AdminServicesException()
        return AdminServiceStatus(
            name = name,
            status = status,
            updatedAt = runCatching { Instant.parse(updatedAt) }
                .getOrElse { throw AdminServicesException() },
        )
    }

    private fun buildUrl(context: AuthServerContext): URI {
        val base = runCatching { URI(context.baseUrl) }
            .getOrElse { throw AdminServicesException() }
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
            throw AdminServicesException()
        }
        val prefix = rawPath.trimEnd('/')
        return runCatching {
            URI(
                "https",
                null,
                base.host.lowercase(),
                if (base.port == 443) -1 else base.port,
                "$prefix$API_BASE_PATH$SERVICES_PATH",
                null,
                null,
            )
        }.getOrElse { throw AdminServicesException() }
    }

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val SERVICES_PATH = "/admin/services"
        const val MAX_RESPONSE_BYTES = 16 * 1024
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val RESPONSE_FIELDS = setOf("items")
        val SERVICE_FIELDS = setOf("name", "status", "updated_at")
        val SERVICE_NAMES = setOf("api", "postgres", "redis")
        val SERVICE_ORDER = listOf("api", "postgres", "redis")
        val SERVICE_STATUSES = setOf("healthy", "down")
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
