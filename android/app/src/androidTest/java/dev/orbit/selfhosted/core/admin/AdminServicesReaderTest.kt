package dev.orbit.selfhosted.core.admin

import androidx.test.ext.junit.runners.AndroidJUnit4
import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.device.DeviceHttpResponse
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import java.net.URI
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AdminServicesReaderTest {
    @Test
    fun readsStrictInstanceBoundServiceSummaryWithNoStore(): Unit = runBlocking {
        val transport = FakeTransport(SERVICES_JSON)
        val reader = HttpAdminServicesReader(transport)

        val result = reader.read(SERVER, ELEVATION_TOKEN)

        assertEquals(listOf("api", "postgres", "redis"), result.items.map { it.name })
        assertEquals(listOf("healthy", "healthy", "down"), result.items.map { it.status })
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/services",
            transport.url?.toString(),
        )
        assertEquals("GET", transport.method)
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("no-store", transport.headers["Cache-Control"])
        assertEquals(16 * 1024, transport.maxResponseBytes)
    }

    @Test
    fun rejectsUnknownOrPrivateResponseFields(): Unit = runBlocking {
        val responses = listOf(
            SERVICES_JSON.replace(
                """"status":"healthy"""",
                """"status":"healthy","dsn":"postgres://private"""",
            ),
            SERVICES_JSON.replace(
                """"name":"api"""",
                """"name":"user@example.invalid"""",
            ),
        )

        responses.forEach { body ->
            val reader = HttpAdminServicesReader(FakeTransport(body))
            assertThrows(AdminServicesException::class.java) {
                runBlocking { reader.read(SERVER, ELEVATION_TOKEN) }
            }
        }
    }

    @Test
    fun mapsUnauthorizedAndForbiddenResponses(): Unit = runBlocking {
        val unauthorized = HttpAdminServicesReader(FakeTransport(SERVICES_JSON, statusCode = 401))
        val forbidden = HttpAdminServicesReader(FakeTransport(SERVICES_JSON, statusCode = 403))

        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { unauthorized.read(SERVER, ELEVATION_TOKEN) }
        }
        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { forbidden.read(SERVER, ELEVATION_TOKEN) }
        }
    }

    @Test
    fun rejectsInvalidInstanceAndNonHttpsBeforeTransport(): Unit = runBlocking {
        val transport = FakeTransport(SERVICES_JSON)
        val reader = HttpAdminServicesReader(transport)
        val invalidInstance = SERVER.copy(instanceId = "not-an-instance")
        val insecureServer = SERVER.copy(baseUrl = "http://orbit.example.invalid/orbit")

        assertThrows(AdminServicesException::class.java) {
            runBlocking { reader.read(invalidInstance, ELEVATION_TOKEN) }
        }
        assertThrows(AdminServicesException::class.java) {
            runBlocking { reader.read(insecureServer, ELEVATION_TOKEN) }
        }
        assertEquals(0, transport.calls)
    }

    private class FakeTransport(
        private val body: String,
        private val statusCode: Int = 200,
        private val cacheControl: String = "no-store",
    ) : DeviceHttpTransport {
        var calls = 0
        var url: URI? = null
        var method: String? = null
        var headers: Map<String, String> = emptyMap()
        var maxResponseBytes: Int = 0

        override fun execute(
            contextKey: String,
            url: URI,
            method: String,
            headers: Map<String, String>,
            body: ByteArray?,
            maxResponseBytes: Int,
            shouldCancel: () -> Boolean,
        ): DeviceHttpResponse {
            calls++
            this.url = url
            this.method = method
            this.headers = headers
            this.maxResponseBytes = maxResponseBytes
            if (shouldCancel()) throw kotlinx.coroutines.CancellationException()
            return DeviceHttpResponse(
                statusCode = statusCode,
                cacheControl = cacheControl,
                body = this.body.toByteArray(),
            )
        }

        override fun cancel(contextKey: String) = Unit
    }

    private companion object {
        val ELEVATION_TOKEN = "E".repeat(43)
        const val SERVICES_JSON =
            """{"items":[{"name":"api","status":"healthy","updated_at":"2026-11-25T00:00:00Z"},{"name":"postgres","status":"healthy","updated_at":"2026-11-25T00:00:00Z"},{"name":"redis","status":"down","updated_at":"2026-11-25T00:00:00Z"}]}"""
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
    }
}
