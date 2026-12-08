package dev.orbit.selfhosted.core.admin

import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.parseOrbitResetLink
import dev.orbit.selfhosted.core.device.DeviceHttpResponse
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import java.net.URI
import java.time.Instant
import kotlinx.coroutines.runBlocking
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class AdminPasswordResetClientTest {
    @Test
    fun issuesWithReasonAndElevationAndParsesTheOneTimeCode(): Unit = runBlocking {
        val transport = FakeTransport(201, """{"code":"ABCD-EFGH-JKMN-PQRS","expires_at":"2026-12-08T12:30:00Z"}""")
        val client = HttpAdminPasswordResetClient(transport)

        val result = client.issue(SERVER, ELEVATION_TOKEN, USER_ID, "  Lost password and codes  ")

        assertEquals(
            AdminPasswordResetResult.Issued(
                IssuedPasswordReset(USER_ID, "ABCD-EFGH-JKMN-PQRS", Instant.parse("2026-12-08T12:30:00Z")),
            ),
            result,
        )
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/users/$USER_ID/password-reset-codes",
            transport.url.toString(),
        )
        assertEquals("POST", transport.method)
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("Lost password and codes", JSONObject(String(transport.body!!)).getString("reason"))
        assertEquals(setOf("reason"), JSONObject(String(transport.body!!)).keys().asSequence().toSet())
    }

    @Test
    fun rejectsShortReasonsLocallyAndMalformedOrCacheableResponses(): Unit = runBlocking {
        val local = FakeTransport(201, "{}")
        assertEquals(
            AdminPasswordResetResult.InvalidReason,
            HttpAdminPasswordResetClient(local).issue(SERVER, ELEVATION_TOKEN, USER_ID, "x"),
        )
        assertEquals(0, local.callCount)

        listOf(
            FakeTransport(201, """{"code":"ABCD-EFGH-JKMN-PQRS","expires_at":"2026-12-08T12:30:00Z"}""", cacheControl = null),
            FakeTransport(201, """{"code":"not-a-code","expires_at":"2026-12-08T12:30:00Z"}"""),
            FakeTransport(201, """{"code":"ABCD-EFGH-JKMN-PQRS","expires_at":"soon"}"""),
            FakeTransport(201, """{"code":"ABCD-EFGH-JKMN-PQRS","expires_at":"2026-12-08T12:30:00Z","username":"x"}"""),
        ).forEach { transport ->
            assertEquals(
                AdminPasswordResetResult.Failed,
                HttpAdminPasswordResetClient(transport).issue(SERVER, ELEVATION_TOKEN, USER_ID, "Lost password and codes"),
            )
        }
    }

    @Test
    fun mapsServerDenialsAndRevokes(): Unit = runBlocking {
        val expected = mapOf(
            403 to AdminPasswordResetResult.Forbidden,
            404 to AdminPasswordResetResult.NotFound,
            409 to AdminPasswordResetResult.Conflict,
            500 to AdminPasswordResetResult.Failed,
        )
        expected.forEach { (status, result) ->
            assertEquals(
                result,
                HttpAdminPasswordResetClient(FakeTransport(status, "{}"))
                    .issue(SERVER, ELEVATION_TOKEN, USER_ID, "Lost password and codes"),
            )
        }
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking {
                HttpAdminPasswordResetClient(FakeTransport(401, "{}"))
                    .issue(SERVER, ELEVATION_TOKEN, USER_ID, "Lost password and codes")
            }
        }

        val revoke = FakeTransport(204, "")
        assertEquals(
            AdminPasswordResetResult.Revoked,
            HttpAdminPasswordResetClient(revoke).revoke(SERVER, ELEVATION_TOKEN, USER_ID),
        )
        assertEquals("DELETE", revoke.method)
        assertEquals(null, revoke.body)
        assertEquals(
            AdminPasswordResetResult.NotFound,
            HttpAdminPasswordResetClient(FakeTransport(404, "{}")).revoke(SERVER, ELEVATION_TOKEN, USER_ID),
        )
    }

    @Test
    fun resetLinkRoundTripsThroughTheAppParser() {
        val link = orbitResetLink(SERVER.baseUrl, SERVER.instanceId, "ABCD-EFGH-JKMN-PQRS")
        assertTrue(link.startsWith("orbit://reset?"))
        val parsed = parseOrbitResetLink(link)
        assertEquals(SERVER.baseUrl, parsed?.server)
        assertEquals(SERVER.instanceId, parsed?.instanceId)
        assertEquals("ABCDEFGHJKMNPQRS", parsed?.code)
    }

    private class FakeTransport(
        private val status: Int,
        private val responseBody: String,
        private val cacheControl: String? = "no-store",
    ) : DeviceHttpTransport {
        var callCount = 0
        var url: URI? = null
        var method: String? = null
        var headers: Map<String, String> = emptyMap()
        var body: ByteArray? = null

        override fun execute(
            contextKey: String,
            url: URI,
            method: String,
            headers: Map<String, String>,
            body: ByteArray?,
            maxResponseBytes: Int,
            shouldCancel: () -> Boolean,
        ): DeviceHttpResponse {
            callCount++
            this.url = url
            this.method = method
            this.headers = headers
            this.body = body
            return DeviceHttpResponse(status, cacheControl, responseBody.toByteArray())
        }

        override fun cancel(contextKey: String) = Unit
    }

    private companion object {
        const val USER_ID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
    }
}
