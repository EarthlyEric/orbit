package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.net.URI
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class HttpDeviceRemoteProtocolTest {
    @Test
    fun listUsesSelectedServerBearerAndParsesOnlyOwnedDeviceFields() {
        val transport = RecordingTransport(listOf(response(200, deviceList)))
        val remote = HttpDeviceRemote(transport)

        val device = remote.list(remote.beginOperation(server), token).single()

        assertEquals(DEVICE_ID, device.id)
        assertEquals("Orbit phone", device.name)
        assertEquals("android", device.platform)
        assertTrue(device.isPrimary)
        assertTrue(device.batteryShared)
        val request = transport.requests.single()
        assertEquals("https://orbit.example.invalid/prefix/api/v1/devices", request.url.toString())
        assertEquals("GET", request.method)
        assertEquals("Bearer $token", request.headers["Authorization"])
        assertEquals("no-store", request.headers["Cache-Control"])
    }

    @Test
    fun updatesOnlyRequestedPreferencesAndRevokeUsesNoContent() {
        val transport = RecordingTransport(listOf(response(200, deviceJson), response(204, "")))
        val remote = HttpDeviceRemote(transport)
        val operation = remote.beginOperation(server)

        remote.update(
            operation,
            token,
            DEVICE_ID,
            DevicePreferencesUpdate(batteryShared = true),
        )
        remote.revoke(operation, token, DEVICE_ID)

        val patch = transport.requests.first()
        assertEquals("PATCH", patch.method)
        assertEquals("$DEVICE_ID", patch.url.path.substringAfterLast('/'))
        val body = JSONObject(patch.body!!.toString(Charsets.UTF_8))
        assertEquals(true, body.getBoolean("battery_shared"))
        assertFalse(body.has("is_primary"))
        assertFalse(body.has("user_id"))
        assertFalse(body.has("owner_id"))
        assertEquals("DELETE", transport.requests.last().method)
    }

    @Test
    fun rejectsUnauthorizedRateLimitedRedirectMissingNoStoreAndUnsafeContext() {
        assertThrows(AuthUnauthorizedException::class.java) {
            val remote = HttpDeviceRemote(RecordingTransport(listOf(response(401, "{}"))))
            remote.list(remote.beginOperation(server), token)
        }
        assertThrows(AuthRateLimitedException::class.java) {
            val remote = HttpDeviceRemote(RecordingTransport(listOf(response(429, "{}"))))
            remote.list(remote.beginOperation(server), token)
        }
        assertThrows(DeviceRemoteException::class.java) {
            val remote = HttpDeviceRemote(RecordingTransport(listOf(response(302, "{}"))))
            remote.list(remote.beginOperation(server), token)
        }
        assertThrows(DeviceRemoteException::class.java) {
            val remote = HttpDeviceRemote(RecordingTransport(listOf(response(200, "{}", cacheControl = null))))
            remote.list(remote.beginOperation(server), token)
        }
        assertThrows(DeviceRemoteException::class.java) {
            val invalidServer = server.copy(baseUrl = "http://orbit.example.invalid")
            val remote = HttpDeviceRemote(RecordingTransport(emptyList()))
            remote.list(remote.beginOperation(invalidServer), token)
        }
        assertThrows(DeviceRemoteException::class.java) {
            val remote = HttpDeviceRemote(RecordingTransport(emptyList()))
            remote.update(
                remote.beginOperation(server),
                token,
                "$DEVICE_ID/../devices",
                DevicePreferencesUpdate(isPrimary = true),
            )
        }
    }

    private data class RecordedRequest(
        val url: URI,
        val method: String,
        val headers: Map<String, String>,
        val body: ByteArray?,
    )

    private class RecordingTransport(
        responses: List<DeviceHttpResponse>,
    ) : DeviceHttpTransport {
        private val responses = ArrayDeque(responses)
        val requests = mutableListOf<RecordedRequest>()
        private val canceled = mutableSetOf<String>()

        override fun execute(
            contextKey: String,
            url: URI,
            method: String,
            headers: Map<String, String>,
            body: ByteArray?,
            maxResponseBytes: Int,
            shouldCancel: () -> Boolean,
        ): DeviceHttpResponse {
            if (shouldCancel() || contextKey in canceled) throw DeviceRemoteException()
            requests += RecordedRequest(url, method, headers, body)
            return responses.removeFirst()
        }

        override fun cancel(contextKey: String) {
            canceled += contextKey
        }
    }

    private companion object {
        val server = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/prefix",
            apiBasePath = "/api/v1",
        )
        val token = "A".repeat(43)
        const val DEVICE_ID = "123e4567-e89b-42d3-a456-426614174000"
        const val deviceJson =
            """{"id":"$DEVICE_ID","name":"Orbit phone","platform":"android","app_version":"0.4.0","is_primary":true,"status":"active","last_seen_at":null,"battery_pct":null,"battery_shared":true}"""
        const val deviceList = """{"items":[$deviceJson]}"""
        fun response(status: Int, body: String, cacheControl: String? = "private, no-store") =
            DeviceHttpResponse(status, cacheControl, body.toByteArray(Charsets.UTF_8))
    }
}
