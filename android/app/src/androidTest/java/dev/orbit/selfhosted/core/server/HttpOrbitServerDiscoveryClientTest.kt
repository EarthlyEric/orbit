package dev.orbit.selfhosted.core.server

import androidx.test.ext.junit.runners.AndroidJUnit4
import java.io.ByteArrayInputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.SocketTimeoutException
import java.net.URL
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLHandshakeException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class HttpOrbitServerDiscoveryClientTest {
    @Test
    fun discoversCompatibleServerThroughPrefixWithoutFollowingRedirects() = runBlocking {
        val connection = RecordingConnection(
            URL("https://orbit.example.invalid/prefix/.well-known/orbit"),
            body = validDiscovery().toByteArray(),
        )
        var requestedUrl: URL? = null
        val client = HttpOrbitServerDiscoveryClient { url ->
            requestedUrl = url
            connection
        }

        val result = client.check("https://ORBIT.EXAMPLE.INVALID/prefix/")

        assertTrue(result is DiscoveryCheck.Compatible)
        assertEquals("https://orbit.example.invalid/prefix/.well-known/orbit", requestedUrl.toString())
        assertEquals("GET", connection.requestMethod)
        assertEquals("application/json", connection.getRequestProperty("Accept"))
        assertEquals("no-store", connection.getRequestProperty("Cache-Control"))
        assertFalse(connection.instanceFollowRedirects)
        assertFalse(connection.useCaches)
        assertEquals(8_000, connection.connectTimeout)
        assertEquals(8_000, connection.readTimeout)
        assertTrue(connection.disconnected)
    }

    @Test
    fun acceptsOnlyOptionalCredentialFreeHttpsMapStyleAndKeepsLegacyDiscoveryCompatible() = runBlocking {
        val legacy = HttpOrbitServerDiscoveryClient {
            RecordingConnection(URL("https://orbit.example.invalid/.well-known/orbit"))
        }.check("https://orbit.example.invalid")
        assertTrue(legacy is DiscoveryCheck.Compatible)
        assertEquals(null, (legacy as DiscoveryCheck.Compatible).server.mapStyleUrl)

        val style = "https://tiles.example.invalid/orbit/style.json"
        val withStyle = HttpOrbitServerDiscoveryClient {
            RecordingConnection(
                URL("https://orbit.example.invalid/.well-known/orbit"),
                body = validDiscovery(mapStyleUrl = style).toByteArray(),
            )
        }.check("https://orbit.example.invalid")
        assertEquals(style, (withStyle as DiscoveryCheck.Compatible).server.mapStyleUrl)

        for (unsafe in listOf(
            "http://tiles.example.invalid/style.json",
            "https://user@tiles.example.invalid/style.json",
            "https://tiles.example.invalid/style.json?token=secret",
        )) {
            val result = HttpOrbitServerDiscoveryClient {
                RecordingConnection(
                    URL("https://orbit.example.invalid/.well-known/orbit"),
                    body = validDiscovery(mapStyleUrl = unsafe).toByteArray(),
                )
            }.check("https://orbit.example.invalid")
            assertEquals(DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY), result)
        }
    }

    @Test
    fun rejectsRedirectMissingNoStoreMalformedAndOversizedResponses() = runBlocking {
        val redirect = RecordingConnection(URL("https://orbit.example.invalid/.well-known/orbit"), 302)
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.REDIRECT_REJECTED),
            HttpOrbitServerDiscoveryClient { redirect }.check("https://orbit.example.invalid"),
        )

        val missingNoStore = RecordingConnection(
            URL("https://orbit.example.invalid/.well-known/orbit"),
            body = validDiscovery().toByteArray(),
            responseHeaders = mapOf("Content-Type" to "application/json"),
        )
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
            HttpOrbitServerDiscoveryClient { missingNoStore }.check("https://orbit.example.invalid"),
        )

        val extraField = validDiscovery().replace("}", ",\"secret\":\"unexpected\"}").toByteArray()
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
            HttpOrbitServerDiscoveryClient {
                RecordingConnection(URL("https://orbit.example.invalid/.well-known/orbit"), body = extraField)
            }.check("https://orbit.example.invalid"),
        )

        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
            HttpOrbitServerDiscoveryClient {
                RecordingConnection(
                    URL("https://orbit.example.invalid/.well-known/orbit"),
                    body = ByteArray(16 * 1024 + 1),
                )
            }.check("https://orbit.example.invalid"),
        )
    }

    @Test
    fun reportsWrongProductUnsupportedApiAndPasswordModePrecisely() = runBlocking {
        val cases = listOf(
            validDiscovery(product = "other") to DiscoveryIncompatibility.WRONG_PRODUCT,
            validDiscovery(apiVersions = "[2]") to DiscoveryIncompatibility.UNSUPPORTED_API_VERSION,
            validDiscovery(authModes = "[\"mfa\"]") to DiscoveryIncompatibility.PASSWORD_AUTH_UNAVAILABLE,
        )
        cases.forEach { (body, reason) ->
            val result = HttpOrbitServerDiscoveryClient {
                RecordingConnection(
                    URL("https://orbit.example.invalid/.well-known/orbit"),
                    body = body.toByteArray(),
                )
            }.check("https://orbit.example.invalid")
            assertEquals(DiscoveryCheck.Incompatible(reason), result)
        }
    }

    @Test
    fun mapsTlsAndSocketTimeoutFailures() = runBlocking {
        val tls = RecordingConnection(URL("https://orbit.example.invalid/.well-known/orbit")).apply {
            responseFailure = SSLHandshakeException("synthetic TLS failure")
        }
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.TLS_ERROR),
            HttpOrbitServerDiscoveryClient { tls }.check("https://orbit.example.invalid"),
        )
        val timeout = RecordingConnection(URL("https://orbit.example.invalid/.well-known/orbit")).apply {
            responseFailure = SocketTimeoutException("synthetic timeout")
        }
        assertEquals(
            DiscoveryCheck.Failed(ServerConnectionFailure.TIMEOUT),
            HttpOrbitServerDiscoveryClient { timeout }.check("https://orbit.example.invalid"),
        )
    }

    @Test
    fun cancellationDisconnectsInFlightConnection() = runBlocking {
        val blocking = BlockingConnection(URL("https://orbit.example.invalid/.well-known/orbit"))
        val request = async(Dispatchers.IO) {
            HttpOrbitServerDiscoveryClient { blocking }.check("https://orbit.example.invalid")
        }
        assertTrue(withContext(Dispatchers.IO) { blocking.entered.await(2, TimeUnit.SECONDS) })
        request.cancelAndJoin()
        assertTrue(withContext(Dispatchers.IO) { blocking.disconnectedLatch.await(2, TimeUnit.SECONDS) })
    }

    @Test
    fun callerTimeoutCancellationIsNotConvertedToServerTimeout() = runBlocking {
        val blocking = BlockingConnection(URL("https://orbit.example.invalid/.well-known/orbit"))
        try {
            withTimeout(100) {
                HttpOrbitServerDiscoveryClient { blocking }.check("https://orbit.example.invalid")
            }
            throw AssertionError("expected caller cancellation")
        } catch (_: kotlinx.coroutines.TimeoutCancellationException) {
            assertTrue(withContext(Dispatchers.IO) { blocking.disconnectedLatch.await(2, TimeUnit.SECONDS) })
        }
    }

    private class RecordingConnection(
        url: URL,
        private val status: Int = 200,
        private val body: ByteArray = validDiscovery().toByteArray(),
        private val responseHeaders: Map<String, String> = mapOf(
            "Cache-Control" to "no-store",
            "Content-Type" to "application/json; charset=utf-8",
        ),
    ) : HttpURLConnection(url) {
        var disconnected = false
            private set
        var responseFailure: Exception? = null

        override fun connect() = Unit
        override fun disconnect() {
            disconnected = true
        }
        override fun usingProxy(): Boolean = false
        override fun getResponseCode(): Int {
            responseFailure?.let { throw it }
            return status
        }
        override fun getHeaderField(name: String?): String? = responseHeaders[name]
        override fun getInputStream(): InputStream = ByteArrayInputStream(body)
    }

    private class BlockingConnection(url: URL) : HttpURLConnection(url) {
        val entered = CountDownLatch(1)
        val disconnectedLatch = CountDownLatch(1)

        override fun connect() = Unit
        override fun disconnect() {
            disconnectedLatch.countDown()
        }
        override fun usingProxy(): Boolean = false
        override fun getResponseCode(): Int {
            entered.countDown()
            if (!disconnectedLatch.await(3, TimeUnit.SECONDS)) {
                throw SocketTimeoutException("test did not cancel the request")
            }
            throw java.io.IOException("cancelled")
        }
        override fun getHeaderField(name: String?): String? = null
        override fun getInputStream(): InputStream = ByteArrayInputStream(ByteArray(0))
    }

    private companion object {
        const val INSTANCE_ID = "c72afe01-00b0-4000-8000-000000000001"

        fun validDiscovery(
            product: String = "orbit",
            apiVersions: String = "[1]",
            authModes: String = "[\"password\"]",
            mapStyleUrl: String? = null,
        ): String =
            buildString {
                append("""{"instance_id":"$INSTANCE_ID","product":"$product","api_versions":$apiVersions,"api_base_path":"/api/v1","server_version":"0.4.0-test","auth_modes":$authModes""")
                if (mapStyleUrl != null) append(""","map_style_url":"$mapStyleUrl"""")
                append("}")
            }
    }
}
