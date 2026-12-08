package dev.orbit.selfhosted.core.invitation

import dev.orbit.selfhosted.core.FakeHttpConnection
import dev.orbit.selfhosted.core.auth.AuthConflictException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import java.net.URL
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class HttpInvitationRemoteTest {
    private val context = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid/orbit",
        apiBasePath = "/api/v1",
    )

    @Test
    fun createSendsLifetimeWithBearerAndParsesCode() {
        var connection: FakeHttpConnection? = null
        val remote = HttpInvitationRemote { url ->
            FakeHttpConnection(url, 201, createdBody()).also { connection = it }
        }

        val created = remote.create(remote.beginOperation(context), TOKEN, InvitationLifetimes.SEVEN_DAYS)

        val sent = requireNotNull(connection)
        assertEquals("https://orbit.example.invalid/orbit/api/v1/registration-invitations", sent.url.toString())
        assertEquals("POST", sent.requestMethod)
        assertEquals("Bearer $TOKEN", sent.sentHeaders["Authorization"])
        assertEquals(604_800, JSONObject(sent.sentBody.toString()).getInt("expires_in_seconds"))
        assertEquals("SyntheticInviteCode_Ab", created.code)
    }

    @Test
    fun rejectsLifetimesOutsideTheOfferedChoices() {
        val remote = HttpInvitationRemote { url -> FakeHttpConnection(url, 201, createdBody()) }
        assertThrows(IllegalArgumentException::class.java) {
            remote.create(remote.beginOperation(context), TOKEN, 60)
        }
    }

    @Test
    fun mapsDeniedAndNotInviteOnlyAndOtherConflicts() {
        fun remoteReturning(status: Int, body: String) =
            HttpInvitationRemote { url -> FakeHttpConnection(url, status, body) }

        val forbidden = remoteReturning(403, error("FORBIDDEN"))
        assertThrows(AuthForbiddenException::class.java) {
            forbidden.create(forbidden.beginOperation(context), TOKEN, InvitationLifetimes.ONE_DAY)
        }
        val notInviteOnly = remoteReturning(409, error("REGISTRATION_NOT_INVITE_ONLY"))
        assertThrows(InvitationNotInviteOnlyException::class.java) {
            notInviteOnly.create(notInviteOnly.beginOperation(context), TOKEN, InvitationLifetimes.ONE_DAY)
        }
        val conflict = remoteReturning(409, error("CONFLICT"))
        assertThrows(AuthConflictException::class.java) {
            conflict.revoke(conflict.beginOperation(context), TOKEN, INVITATION_ID)
        }
    }

    @Test
    fun rejectsRedirectsCacheableResponsesAndLeakedCodesInList() {
        val redirect = HttpInvitationRemote { url -> FakeHttpConnection(url, 302) }
        assertThrows(AuthRedirectRejectedException::class.java) {
            redirect.list(redirect.beginOperation(context), TOKEN)
        }
        val cacheable = HttpInvitationRemote { url ->
            FakeHttpConnection(url, 200, """{"items":[]}""", mapOf("Content-Type" to "application/json"))
        }
        assertThrows(AuthTransportException::class.java) {
            cacheable.list(cacheable.beginOperation(context), TOKEN)
        }
        val leaked = HttpInvitationRemote { url ->
            FakeHttpConnection(url, 200, """{"items":[${createdBody()}]}""")
        }
        assertThrows(AuthTransportException::class.java) {
            leaked.list(leaked.beginOperation(context), TOKEN)
        }
    }

    @Test
    fun revokeOnlyAcceptsCanonicalIdsAndHttpsServers() {
        val remote = HttpInvitationRemote { url -> FakeHttpConnection(url, 204) }
        remote.revoke(remote.beginOperation(context), TOKEN, INVITATION_ID)

        assertThrows(IllegalArgumentException::class.java) {
            remote.revoke(remote.beginOperation(context), TOKEN, "../admin")
        }
        assertThrows(IllegalArgumentException::class.java) {
            remote.buildUrl(context.copy(baseUrl = "http://orbit.example.invalid"), "/registration-invitations")
        }
        assertEquals(
            URL("https://orbit.example.invalid/orbit/api/v1/registration-invitations/$INVITATION_ID"),
            remote.buildUrl(context, "/registration-invitations/$INVITATION_ID"),
        )
    }

    private fun error(code: String) = """{"error":{"code":"$code","message":"x","request_id":"r"}}"""

    private fun createdBody() = """
        {"id":"$INVITATION_ID","creator_id":"00000000-0000-4000-8000-000000000001",
         "created_at":"2026-12-01T00:00:00Z","expires_at":"2026-12-08T00:00:00Z",
         "max_uses":1,"use_count":0,"revoked_at":null,"consumed_at":null,
         "code":"SyntheticInviteCode_Ab"}
    """.trimIndent()

    private companion object {
        const val TOKEN = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"
        const val INVITATION_ID = "00000000-0000-4000-8000-000000000031"
    }
}
