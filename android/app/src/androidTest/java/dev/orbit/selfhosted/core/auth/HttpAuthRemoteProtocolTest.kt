package dev.orbit.selfhosted.core.auth

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import java.util.concurrent.CancellationException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test

class HttpAuthRemoteProtocolTest {
    @Test
    fun loginAndProfileUsePrefixNoStoreAndOpaqueBearerContract() {
        val connections = mutableListOf<RecordingConnection>()
        val remote = HttpAuthRemote { url ->
            RecordingConnection(
                url = url,
                statusCode = 200,
                responseHeaders = mapOf("Cache-Control" to "private, no-store"),
                responseBody = if (connections.isEmpty()) tokenPairJson() else
                    """{"id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","display_name":"Synthetic Person","role":"user","capabilities":[],"status":"active","created_at":"2026-01-01T00:00:00Z"}""",
            ).also(connections::add)
        }

        val pair = remote.login(SERVER, "synthetic-person", "synthetic password")
        val profile = remote.currentUser(SERVER, pair.accessToken)

        assertEquals(2, connections.size)
        val login = connections[0]
        assertEquals("https://orbit.example.invalid/orbit/team/api/v1/auth/login", login.url.toString())
        assertEquals("POST", login.requestMethod)
        assertFalse(login.instanceFollowRedirects)
        assertEquals("no-store", login.getRequestProperty("Cache-Control"))
        assertEquals("application/json; charset=utf-8", login.getRequestProperty("Content-Type"))
        val sentBody = JSONObject(login.requestBytes().toString(Charsets.UTF_8))
        assertEquals("synthetic-person", sentBody.getString("username"))
        assertFalse(sentBody.has("email"))
        assertEquals("synthetic password", sentBody.getString("password"))
        assertEquals(43, pair.accessToken.length)
        assertEquals(900L, pair.expiresInSeconds)

        val me = connections[1]
        assertEquals("https://orbit.example.invalid/orbit/team/api/v1/me", me.url.toString())
        assertEquals("GET", me.requestMethod)
        assertEquals("Bearer ${pair.accessToken}", me.getRequestProperty("Authorization"))
        assertEquals("no-store", me.getRequestProperty("Cache-Control"))
        assertEquals("7b0be5c7-2818-44e2-8e35-84cd0bdcae5b", profile.id)
        assertEquals("Synthetic Person", profile.displayName)
        assertEquals("user", profile.role)
        assertTrue(profile.capabilities.isEmpty())
        assertTrue(connections.all { it.disconnected })
    }

    @Test
    fun deviceRegistrationSendsOnlyDerivedLocatorAndUsesAuthenticatedNoStoreRequest() {
        val deviceId = "4e64f17f-aea4-5f34-93c4-60d7d76d8a11"
        lateinit var connection: RecordingConnection
        val remote = HttpAuthRemote { url ->
            RecordingConnection(
                url = url,
                statusCode = 201,
                responseHeaders = mapOf("Cache-Control" to "private, no-store"),
                responseBody = """{"id":"$deviceId","status":"active"}""",
            ).also { connection = it }
        }

        val registered = remote.registerDevice(
            operation = remote.beginOperation(SERVER),
            accessToken = "A".repeat(43),
            request = DeviceRegistrationRequest(deviceId, "Android device", "0.4.0-dev"),
        )

        assertEquals(deviceId, registered.id)
        assertEquals("active", registered.status)
        assertEquals(
            "https://orbit.example.invalid/orbit/team/api/v1/devices",
            connection.url.toString(),
        )
        assertEquals("POST", connection.requestMethod)
        assertEquals("Bearer ${"A".repeat(43)}", connection.getRequestProperty("Authorization"))
        assertEquals("no-store", connection.getRequestProperty("Cache-Control"))
        val body = JSONObject(connection.requestBytes().toString(Charsets.UTF_8))
        assertEquals(deviceId, body.getString("device_id"))
        assertEquals("Android device", body.getString("name"))
        assertEquals("android", body.getString("platform"))
        assertEquals("0.4.0-dev", body.getString("app_version"))
        assertFalse(body.has("installation_id"))
        assertFalse(body.has("user_id"))
        assertTrue(connection.disconnected)
    }

