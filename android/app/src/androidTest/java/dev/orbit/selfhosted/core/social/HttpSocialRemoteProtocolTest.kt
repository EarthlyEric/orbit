package dev.orbit.selfhosted.core.social

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.CancellationException
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class HttpSocialRemoteProtocolTest {
    @Test
    fun socialOperationsUseScopedHttpsNoStoreBearerAndOffByDefaultOptionalScopes() {
        val responses = mutableListOf<RecordingConnection>()
        val friendship = friendshipJson()
        val grant = grantJson()
        val remote = HttpSocialRemote { url ->
            val response = when {
                url.path.endsWith("/friends") -> """{"items":[$friendship]}"""
                url.path.endsWith("/sharing/grants") -> """{"items":[$grant]}"""
                url.path.endsWith("/sharing/grants/$VIEWER_ID") -> grant
                else -> friendship
            }
            RecordingConnection(
                url = url,
                statusCode = { method ->
                    if (method == "DELETE") HttpURLConnection.HTTP_NO_CONTENT
                    else HttpURLConnection.HTTP_OK
                },
                responseHeaders = mapOf("Cache-Control" to "private, no-store"),
                responseBody = response,
            ).also(responses::add)
        }
        val operation = remote.beginOperation(SERVER)

        assertEquals(FRIENDSHIP_ID, remote.listFriends(operation, TOKEN).single().id)
        assertEquals(FRIENDSHIP_ID, remote.invite(operation, TOKEN, VIEWER_ID).id)
        assertEquals("accepted", remote.accept(operation, TOKEN, FRIENDSHIP_ID).status)
        assertEquals("accepted", remote.decline(operation, TOKEN, FRIENDSHIP_ID).status)
        assertEquals("accepted", remote.block(operation, TOKEN, FRIENDSHIP_ID).status)
        remote.remove(operation, TOKEN, FRIENDSHIP_ID)
        assertEquals(1, remote.listGrants(operation, TOKEN).size)
        remote.putGrant(operation, TOKEN, VIEWER_ID, SharingGrantUpdate(canViewLatest = true))
        remote.revokeGrant(operation, TOKEN, VIEWER_ID)

        assertEquals(9, responses.size)
        assertTrue(responses.all {
            it.getRequestProperty("Authorization") == "Bearer $TOKEN" &&
                it.getRequestProperty("Cache-Control") == "no-store" &&
                !it.instanceFollowRedirects &&
                it.url.protocol == "https" &&
                it.disconnected
        })
        assertEquals("/orbit/team/api/v1/friends", responses[0].url.path)
        assertEquals("GET", responses[0].requestMethod)
        assertEquals("/orbit/team/api/v1/friends/invitations", responses[1].url.path)
        assertEquals("POST", responses[1].requestMethod)
        assertEquals(
            setOf("addressee_id"),
            JSONObject(responses[1].requestBytes().toString(Charsets.UTF_8)).keys().asSequence().toSet(),
        )
        assertEquals("/orbit/team/api/v1/friends/invitations/$FRIENDSHIP_ID/accept", responses[2].url.path)
        assertEquals("/orbit/team/api/v1/friends/invitations/$FRIENDSHIP_ID/decline", responses[3].url.path)
        assertEquals("/orbit/team/api/v1/friends/$FRIENDSHIP_ID/block", responses[4].url.path)
        assertEquals("DELETE", responses[5].requestMethod)
        assertEquals("GET", responses[6].requestMethod)
        assertEquals("PUT", responses[7].requestMethod)
        assertEquals("/orbit/team/api/v1/sharing/grants/$VIEWER_ID", responses[7].url.path)
        val update = JSONObject(responses[7].requestBytes().toString(Charsets.UTF_8))
        assertEquals(
            setOf(
                "can_view_latest",
                "can_view_battery",
                "can_view_history",
                "can_receive_geofence",
                "can_view_place",
            ),
            update.keys().asSequence().toSet(),
        )
        assertTrue(update.getBoolean("can_view_latest"))
        assertFalse(update.getBoolean("can_view_battery"))
        assertFalse(update.getBoolean("can_view_history"))
        assertFalse(update.getBoolean("can_receive_geofence"))
        assertFalse(update.getBoolean("can_view_place"))
        assertEquals("DELETE", responses[8].requestMethod)
    }

    @Test
    fun httpErrorsAndCacheRedirectFailuresAreMappedWithoutReadingBodies() {
        fun remote(status: Int, headers: Map<String, String>) = HttpSocialRemote { url ->
            RecordingConnection(url, { status }, headers, "{}")
        }
        fun list(remote: HttpSocialRemote) =
            remote.listFriends(remote.beginOperation(SERVER), TOKEN)

        assertThrows(AuthUnauthorizedException::class.java) {
            list(remote(401, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(AuthForbiddenException::class.java) {
            list(remote(403, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(SocialNotFoundException::class.java) {
            list(remote(404, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(SocialConflictException::class.java) {
            list(remote(409, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(AuthRateLimitedException::class.java) {
            list(remote(429, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(AuthRedirectRejectedException::class.java) {
            list(remote(302, mapOf("Cache-Control" to "no-store")))
        }
        assertThrows(AuthTransportException::class.java) {
            list(remote(200, emptyMap()))
        }
    }

    @Test
    fun cancellingOneInstanceInvalidatesOnlyItsSocialOperation() {
        val otherServer = SERVER.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            baseUrl = "https://other.example.invalid/prefix",
        )
        val connections = mutableListOf<RecordingConnection>()
        val remote = HttpSocialRemote { url ->
            RecordingConnection(
                url = url,
                statusCode = { HttpURLConnection.HTTP_OK },
                responseHeaders = mapOf("Cache-Control" to "no-store"),
                responseBody = """{"items":[]}""",
            ).also(connections::add)
        }
        val staleOperation = remote.beginOperation(SERVER)
        val otherOperation = remote.beginOperation(otherServer)
        remote.cancel(SERVER)

        assertThrows(CancellationException::class.java) {
            remote.listFriends(staleOperation, TOKEN)
        }
        assertTrue(remote.listFriends(otherOperation, TOKEN).isEmpty())
        assertEquals(1, connections.size)
        assertTrue(connections.single().disconnected)
    }

    private fun friendshipJson() =
        """{"id":"$FRIENDSHIP_ID","requester_id":"$OWNER_ID","addressee_id":"$VIEWER_ID","status":"accepted","display_name":"Synthetic friend"}"""

    private fun grantJson() =
        """{"owner_id":"$OWNER_ID","viewer_id":"$VIEWER_ID","status":"active","revision":1,"can_view_latest":true,"can_view_battery":false,"can_view_history":false,"can_receive_geofence":false,"can_view_place":false,"viewer_display_name":"Synthetic viewer"}"""

    private class RecordingConnection(
        url: URL,
        private val statusCode: (String) -> Int,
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

        override fun getResponseCode(): Int = statusCode(requestMethod)

        override fun getHeaderField(name: String): String? =
            responseHeaders.entries.firstOrNull { it.key.equals(name, ignoreCase = true) }?.value

        override fun getInputStream(): InputStream =
            ByteArrayInputStream(responseBody.toByteArray(Charsets.UTF_8))

        override fun getOutputStream(): OutputStream = requestOutput

        fun requestBytes() = requestOutput.toByteArray()
    }

    private companion object {
        const val OWNER_ID = "c72afe01-00b0-4000-8000-000000000001"
        const val VIEWER_ID = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
        const val FRIENDSHIP_ID = "f124a66e-bda8-4ee8-9a38-f2f23dd255a1"
        val TOKEN = "A".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = OWNER_ID,
            baseUrl = "https://orbit.example.invalid/orbit/team",
            apiBasePath = "/api/v1",
        )
    }
}
