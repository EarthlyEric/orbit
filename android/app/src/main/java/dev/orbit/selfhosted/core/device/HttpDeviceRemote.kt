package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.net.URI
import java.time.Instant
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong
import okhttp3.Call
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import org.json.JSONTokener

data class DeviceHttpResponse(
    val statusCode: Int,
    val cacheControl: String?,
    val body: ByteArray,
)

interface DeviceHttpTransport {
    fun execute(
        contextKey: String,
        url: URI,
        method: String,
        headers: Map<String, String>,
        body: ByteArray?,
        maxResponseBytes: Int,
        shouldCancel: () -> Boolean,
    ): DeviceHttpResponse

    fun cancel(contextKey: String)
}

class OkHttpDeviceTransport(
    private val client: OkHttpClient = OkHttpClient.Builder()
        .followRedirects(false)
        .followSslRedirects(false)
        .cache(null)
        .connectTimeout(TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .readTimeout(TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .writeTimeout(TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .callTimeout(TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .build(),
) : DeviceHttpTransport {
    private val activeCalls = ConcurrentHashMap<String, MutableSet<Call>>()

    override fun execute(
        contextKey: String,
        url: URI,
        method: String,
        headers: Map<String, String>,
        body: ByteArray?,
        maxResponseBytes: Int,
        shouldCancel: () -> Boolean,
    ): DeviceHttpResponse {
        val requestBody = body?.toRequestBody(JSON_MEDIA_TYPE)
        val request = Request.Builder()
            .url(url.toURL())
            .apply { headers.forEach(::header) }
            .method(method, requestBody)
            .build()
        val call = client.newCall(request)
        activeCalls.computeIfAbsent(contextKey) { ConcurrentHashMap.newKeySet() }.add(call)
        try {
            if (shouldCancel()) call.cancel()
            call.execute().use { response ->
                val output = ByteArrayOutputStream()
                response.body?.byteStream()?.use { input ->
                    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
                    while (true) {
                        val count = input.read(buffer)
                        if (count < 0) break
                        if (output.size() + count > maxResponseBytes) {
                            throw IOException("device response exceeds limit")
                        }
                        output.write(buffer, 0, count)
                    }
                }
                return DeviceHttpResponse(
                    statusCode = response.code,
                    cacheControl = response.header("Cache-Control"),
                    body = output.toByteArray(),
                )
            }
        } finally {
            activeCalls[contextKey]?.remove(call)
        }
    }

    override fun cancel(contextKey: String) {
        activeCalls.remove(contextKey)?.forEach(Call::cancel)
    }

    private companion object {
        const val TIMEOUT_SECONDS = 8L
        val JSON_MEDIA_TYPE = "application/json; charset=utf-8".toMediaType()
    }
}

class HttpDeviceRemote(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
) : DeviceRemote {
    private val generations = ConcurrentHashMap<String, AtomicLong>()

    override fun beginOperation(context: AuthServerContext): DeviceRemoteOperation =
        DeviceRemoteOperation(context, generation(context).get())

    override fun cancel(context: AuthServerContext) {
        val key = contextKey(context)
        generations.computeIfAbsent(key) { AtomicLong() }.incrementAndGet()
        transport.cancel(key)
    }

    override fun list(
        operation: DeviceRemoteOperation,
        accessToken: String,
    ): List<RegisteredDeviceInfo> {
        val response = request(operation, accessToken, "GET", DEVICES_PATH)
        val payload = response as? JSONObject ?: throw DeviceRemoteException()
        val items = payload.optJSONArray("items") ?: throw DeviceRemoteException()
        if (items.length() > MAX_DEVICES) throw DeviceRemoteException()
        return buildList {
            for (index in 0 until items.length()) {
                add(items.optJSONObject(index)?.toDevice() ?: throw DeviceRemoteException())
            }
        }
    }

    override fun update(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
        update: DevicePreferencesUpdate,
    ): RegisteredDeviceInfo {
        if (!isUuid(deviceId) || (update.isPrimary == null && update.batteryShared == null)) {
            throw DeviceRemoteException()
        }
        val body = JSONObject().apply {
            update.isPrimary?.let { put("is_primary", it) }
            update.batteryShared?.let { put("battery_shared", it) }
        }.toString().toByteArray(Charsets.UTF_8)
        val response = request(operation, accessToken, "PATCH", "$DEVICES_PATH/${deviceId.lowercase()}", body)
        return (response as? JSONObject)?.toDevice() ?: throw DeviceRemoteException()
    }

    override fun revoke(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
    ) {
        if (!isUuid(deviceId)) throw DeviceRemoteException()
        request(
            operation,
            accessToken,
            "DELETE",
            "$DEVICES_PATH/${deviceId.lowercase()}",
            expectedStatus = 204,
        )
    }

    override fun pushVapidPublicKey(
        operation: DeviceRemoteOperation,
        accessToken: String,
    ): String {
        val response = request(operation, accessToken, "GET", PUSH_CONFIG_PATH) as? JSONObject
            ?: throw DeviceRemoteException()
        val key = response.optString("vapid_public_key")
        if (!VAPID_PUBLIC_KEY.matches(key)) throw DeviceRemoteException()
        return key
    }

    override fun putPushSubscription(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
        subscription: PushSubscriptionInput,
    ) {
        if (!isUuid(deviceId) || subscription.endpoint.isBlank() ||
            subscription.p256dh.isBlank() || subscription.auth.isBlank()
        ) {
            throw DeviceRemoteException()
        }
        val body = JSONObject()
            .put("endpoint", subscription.endpoint)
            .put("p256dh", subscription.p256dh)
            .put("auth", subscription.auth)
            .toString()
            .toByteArray(Charsets.UTF_8)
        request(
            operation,
            accessToken,
            "PUT",
            "$DEVICES_PATH/${deviceId.lowercase()}/push-subscription",
            body,
            expectedStatus = 204,
        )
    }

    override fun deletePushSubscription(
        operation: DeviceRemoteOperation,
        accessToken: String,
        deviceId: String,
    ) {
        if (!isUuid(deviceId)) throw DeviceRemoteException()
        request(
            operation,
            accessToken,
            "DELETE",
            "$DEVICES_PATH/${deviceId.lowercase()}/push-subscription",
            expectedStatus = 204,
        )
    }

    private fun request(
        operation: DeviceRemoteOperation,
        token: String,
        method: String,
        path: String,
        body: ByteArray? = null,
        expectedStatus: Int = 200,
    ): Any? {
        if (!OPAQUE_TOKEN.matches(token) ||
            (path != DEVICES_PATH && path != PUSH_CONFIG_PATH &&
                !DEVICE_PATH.matches(path) && !PUSH_SUBSCRIPTION_PATH.matches(path))
        ) {
            throw DeviceRemoteException()
        }
        val key = contextKey(operation.context)
        val generation = generation(operation.context)
        if (operation.generation != generation.get()) throw DeviceRemoteException()
        val response = try {
            transport.execute(
                contextKey = key,
                url = buildUrl(operation.context, path),
                method = method,
                headers = mapOf(
                    "Accept" to "application/json",
                    "Authorization" to "Bearer $token",
                    "Cache-Control" to "no-store",
                ),
                body = body,
                maxResponseBytes = MAX_RESPONSE_BYTES,
                shouldCancel = { operation.generation != generation.get() },
            )
        } catch (_: Exception) {
            throw DeviceRemoteException()
        }
        if (operation.generation != generation.get()) throw DeviceRemoteException()
        if (!response.cacheControl.orEmpty().split(',').any {
                it.trim().equals("no-store", ignoreCase = true)
            }
        ) {
            throw DeviceRemoteException()
        }
        when (response.statusCode) {
            expectedStatus -> if (response.statusCode == 204) return null
            401 -> throw AuthUnauthorizedException()
            403 -> throw AuthForbiddenException()
            404 -> throw DeviceNotFoundException()
            409 -> throw DeviceConflictException()
            429 -> throw AuthRateLimitedException()
            in 500..599 -> throw DeviceRemoteException()
            else -> throw DeviceRemoteException()
        }
        if (response.body.size > MAX_RESPONSE_BYTES) throw DeviceRemoteException()
        val tokener = JSONTokener(response.body.toString(Charsets.UTF_8))
        val parsed = runCatching { tokener.nextValue() }.getOrElse { throw DeviceRemoteException() }
        if (tokener.nextClean() != 0.toChar()) throw DeviceRemoteException()
        return parsed
    }

    private fun JSONObject.toDevice(): RegisteredDeviceInfo {
        val id = getString("id")
        val name = getString("name")
        val platform = getString("platform")
        val status = getString("status")
        if (!isUuid(id) || name.isBlank() || platform != "android" || status !in setOf("active", "revoked")) {
            throw DeviceRemoteException()
        }
        val appVersion = if (isNull("app_version")) null else getString("app_version")
        val lastSeenAt = if (isNull("last_seen_at")) null else {
            runCatching { Instant.parse(getString("last_seen_at")) }.getOrElse { throw DeviceRemoteException() }
        }
        val batteryPercent = if (isNull("battery_pct")) null else getInt("battery_pct")
        if (batteryPercent != null && batteryPercent !in 0..100) throw DeviceRemoteException()
        return RegisteredDeviceInfo(
            id = id.lowercase(),
            name = name,
            platform = platform,
            appVersion = appVersion,
            isPrimary = getBoolean("is_primary"),
            status = status,
            lastSeenAt = lastSeenAt,
            batteryPercent = batteryPercent,
            batteryShared = getBoolean("battery_shared"),
        )
    }

    private fun buildUrl(context: AuthServerContext, path: String): URI {
        val base = runCatching { URI(context.baseUrl) }.getOrElse { throw DeviceRemoteException() }
        val pathSegments = base.rawPath.orEmpty().split('/')
        if (!base.scheme.equals("https", ignoreCase = true) ||
            base.host.isNullOrBlank() || base.rawUserInfo != null ||
            base.rawQuery != null || base.rawFragment != null ||
            context.apiBasePath != API_BASE_PATH ||
            !isUuid(context.instanceId) ||
            ENCODED_PATH_SEPARATOR.containsMatchIn(base.rawPath.orEmpty()) ||
            ENCODED_DOT.containsMatchIn(base.rawPath.orEmpty()) ||
            pathSegments.any { it == "." || it == ".." }
        ) {
            throw DeviceRemoteException()
        }
        val prefix = base.rawPath.orEmpty().trimEnd('/')
        return runCatching {
            URI(
                "https",
                null,
                base.host.lowercase(),
                if (base.port == 443) -1 else base.port,
                "$prefix$API_BASE_PATH$path",
                null,
                null,
            )
        }.getOrElse { throw DeviceRemoteException() }
    }

    private fun generation(context: AuthServerContext) =
        generations.computeIfAbsent(contextKey(context)) { AtomicLong() }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val DEVICES_PATH = "/devices"
        const val MAX_RESPONSE_BYTES = 32 * 1024
        const val MAX_DEVICES = 100
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val DEVICE_PATH =
            Regex("^/devices/[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
        val PUSH_SUBSCRIPTION_PATH =
            Regex("^/devices/[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}/push-subscription$")
        const val PUSH_CONFIG_PATH = "/push/config"
        val VAPID_PUBLIC_KEY = Regex("^[A-Za-z0-9_-]{87}$")
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