    @Test
    fun profileCapabilitiesAreOptionalButMustBeAStringArrayWhenPresent() {
        fun profileResponse(json: String) = HttpAuthRemote { url ->
            RecordingConnection(
                url = url,
                statusCode = 200,
                responseHeaders = mapOf("Cache-Control" to "no-store"),
                responseBody = json,
            )
        }.currentUser(SERVER, "A".repeat(43))

        val responseWithoutCapabilities =
            """{"id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","display_name":"Synthetic Person","role":"admin","status":"active","created_at":"2026-01-01T00:00:00Z"}"""
        assertTrue(profileResponse(responseWithoutCapabilities).capabilities.isEmpty())

        val responseWithCapabilities =
            """{"id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","display_name":"Synthetic Person","role":"admin","capabilities":["console.login","admin.overview.read"],"status":"active","created_at":"2026-01-01T00:00:00Z"}"""
        assertEquals(
            listOf("console.login", "admin.overview.read"),
            profileResponse(responseWithCapabilities).capabilities,
        )

        val malformedCapabilities =
            """{"id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","display_name":"Synthetic Person","role":"admin","capabilities":"admin.overview.read","status":"active","created_at":"2026-01-01T00:00:00Z"}"""
        assertThrows(AuthTransportException::class.java) {
            profileResponse(malformedCapabilities)
        }

        val malformedCapabilityElement =
            """{"id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","display_name":"Synthetic Person","role":"admin","capabilities":[7],"status":"active","created_at":"2026-01-01T00:00:00Z"}"""
        assertThrows(AuthTransportException::class.java) {
            profileResponse(malformedCapabilityElement)
        }
    }

    @Test
    fun refreshAndLogoutMatchTokenRotationAndNoContentContract() {
        val connections = mutableListOf<RecordingConnection>()
        val remote = HttpAuthRemote { url ->
            RecordingConnection(
                url = url,
                statusCode = if (url.path.endsWith("/auth/logout")) 204 else 200,
                responseHeaders = mapOf("Cache-Control" to "no-store"),
                responseBody = if (url.path.endsWith("/auth/logout")) "" else tokenPairJson(),
            ).also(connections::add)
        }

        val pair = remote.refresh(SERVER, "R".repeat(43))
        remote.logout(SERVER, pair.accessToken)

        assertEquals("https://orbit.example.invalid/orbit/team/api/v1/auth/refresh", connections[0].url.toString())
        assertEquals("R".repeat(43), JSONObject(connections[0].requestBytes().toString(Charsets.UTF_8)).getString("refresh_token"))
        assertEquals("https://orbit.example.invalid/orbit/team/api/v1/auth/logout", connections[1].url.toString())
        assertEquals("Bearer ${pair.accessToken}", connections[1].getRequestProperty("Authorization"))
        assertEquals(204, connections[1].responseCode)
        assertTrue(connections.all { it.disconnected })
    }

    @Test
    fun rejectsRedirectsMissingNoStoreAndMapsUnauthorizedAndRateLimit() {
        fun remoteWith(status: Int, headers: Map<String, String>) = HttpAuthRemote { url ->
            RecordingConnection(url, status, headers, tokenPairJson())
        }

        assertThrows(AuthRedirectRejectedException::class.java) {
            remoteWith(302, mapOf("Cache-Control" to "no-store")).login(SERVER, "a@b.invalid", "synthetic password")
        }
        assertThrows(AuthTransportException::class.java) {
            remoteWith(200, emptyMap()).login(SERVER, "a@b.invalid", "synthetic password")
        }
        assertThrows(AuthUnauthorizedException::class.java) {
            remoteWith(401, mapOf("Cache-Control" to "no-store")).currentUser(SERVER, "A".repeat(43))
        }
        assertThrows(AuthRateLimitedException::class.java) {
            remoteWith(429, mapOf("Cache-Control" to "no-store")).login(SERVER, "a@b.invalid", "synthetic password")
        }
    }

    @Test
    fun adminStepUpAndAccessUseDistinctBearerTokensAndNoEmailField() {
        val accessToken = "A".repeat(43)
        val elevationToken = "E".repeat(43)
        val connections = mutableListOf<RecordingConnection>()
        val remote = HttpAuthRemote { url ->
            val stepUp = url.path.endsWith("/admin/access/step-up")
            RecordingConnection(
                url = url,
                statusCode = 200,
                responseHeaders = mapOf("Cache-Control" to "no-store"),
                responseBody = if (stepUp) {
                    """{"elevation_token":"$elevationToken","expires_at":"${Instant.now().plusSeconds(240)}","token_type":"Bearer"}"""
                } else {
                    """{"instance_id":"${SERVER.instanceId}","role":"owner","capabilities":["console.login"]}"""
                },
            ).also(connections::add)
        }

        val elevation = remote.stepUpAdmin(
            remote.beginOperation(SERVER),
            accessToken,
            "synthetic password",
            "123456",
        )
        val access = remote.adminAccess(remote.beginOperation(SERVER), elevation.token)

        assertEquals(elevationToken, elevation.token)
        assertTrue(elevation.expiresAtMillis > System.currentTimeMillis())
        assertEquals(SERVER.instanceId, access.instanceId)
        assertEquals("owner", access.role)
        assertEquals(listOf("console.login"), access.capabilities)

        val stepUp = connections[0]
        assertEquals("/orbit/team/api/v1/admin/access/step-up", stepUp.url.path)
        assertEquals("Bearer $accessToken", stepUp.getRequestProperty("Authorization"))
        val stepUpBody = JSONObject(stepUp.requestBytes().toString(Charsets.UTF_8))
        assertEquals(setOf("password", "mfa_code"), stepUpBody.keys().asSequence().toSet())
        assertEquals("synthetic password", stepUpBody.getString("password"))
        assertEquals("123456", stepUpBody.getString("mfa_code"))

        val accessMe = connections[1]
        assertEquals("/orbit/team/api/v1/admin/access/me", accessMe.url.path)
        assertEquals("Bearer $elevationToken", accessMe.getRequestProperty("Authorization"))
        assertTrue(connections.all { it.disconnected })
    }

