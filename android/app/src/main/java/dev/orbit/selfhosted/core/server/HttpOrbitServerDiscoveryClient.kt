package dev.orbit.selfhosted.core.server

import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.SocketTimeoutException
import java.net.URL
import java.security.cert.CertificateException
import java.util.Locale
import java.util.UUID
import java.util.concurrent.CancellationException
import java.util.concurrent.atomic.AtomicReference
import javax.net.ssl.SSLException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withTimeout
import org.json.JSONArray
import org.json.JSONObject
import kotlin.coroutines.resume

class HttpOrbitServerDiscoveryClient(
    private val clientBuild: OrbitClientBuild = OrbitClientBuild.current(),
    private val connectionFactory: (URL) -> HttpURLConnection = {
        it.openConnection() as HttpURLConnection
    },
) : OrbitServerDiscoveryClient {
    private val workerScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    override suspend fun check(baseUrl: String): DiscoveryCheck {
        return try {
            withTimeout(TIMEOUT_MILLIS.toLong()) {
                suspendCancellableCoroutine { continuation ->
            val activeConnection = AtomicReference<HttpURLConnection?>()
            lateinit var worker: Job
            worker = workerScope.launch(start = CoroutineStart.LAZY) {
                val result = try {
                    performCheck(baseUrl, activeConnection, continuation)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    mapFailure(error)
                }
                if (continuation.isActive) continuation.resume(result)
            }
            continuation.invokeOnCancellation {
                activeConnection.getAndSet(null)?.disconnect()
                worker.cancel()
            }
            worker.start()
                }
            }
        } catch (_: TimeoutCancellationException) {
            currentCoroutineContext().ensureActive()
            DiscoveryCheck.Failed(ServerConnectionFailure.TIMEOUT)
        }
    }

    private fun performCheck(
        baseUrl: String,
        activeConnection: AtomicReference<HttpURLConnection?>,
        continuation: kotlinx.coroutines.CancellableContinuation<DiscoveryCheck>,
    ): DiscoveryCheck {
        val url = try {
            URL(ServerUrl.discoveryUrl(baseUrl))
        } catch (_: Exception) {
            return DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_URL)
        }

        val connection = connectionFactory(url)
        activeConnection.set(connection)
        if (!continuation.isActive) {
            activeConnection.compareAndSet(connection, null)
            connection.disconnect()
            return DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE)
        }
        try {
            connection.requestMethod = "GET"
            connection.instanceFollowRedirects = false
            connection.connectTimeout = TIMEOUT_MILLIS
            connection.readTimeout = TIMEOUT_MILLIS
            connection.useCaches = false
            connection.setRequestProperty("Accept", "application/json")
            connection.setRequestProperty("Cache-Control", "no-store")

            val status = connection.responseCode
            if (status in 300..399) {
                return DiscoveryCheck.Failed(ServerConnectionFailure.REDIRECT_REJECTED)
            }
            if (status !in 200..299) {
                return DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE)
            }
            if (!hasNoStore(connection.getHeaderField("Cache-Control"))) {
                return DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY)
            }
            if (!connection.getHeaderField("Content-Type")
                    .orEmpty()
                    .substringBefore(';')
                    .trim()
                    .equals("application/json", ignoreCase = true)
            ) {
                return DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY)
            }
            val discovery = parseDiscovery(connection.inputStream.use(::readBounded))
                ?: return DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY)
            return compatibility(discovery)
        } finally {
            activeConnection.compareAndSet(connection, null)
            connection.disconnect()
        }
    }

    private fun parseDiscovery(body: ByteArray): OrbitServerDiscovery? {
        return try {
            val json = JSONObject(body.toString(Charsets.UTF_8))
            val fields = json.keys().asSequence().toSet()
            if (!fields.containsAll(REQUIRED_DISCOVERY_FIELDS) || fields.any { it !in ALLOWED_DISCOVERY_FIELDS }) return null
            val rawInstanceId = json.opt("instance_id") as? String ?: return null
            val instanceId = UUID.fromString(rawInstanceId).toString()
            if (!rawInstanceId.equals(instanceId, ignoreCase = true)) return null
            val mapStyleUrl = if (json.has("map_style_url")) {
                val rawMapStyleUrl = json.opt("map_style_url") as? String ?: return null
                runCatching { ServerUrl.canonicalizeMapStyleUrl(rawMapStyleUrl) }.getOrNull() ?: return null
            } else {
                null
            }
            val registrationMode = if (json.has("registration_mode")) {
                val raw = json.opt("registration_mode") as? String ?: return null
                raw.takeIf { it in REGISTRATION_MODES } ?: return null
            } else {
                null
            }
            val buildChannel = if (json.has("build_channel")) {
                val raw = json.opt("build_channel") as? String ?: return null
                raw.takeIf { it in BUILD_CHANNELS } ?: return null
            } else {
                null
            }
            val buildCommit = if (json.has("build_commit")) {
                val raw = json.opt("build_commit") as? String ?: return null
                raw.takeIf { BUILD_COMMIT_PATTERN.matches(it) } ?: return null
            } else {
                null
            }
            OrbitServerDiscovery(
                instanceId = instanceId,
                product = json.opt("product") as? String ?: return null,
                apiVersions = json.getJSONArray("api_versions").toIntList(),
                apiBasePath = json.opt("api_base_path") as? String ?: return null,
                serverVersion = json.opt("server_version") as? String ?: return null,
                authModes = json.getJSONArray("auth_modes").toStringList(),
                mapStyleUrl = mapStyleUrl,
                registrationMode = registrationMode,
                buildChannel = buildChannel,
                buildCommit = buildCommit,
            ).takeIf { it.serverVersion.isNotBlank() }
        } catch (_: Exception) {
            null
        }
    }

    private fun compatibility(server: OrbitServerDiscovery): DiscoveryCheck {
        if (server.product != "orbit") {
            return DiscoveryCheck.Incompatible(DiscoveryIncompatibility.WRONG_PRODUCT)
        }
        if (server.apiVersions.none { it == SUPPORTED_API_VERSION }) {
            return DiscoveryCheck.Incompatible(DiscoveryIncompatibility.UNSUPPORTED_API_VERSION)
        }
        if (server.apiBasePath != API_BASE_PATH) {
            return DiscoveryCheck.Incompatible(DiscoveryIncompatibility.INVALID_API_BASE_PATH)
        }
        if ("password" !in server.authModes) {
            return DiscoveryCheck.Incompatible(DiscoveryIncompatibility.PASSWORD_AUTH_UNAVAILABLE)
        }
        if (!isBuildCompatible(clientBuild, server.buildChannel, server.buildCommit)) {
            return DiscoveryCheck.Incompatible(DiscoveryIncompatibility.BUILD_MISMATCH)
        }
        return DiscoveryCheck.Compatible(server)
    }

    private fun mapFailure(error: Throwable): DiscoveryCheck {
        val causes = generateSequence(error) { it.cause }.toList()
        return when {
            causes.any { it is SSLException || it is CertificateException } ->
                DiscoveryCheck.Failed(ServerConnectionFailure.TLS_ERROR)
            causes.any { it is SocketTimeoutException } ->
                DiscoveryCheck.Failed(ServerConnectionFailure.TIMEOUT)
            error is IllegalArgumentException ->
                DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY)
            else -> DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE)
        }
    }

    private fun hasNoStore(value: String?): Boolean =
        value?.split(',')?.any { it.trim().lowercase(Locale.ROOT) == "no-store" } == true

    private fun readBounded(input: InputStream): ByteArray {
        val output = ByteArrayOutputStream()
        val buffer = ByteArray(1_024)
        while (true) {
            val count = input.read(buffer)
            if (count < 0) return output.toByteArray()
            if (output.size() + count > MAX_RESPONSE_BYTES) {
                throw IllegalArgumentException("discovery response too large")
            }
            output.write(buffer, 0, count)
        }
    }

    private fun JSONArray.toIntList(): List<Int> = (0 until length()).map { index ->
        val raw = get(index) as? Number ?: error("invalid API version")
        val value = raw.toDouble()
        require(value.isFinite() && value % 1.0 == 0.0)
        raw.toInt()
    }

    private fun JSONArray.toStringList(): List<String> = (0 until length()).map { index ->
        get(index) as? String ?: error("invalid auth mode")
    }

    private companion object {
        const val TIMEOUT_MILLIS = 8_000
        const val MAX_RESPONSE_BYTES = 16 * 1024
        const val SUPPORTED_API_VERSION = 1
        const val API_BASE_PATH = "/api/v1"
        val REQUIRED_DISCOVERY_FIELDS = setOf(
            "instance_id",
            "product",
            "api_versions",
            "api_base_path",
            "server_version",
            "auth_modes",
        )
        val ALLOWED_DISCOVERY_FIELDS = REQUIRED_DISCOVERY_FIELDS +
            setOf("map_style_url", "registration_mode", "build_channel", "build_commit")
        val REGISTRATION_MODES = setOf("invite_only", "open", "disabled")
    }
}
