package dev.orbit.selfhosted.core.admin

import androidx.test.ext.junit.runners.AndroidJUnit4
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
class AdminOverviewReaderTest {
    @Test
    fun readsStrictAggregateWithInstanceBoundElevationAndNoStore(): Unit = runBlocking {
        val transport = FakeTransport(
            response = jsonResponse(
                """{"active_devices":4,"ws_connections":2,"location_ingest_5m":9,"generated_at":"2026-11-25T00:00:00Z"}""",
            ),
        )
        val reader = HttpAdminOverviewReader(transport)

        val result = reader.read(SERVER, ELEVATION_TOKEN)

        assertEquals(4L, result.activeDevices)
        assertEquals(2L, result.webSocketConnections)
        assertEquals(9L, result.locationIngestLastFiveMinutes)
        assertEquals("2026-11-25T00:00:00Z", result.generatedAt.toString())
        assertEquals("GET", transport.method)
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/overview",
            transport.url.toString(),
        )
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("no-store", transport.headers["Cache-Control"])
    }

    @Test
    fun rejectsPersonalOrUnknownResponseFields(): Unit = runBlocking {
        val reader = HttpAdminOverviewReader(
            FakeTransport(
                response = jsonResponse(
                    """{"active_devices":4,"ws_connections":2,"location_ingest_5m":9,"generated_at":"2026-11-25T00:00:00Z","email":"synthetic@example.invalid"}""",
                ),
            ),
        )

        assertThrows(AdminOverviewException::class.java) {
            runBlocking { reader.read(SERVER, ELEVATION_TOKEN) }
        }
    }

    private class FakeTransport(
        private val response: DeviceHttpResponse = jsonResponse("{}"),
        private val status: Int = response.statusCode,
    ) : DeviceHttpTransport {
        var url: URI? = null
        var method: String? = null
        var headers: Map<String, String> = emptyMap()

        override fun execute(
            contextKey: String,
            url: URI,
            method: String,
            headers: Map<String, String>,
            body: ByteArray?,
            maxResponseBytes: Int,
            shouldCancel: () -> Boolean,
        ): DeviceHttpResponse {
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