    @Test
    fun adminStepUpMapsUserDenialToForbiddenAndRejectsMissingNoStore() {
        val forbiddenRemote = HttpAuthRemote { url ->
            RecordingConnection(
                url,
                403,
                mapOf("Cache-Control" to "no-store"),
                "{}",
            )
        }
        assertThrows(AuthForbiddenException::class.java) {
            forbiddenRemote.stepUpAdmin(
                forbiddenRemote.beginOperation(SERVER),
                "A".repeat(43),
                "synthetic password",
                "123456",
            )
        }

        val noStoreRemote = HttpAuthRemote { url ->
            RecordingConnection(url, 200, emptyMap(), "{}")
        }
        assertThrows(AuthTransportException::class.java) {
            noStoreRemote.adminAccess(noStoreRemote.beginOperation(SERVER), "E".repeat(43))
        }
    }

    @Test
    fun cancelDisconnectsOnlyRequestsForTargetInstance() {
        val enteredRequests = CountDownLatch(2)
        val firstConnection = BlockingConnection(URL("https://orbit.example.invalid"), enteredRequests)
        val secondConnection = BlockingConnection(URL("https://other.example.invalid"), enteredRequests)
        val remote = HttpAuthRemote { url ->
            if (url.host == "orbit.example.invalid") firstConnection else secondConnection
        }
        val secondServer = SERVER.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            baseUrl = "https://other.example.invalid/prefix",
        )
        val executor = Executors.newFixedThreadPool(2)

        try {
            val firstRequest = executor.submit<Throwable?> {
                try {
                    remote.login(SERVER, "synthetic-person", "synthetic password")
                    null
                } catch (error: Throwable) {
                    error
                }
            }
            val secondRequest = executor.submit<Throwable?> {
                try {
                    remote.login(secondServer, "person@example.invalid", "synthetic password")
                    null
                } catch (error: Throwable) {
                    error
                }
            }
            assertTrue(enteredRequests.await(5, TimeUnit.SECONDS))

            remote.cancel(SERVER)

            assertTrue(firstRequest.get(5, TimeUnit.SECONDS) is CancellationException)
            assertTrue(firstConnection.disconnected)
            assertFalse(secondConnection.disconnected)

            remote.cancel(secondServer)
            assertTrue(secondRequest.get(5, TimeUnit.SECONDS) is CancellationException)
            assertTrue(secondConnection.disconnected)
        } finally {
            executor.shutdownNow()
        }
    }

    private fun tokenPairJson() =
        """{"access_token":"${"A".repeat(43)}","refresh_token":"${"B".repeat(43)}","token_type":"Bearer","expires_in":900}"""

    private class RecordingConnection(
        url: URL,
        private val statusCode: Int,
        private val responseHeaders: Map<String, String>,
        private val responseBody: String,
    ) : HttpURLConnection(url) {
        private val requestOutput = ByteArrayOutputStream()
        var disconnected = false
            private set

        override fun connect() {
            connected = true
        }

        override fun disconnect() {
            disconnected = true
        }

        override fun usingProxy(): Boolean = false

        override fun getResponseCode(): Int = statusCode

        override fun getHeaderField(name: String): String? =
            responseHeaders.entries.firstOrNull { it.key.equals(name, ignoreCase = true) }?.value

        override fun getInputStream(): InputStream = ByteArrayInputStream(responseBody.toByteArray(Charsets.UTF_8))

        override fun getOutputStream(): OutputStream = requestOutput

        fun requestBytes() = requestOutput.toByteArray()
    }

    private class BlockingConnection(
        url: URL,
        private val enteredRequests: CountDownLatch,
    ) : HttpURLConnection(url) {
        private val released = CountDownLatch(1)
        private val requestOutput = ByteArrayOutputStream()

        @Volatile
        var disconnected = false
            private set

        override fun disconnect() {
            disconnected = true
            released.countDown()
        }

        override fun connect() = Unit

        override fun usingProxy(): Boolean = false

        override fun getOutputStream(): OutputStream = requestOutput

        override fun getResponseCode(): Int {
            enteredRequests.countDown()
            try {
                if (!released.await(5, TimeUnit.SECONDS)) {
                    throw IOException("test request was not cancelled")
                }
            } catch (error: InterruptedException) {
                Thread.currentThread().interrupt()
                throw IOException("test request interrupted", error)
            }
            if (disconnected) throw IOException("test connection disconnected")
            return 200
        }
    }

    private companion object {
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit/team",
            apiBasePath = "/api/v1",
        )
    }
}
