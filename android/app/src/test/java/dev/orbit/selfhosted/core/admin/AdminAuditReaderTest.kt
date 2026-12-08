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

class AdminAuditReaderTest {
    @Test
    fun parsesMinimalPaginatedEventsAndSendsNoStoreElevationRequest(): Unit = runBlocking {
        val transport = FakeTransport(AUDIT_JSON)
        val reader = HttpAdminAuditReader(transport)

        val result = reader.read(SERVER, ELEVATION_TOKEN, null)

        assertEquals(listOf("100", "99"), result.items.map { it.id })
        assertEquals("99", result.nextCursor)
        assertEquals(
            "https://orbit.example.invalid/orbit/api/v1/admin/audit-events?limit=50",
            transport.url.toString(),
        )
        assertEquals("limit=50", transport.url?.rawQuery)
        assertEquals("GET", transport.method)
        assertEquals("Bearer $ELEVATION_TOKEN", transport.headers["Authorization"])
        assertEquals("no-store", transport.headers["Cache-Control"])
        assertEquals(64 * 1024, transport.maxResponseBytes)
        assertEquals(null, transport.body)
    }

    @Test
    fun appendsOnlyValidatedDecimalCursor() = runBlocking {
        val transport = FakeTransport(AUDIT_JSON.replace(""""next_cursor":"99"""", """"next_cursor":null"""))
        val reader = HttpAdminAuditReader(transport)

        reader.read(SERVER, ELEVATION_TOKEN, "101")

        assertEquals("limit=50&cursor=101", transport.url?.rawQuery)
        assertThrows(AdminAuditException::class.java) {
            runBlocking { reader.read(SERVER, ELEVATION_TOKEN, "01") }
        }
        assertThrows(AdminAuditException::class.java) {
            runBlocking { reader.read(SERVER, ELEVATION_TOKEN, "9223372036854775808") }
        }
        assertEquals(1, transport.callCount)
    }

    @Test
    fun rejectsFreeTextOrUnexpectedAuditFieldsAndInvalidPagination() = runBlocking {
        val invalidResponses = listOf(
            AUDIT_JSON.replace(
                """"request_id":"req-synthetic-100"""",
                """"request_id":"req-synthetic-100","reason":"private text"""",
            ),
            AUDIT_JSON.replace(
                """"request_id":"req-synthetic-100"""",
                """"request_id":"bad\nrequest"""",
            ),
            AUDIT_JSON.replace(""""next_cursor":"99"""", """"next_cursor":"099""""),
            AUDIT_JSON.replace(""""action":"admin.user.suspended"""", """"action":"custom""""),
            AUDIT_JSON.replace(""""target_type":"user"""", """"target_type":"location""""),
            AUDIT_JSON.replace(""""id":"99"""", """"id":"101""""),
            AUDIT_JSON.replace(
                """"next_cursor":"99"""",
                """"next_cursor":"100"""",
            ),
        )

        invalidResponses.forEach { body ->
            val reader = HttpAdminAuditReader(FakeTransport(body))
            assertThrows(AdminAuditException::class.java) {
                runBlocking { reader.read(SERVER, ELEVATION_TOKEN, null) }
            }
        }
    }

    @Test
    fun acceptsEveryContractActionIncludingAccountRecovery(): Unit = runBlocking {
        listOf(
            "admin.user.invitation_permission_changed",
            "auth.recovery_codes.regenerated",
            "auth.password_recovered",
            "admin.user.password_reset_issued",
            "admin.user.password_reset_revoked",
            "auth.mfa_reset",
            "auth.device_link.approved",
        ).forEach { action ->
            val reader = HttpAdminAuditReader(
                FakeTransport(AUDIT_JSON.replace(""""action":"admin.user.suspended"""", """"action":"$action"""")),
            )
            assertEquals(action, reader.read(SERVER, ELEVATION_TOKEN, null).items.first().action)
        }
        val policy = HttpAdminAuditReader(
            FakeTransport(
                AUDIT_JSON.replace(
                    """"action":"admin.user.suspended","target_type":"user"""",
                    """"action":"admin.registration_policy.changed","target_type":"server_settings"""",
                ),
            ),
        )
        assertEquals("server_settings", policy.read(SERVER, ELEVATION_TOKEN, null).items.first().targetType)
        val mismatched = HttpAdminAuditReader(
            FakeTransport(AUDIT_JSON.replace(""""target_type":"user"""", """"target_type":"server_settings"""")),
        )
        assertThrows(AdminAuditException::class.java) {
            runBlocking { mismatched.read(SERVER, ELEVATION_TOKEN, null) }
        }
    }

    @Test
    fun mapsExpiredElevationAndMissingCapability() = runBlocking {
        val unauthorized = HttpAdminAuditReader(FakeTransport(AUDIT_JSON, status = 401))
        val forbidden = HttpAdminAuditReader(FakeTransport(AUDIT_JSON, status = 403))

        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { unauthorized.read(SERVER, ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthForbiddenException::class.java) {
            runBlocking { forbidden.read(SERVER, ELEVATION_TOKEN, null) }
        }
        Unit
    }

    @Test
    fun requiresHttpsValidInstanceAndNoStoreBeforeParsing() = runBlocking {
        val transport = FakeTransport(AUDIT_JSON)
        val reader = HttpAdminAuditReader(transport)
        assertThrows(AdminAuditException::class.java) {
            runBlocking {
                reader.read(
                    SERVER.copy(baseUrl = "http://orbit.example.invalid/orbit"),
                    ELEVATION_TOKEN,
                    null,
                )
            }
        }
        assertThrows(AdminAuditException::class.java) {
            runBlocking { reader.read(SERVER.copy(instanceId = "invalid"), ELEVATION_TOKEN, null) }
        }
        assertThrows(AuthElevationRejectedException::class.java) {
            runBlocking { reader.read(SERVER, "invalid", null) }
        }
        assertEquals(0, transport.callCount)

        val cacheable = HttpAdminAuditReader(FakeTransport(AUDIT_JSON, cacheControl = "private"))
        assertThrows(AdminAuditException::class.java) {
            runBlocking { cacheable.read(SERVER, ELEVATION_TOKEN, null) }
        }
        Unit
    }

    @Test
    fun contextCancellationStopsInFlightRead() {
        lateinit var reader: HttpAdminAuditReader
        val transport = FakeTransport(AUDIT_JSON).apply {
            onExecute = { reader.cancel(SERVER) }
        }
        reader = HttpAdminAuditReader(transport)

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
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        const val AUDIT_JSON =
            """{"items":[{"id":"100","actor_id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","action":"admin.user.suspended","target_type":"user","target_id":"e07ee0b4-c4db-46d5-b744-903b71a703d2","result":"success","request_id":"req-synthetic-100","occurred_at":"2026-11-25T08:00:00Z"},{"id":"99","actor_id":"7b0be5c7-2818-44e2-8e35-84cd0bdcae5b","action":"admin.user.reactivated","target_type":"user","target_id":"e07ee0b4-c4db-46d5-b744-903b71a703d2","result":"success","request_id":"req-synthetic-99","occurred_at":"2026-11-25T07:00:00Z"}],"next_cursor":"99"}"""
    }
}
