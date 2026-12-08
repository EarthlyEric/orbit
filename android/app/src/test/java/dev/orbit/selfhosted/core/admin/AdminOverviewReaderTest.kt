package dev.orbit.selfhosted.core.admin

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

class AdminOverviewReaderTest {
    @Test
    fun rejectsResponseWithoutNoStore(): Unit = runBlocking {
        val reader = HttpAdminOverviewReader(
            FakeTransport(
                response = DeviceHttpResponse(
                    200,
                    "private",
                    """{"active_devices":4,"ws_connections":2,"location_ingest_5m":9,"generated_at":"2026-11-25T00:00:00Z"}"""
                        .toByteArray(),
                ),
            ),
        )

        assertThrows(AdminOverviewException::class.java) {
            runBlocking { reader.read(SERVER, ELEVATION_TOKEN) }
        }
    }

    @Test
    fun mapsExpiredElevationAndForbiddenCapabilityWithoutLoggingOutSession(): Unit = runBlocking {
        val unauthorizedReader = HttpAdminOverviewReader(FakeTransport(status = 401))
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { unauthorizedReader.read(SERVER, ELEVATION_TOKEN) }
        }

        val forbiddenReader = HttpAdminOverviewReader(FakeTransport(status = 403))
        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { forbiddenReader.read(SERVER, ELEVATION_TOKEN) }
        }
    }

    @Test
    fun rejectsNonHttpsOrMalformedInstanceBeforeTransport(): Unit = runBlocking {
        val transport = FakeTransport(response = jsonResponse("{}"))
        val reader = HttpAdminOverviewReader(transport)

        assertThrows(AdminOverviewException::class.java) {
            runBlocking {
                reader.read(SERVER.copy(baseUrl = "http://orbit.example.invalid"), ELEVATION_TOKEN)
            }
        }
        assertThrows(AdminOverviewException::class.java) {
            runBlocking {
                reader.read(SERVER.copy(instanceId = "not-an-instance"), ELEVATION_TOKEN)
            }
        }
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { reader.read(SERVER, "invalid") }
        }
        assertEquals(0, transport.callCount)
    }

    private class FakeTransport(
        private val response: DeviceHttpResponse = jsonResponse("{}"),
        private val status: Int = response.statusCode,
    ) : DeviceHttpTransport {
        var url: URI? = null
        var method: String? = null
        var headers: Map<String, String> = emptyMap()
        var callCount = 0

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
            if (shouldCancel()) throw kotlinx.coroutines.CancellationException()
            return response.copy(statusCode = status)
        }

        override fun cancel(contextKey: String) = Unit
    }

    private companion object {
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )

        fun jsonResponse(value: String) =
            DeviceHttpResponse(200, "no-store", value.toByteArray())
    }
}
