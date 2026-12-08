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
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class AdminDevicesReaderTest {
    @Test
    fun readsMinimalInstanceBoundPageWithNoStoreElevationRequest(): Unit = runBlocking {
        val transport = FakeTransport(DEVICES_JSON)
        val result = HttpAdminDevicesReader(transport).read(SERVER, ELEVATION_TOKEN, null)

        assertEquals(listOf(DEVICE_A, DEVICE_B), result.items.map { it.deviceRef })
        assertEquals(DEVICE_B, result.nextCursor)
        assertNull(result.items[0].appVersion)
        assertNull(result.items[0].lastSeenAt)
        assertNull(result.items[0].batteryPct)
        assertEquals(73, result.items[1].batteryPct)
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/devices?limit=50",
            transport.url.toString(),
        )
        assertEquals("GET", transport.method)
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("no-store", transport.headers["Cache-Control"])
        assertEquals(64 * 1024, transport.maxResponseBytes)
        assertNull(transport.body)
    }

    @Test
    fun appendsOnlyValidatedLowercasePseudonymCursor(): Unit = runBlocking {
        val transport = FakeTransport(DEVICES_JSON.replace(
            """"next_cursor":"$DEVICE_B"""",
            """"next_cursor":null""",
        ))
        val reader = HttpAdminDevicesReader(transport)

        reader.read(SERVER, ELEVATION_TOKEN, DEVICE_B)

        assertEquals("limit=50&cursor=$DEVICE_B", transport.url?.rawQuery)
        listOf("A".repeat(64), "a".repeat(63), "a".repeat(64) + "a").forEach { invalid ->
            assertThrows(AdminDevicesException::class.java) {
                runBlocking { reader.read(SERVER, ELEVATION_TOKEN, invalid) }
            }
        }
        assertEquals(1, transport.callCount)
    }

    @Test
    fun rejectsIdentityAndUnexpectedOrInvalidDeviceFields(): Unit = runBlocking {
        val invalidResponses = listOf(
            DEVICES_JSON.replace(
                """"status":"active"""",
                """"status":"active","user_id":"private-user"""",
            ),
            DEVICES_JSON.replace(
                """"status":"active"""",
                """"status":"active","name":"Private Phone"""",
            ),
            DEVICES_JSON.replace(""""platform":"android"""", """"platform":"ios""""),
            DEVICES_JSON.replace(""""status":"active"""", """"status":"online""""),
            DEVICES_JSON.replace(""""battery_pct":73""", """"battery_pct":101"""),
            DEVICES_JSON.replace(""""battery_pct":73""", """"battery_pct":73.5"""),
            DEVICES_JSON.replace(
                """"last_seen_at":"2026-11-25T08:00:00Z"""",
                """"last_seen_at":"not-a-time"""",
            ),
            DEVICES_JSON.replace(""""device_ref":"$DEVICE_B"""", """"device_ref":"$DEVICE_A""""),
            DEVICES_JSON.replace(
                """"next_cursor":"$DEVICE_B"""",
                """"next_cursor":"${"c".repeat(64)}"""",
            ),
            DEVICES_JSON.replace(
                """"app_version":"0.4.1"""",
                """"app_version":"${"x".repeat(81)}"""",
            ),
        )

        invalidResponses.forEach { body ->
            assertThrows(AdminDevicesException::class.java) {
                runBlocking {
                    HttpAdminDevicesReader(FakeTransport(body))
                        .read(SERVER, ELEVATION_TOKEN, null)
                }
            }
        }
    }

    @Test
    fun mapsExpiredElevationAndMissingCapability(): Unit = runBlocking {
        val unauthorized = HttpAdminDevicesReader(FakeTransport(DEVICES_JSON, status = 401))
        val forbidden = HttpAdminDevicesReader(FakeTransport(DEVICES_JSON, status = 403))

        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { unauthorized.read(SERVER, ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { forbidden.read(SERVER, ELEVATION_TOKEN, null) }
        }
    }

    @Test
    fun requiresHttpsValidInstanceAndNoStoreBeforeParsing(): Unit = runBlocking {
        val transport = FakeTransport(DEVICES_JSON)
        val reader = HttpAdminDevicesReader(transport)
        assertThrows(AdminDevicesException::class.java) {
            runBlocking {
                reader.read(SERVER.copy(baseUrl = "http://orbit.example.invalid/orbit"),
                    ELEVATION_TOKEN, null)
            }
        }
        assertThrows(AdminDevicesException::class.java) {
            runBlocking { reader.read(SERVER.copy(instanceId = "invalid"), ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { reader.read(SERVER, "invalid", null) }
        }
        assertEquals(0, transport.callCount)

        val cacheable = HttpAdminDevicesReader(FakeTransport(DEVICES_JSON, cacheControl = "private"))
        assertThrows(AdminDevicesException::class.java) {
            runBlocking { cacheable.read(SERVER, ELEVATION_TOKEN, null) }
        }
    }

    @Test
    fun contextCancellationStopsInFlightRead() {
        lateinit var reader: HttpAdminDevicesReader
        val transport = FakeTransport(DEVICES_JSON).apply {
            onExecute = { reader.cancel(SERVER) }
        }
        reader = HttpAdminDevicesReader(transport)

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
        const val DEVICE_A = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
        const val DEVICE_B = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        const val DEVICES_JSON =
            """{"items":[{"device_ref":"$DEVICE_A","platform":"android","app_version":null,"status":"revoked","last_seen_at":null,"battery_pct":null},{"device_ref":"$DEVICE_B","platform":"android","app_version":"0.4.1","status":"active","last_seen_at":"2026-11-25T08:00:00Z","battery_pct":73}],"next_cursor":"$DEVICE_B"}"""
    }
}
