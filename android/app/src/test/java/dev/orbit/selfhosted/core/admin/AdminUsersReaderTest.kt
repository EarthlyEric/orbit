package dev.orbit.selfhosted.core.admin

import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.device.DeviceHttpResponse
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import java.net.URI
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class AdminUsersReaderTest {
    @Test
    fun readsMinimalInstanceBoundPageWithNoStoreElevationRequest(): Unit = runBlocking {
        val transport = FakeTransport(USERS_JSON)
        val result = HttpAdminUsersReader(transport).read(SERVER, ELEVATION_TOKEN, null)

        assertEquals(listOf(USER_A, USER_B), result.items.map { it.id })
        assertEquals("Synthetic User", result.items[0].displayName)
        assertEquals("active", result.items[0].status)
        assertEquals(INSTANT_A, result.items[0].createdAt.toString())
        assertEquals(USER_B, result.nextCursor)
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/users?limit=50",
            transport.url.toString(),
        )
        assertEquals("GET", transport.method)
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("no-store", transport.headers["Cache-Control"])
        assertEquals(64 * 1024, transport.maxResponseBytes)
        assertEquals(null, transport.body)
    }

    @Test
    fun appendsOnlyCanonicalUuidCursor(): Unit = runBlocking {
        val transport = FakeTransport(USERS_JSON.replace(
            """"next_cursor":"$USER_B"""",
            """"next_cursor":null""",
        ))
        val reader = HttpAdminUsersReader(transport)

        reader.read(SERVER, ELEVATION_TOKEN, USER_B)

        assertEquals("limit=50&cursor=$USER_B", transport.url?.rawQuery)
        listOf(
            USER_B.uppercase(),
            "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/../",
            "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa",
        ).forEach { invalid ->
            assertThrows(AdminUsersException::class.java) {
                runBlocking { reader.read(SERVER, ELEVATION_TOKEN, invalid) }
            }
        }
        assertEquals(1, transport.callCount)
    }

    @Test
    fun rejectsIdentityLocationAndUnexpectedOrInvalidUserFields(): Unit = runBlocking {
        val invalidResponses = listOf(
            USERS_JSON.replace(
                """"display_name":"Synthetic User"""",
                """"display_name":"Synthetic User","email":"private@example.invalid"""",
            ),
            USERS_JSON.replace(
                """"display_name":"Synthetic User"""",
                """"display_name":"Synthetic User","role":"admin"""",
            ),
            USERS_JSON.replace(
                """"display_name":"Synthetic User"""",
                """"display_name":"Synthetic User","lat":25.0,"lon":121.0"""",
            ),
            USERS_JSON.replace(""""status":"active"""", """"status":"owner""""),
            USERS_JSON.replace(""""display_name":"Synthetic User"""", """"display_name":""""""),
            USERS_JSON.replace(
                """"display_name":"Synthetic User"""",
                """"display_name":"${"x".repeat(65)}"""",
            ),
            USERS_JSON.replace(
                """"created_at":"2026-11-25T09:00:00Z"""",
                """"created_at":"not-a-time"""",
            ),
            USERS_JSON.replace(""""id":"$USER_B"""", """"id":"$USER_A""""),
            USERS_JSON.replace(
                """"next_cursor":"$USER_B"""",
                """"next_cursor":"$USER_A"""",
            ),
        )

        invalidResponses.forEach { body ->
            assertThrows(AdminUsersException::class.java) {
                runBlocking {
                    HttpAdminUsersReader(FakeTransport(body))
                        .read(SERVER, ELEVATION_TOKEN, null)
                }
            }
        }
    }

    @Test
    fun mapsExpiredElevationAndMissingCapability(): Unit = runBlocking {
        val unauthorized = HttpAdminUsersReader(FakeTransport(USERS_JSON, status = 401))
        val forbidden = HttpAdminUsersReader(FakeTransport(USERS_JSON, status = 403))

        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { unauthorized.read(SERVER, ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { forbidden.read(SERVER, ELEVATION_TOKEN, null) }
        }
    }

    @Test
    fun requiresHttpsValidInstanceAndNoStoreBeforeParsing(): Unit = runBlocking {
        val transport = FakeTransport(USERS_JSON)
        val reader = HttpAdminUsersReader(transport)
        assertThrows(AdminUsersException::class.java) {
            runBlocking {
                reader.read(SERVER.copy(baseUrl = "http://orbit.example.invalid/orbit"),
                    ELEVATION_TOKEN, null)
            }
        }
        assertThrows(AdminUsersException::class.java) {
            runBlocking { reader.read(SERVER.copy(instanceId = "invalid"), ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { reader.read(SERVER, "invalid", null) }
        }
        assertEquals(0, transport.callCount)

        val cacheable = HttpAdminUsersReader(FakeTransport(USERS_JSON, cacheControl = "private"))
        assertThrows(AdminUsersException::class.java) {
            runBlocking { cacheable.read(SERVER, ELEVATION_TOKEN, null) }
        }
    }

    @Test
    fun contextCancellationStopsInFlightRead() {
        lateinit var reader: HttpAdminUsersReader
        val transport = FakeTransport(USERS_JSON).apply {
            onExecute = { reader.cancel(SERVER) }
        }
        reader = HttpAdminUsersReader(transport)

        assertThrows(CancellationException::class.java) {
            runBlocking { reader.read(SERVER, ELEVATION_TOKEN, null) }
        }
        assertEquals(1, transport.cancelCount)
    }

    private class FakeTransport(
        private val responseBody: String,
        private val status: Int = 200,
        private val cacheControl: String = "no-store",
    ) : DeviceHttpTransport {
        var callCount = 0
        var cancelCount = 0
        var url: URI? = null
        var method: String? = null
        var headers: Map<String, String> = emptyMap()
        var body: ByteArray? = null
        var maxResponseBytes: Int = 0
        var onExecute: (() -> Unit)? = null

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
            this.maxResponseBytes = maxResponseBytes
            onExecute?.invoke()
            if (shouldCancel()) throw CancellationException("request cancelled")
            return DeviceHttpResponse(status, cacheControl, responseBody.toByteArray())
        }

        override fun cancel(contextKey: String) {
            cancelCount++
        }
    }

    private companion object {
        const val USER_A = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        const val USER_B = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
        const val INSTANT_A = "2026-11-25T09:00:00Z"
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        const val USERS_JSON =
            """{"items":[{"id":"$USER_A","display_name":"Synthetic User","status":"active","created_at":"$INSTANT_A"},{"id":"$USER_B","display_name":"Synthetic Other","status":"suspended","created_at":"2026-11-25T08:00:00Z"}],"next_cursor":"$USER_B"}"""
    }
}
