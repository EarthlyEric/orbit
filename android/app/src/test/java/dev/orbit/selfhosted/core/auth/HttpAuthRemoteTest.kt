package dev.orbit.selfhosted.core.auth

import dev.orbit.selfhosted.core.FakeHttpConnection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertThrows
import org.junit.Test

class HttpAuthRemoteTest {
    private val remote = HttpAuthRemote()
    private val context = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid/orbit",
        apiBasePath = "/api/v1",
    )

    @Test
    fun preservesServerDeploymentPrefixBeforeApiPath() {
        val context = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit/team",
            apiBasePath = "/api/v1",
        )

        val url = remote.buildUrl(context, "/auth/login")

        assertEquals("https://orbit.example.invalid/orbit/team/api/v1/auth/login", url.toString())
    }

    @Test
    fun rejectsNonHttpsAndAmbiguousServerUrls() {
        val http = AuthServerContext(
            "c72afe01-00b0-4000-8000-000000000001",
            "http://orbit.example.invalid",
            "/api/v1",
        )
        val credentials = http.copy(baseUrl = "https://user:pass@orbit.example.invalid")
        val query = http.copy(baseUrl = "https://orbit.example.invalid/?token=secret")
        val traversal = http.copy(baseUrl = "https://orbit.example.invalid/../private")

        assertThrows(IllegalArgumentException::class.java) { remote.buildUrl(http, "/auth/login") }
        assertThrows(IllegalArgumentException::class.java) { remote.buildUrl(credentials, "/auth/login") }
        assertThrows(IllegalArgumentException::class.java) { remote.buildUrl(query, "/auth/login") }
        assertThrows(IllegalArgumentException::class.java) { remote.buildUrl(traversal, "/auth/login") }
    }

    @Test
    fun parsesInvitationHintFromProfileAndRejectsWrongType() {
        fun profileWith(extra: String) = HttpAuthRemote { url ->
            FakeHttpConnection(
                url,
                200,
                """{"id":"00000000-0000-4000-8000-000000000011","display_name":"Synthetic User",""" +
                    """"status":"active","created_at":"2026-12-01T00:00:00Z","role":"user"$extra}""",
            )
        }
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"

        assertTrue(profileWith(""","can_invite_users":true""").currentUser(context, token).canInviteUsers)
        assertFalse(profileWith("").currentUser(context, token).canInviteUsers)
        assertThrows(AuthTransportException::class.java) {
            profileWith(""","can_invite_users":"yes"""").currentUser(context, token)
        }
    }

    @Test
    fun parsesUsernameConfirmationAndDefaultsToConfirmedWhenAbsent() {
        fun profileWith(extra: String) = HttpAuthRemote { url ->
            FakeHttpConnection(
                url,
                200,
                """{"id":"00000000-0000-4000-8000-000000000011","display_name":"Synthetic User",""" +
                    """"status":"active","created_at":"2026-12-01T00:00:00Z","role":"user"$extra}""",
            )
        }
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"

        val migrated = profileWith(""","username":"synthetic-user","username_confirmed":false""")
            .currentUser(context, token)
        assertEquals("synthetic-user", migrated.username)
        assertFalse(migrated.usernameConfirmed)
        assertTrue(profileWith("").currentUser(context, token).usernameConfirmed)
        assertThrows(AuthTransportException::class.java) {
            profileWith(""","username_confirmed":"no"""").currentUser(context, token)
        }
        assertThrows(AuthTransportException::class.java) {
            profileWith(""","username":7""").currentUser(context, token)
        }
    }

    @Test
    fun changeUsernameSendsPutWithPasswordAndKeepsConflictCode() {
        var sent: FakeHttpConnection? = null
        val ok = HttpAuthRemote { url ->
            FakeHttpConnection(
                url,
                200,
                """{"id":"00000000-0000-4000-8000-000000000011","display_name":"Synthetic User",""" +
                    """"status":"active","created_at":"2026-12-01T00:00:00Z","role":"user",""" +
                    """"username":"new-name","username_confirmed":true}""",
            ).also { sent = it }
        }
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"

        val profile = ok.changeUsername(ok.beginOperation(context), token, "new-name", "synthetic password")

        assertEquals("new-name", profile.username)
        assertTrue(profile.usernameConfirmed)
        val connection = requireNotNull(sent)
        assertEquals("PUT", connection.requestMethod)
        assertEquals("https://orbit.example.invalid/orbit/api/v1/me/username", connection.url.toString())
        assertEquals("Bearer $token", connection.sentHeaders["Authorization"])
        val body = org.json.JSONObject(connection.sentBody.toString(Charsets.UTF_8.name()))
        assertEquals("new-name", body.getString("username"))
        assertEquals("synthetic password", body.getString("current_password"))

        val tooSoon = HttpAuthRemote { url ->
            FakeHttpConnection(url, 409, """{"error":{"code":"USERNAME_CHANGE_TOO_SOON","message":"x"}}""")
        }
        val conflict = assertThrows(AuthConflictException::class.java) {
            tooSoon.changeUsername(tooSoon.beginOperation(context), token, "new-name", "synthetic password")
        }
        assertEquals("USERNAME_CHANGE_TOO_SOON", conflict.code)

        val wrongPassword = HttpAuthRemote { url ->
            FakeHttpConnection(url, 403, """{"error":{"code":"FORBIDDEN","message":"x"}}""")
        }
        assertThrows(AuthForbiddenException::class.java) {
            wrongPassword.changeUsername(wrongPassword.beginOperation(context), token, "new-name", "bad")
        }
    }

    @Test
    fun recoveryEndpointsParseCodesAndKeepRecoveryFailedCode() {
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"
        val codes = List(10) { "ABCD-EFGH-JKMN-PQR$it" }
        val codesJson = codes.joinToString(",", "[", "]") { "\"$it\"" }
        var sent: FakeHttpConnection? = null
        val regenerate = HttpAuthRemote { url ->
            FakeHttpConnection(url, 201, """{"recovery_codes":$codesJson}""").also { sent = it }
        }
        assertEquals(codes, regenerate.regenerateRecoveryCodes(regenerate.beginOperation(context), token, "synthetic password"))
        assertEquals("https://orbit.example.invalid/orbit/api/v1/me/recovery-codes", sent!!.url.toString())
        assertEquals("POST", sent!!.requestMethod)

        val duplicate = HttpAuthRemote { url ->
            FakeHttpConnection(url, 201, """{"recovery_codes":${List(10) { "\"ABCD-EFGH-JKMN-PQRS\"" }}}""")
        }
        assertThrows(AuthTransportException::class.java) {
            duplicate.regenerateRecoveryCodes(duplicate.beginOperation(context), token, "synthetic password")
        }
        val malformed = HttpAuthRemote { url ->
            FakeHttpConnection(url, 201, """{"recovery_codes":["not-a-code"]}""")
        }
        assertThrows(AuthTransportException::class.java) {
            malformed.regenerateRecoveryCodes(malformed.beginOperation(context), token, "synthetic password")
        }

        var recoverRequest: FakeHttpConnection? = null
        val recovered = HttpAuthRemote { url -> FakeHttpConnection(url, 204).also { recoverRequest = it } }
        recovered.recover(recovered.beginOperation(context), "person", "ABCDEFGHJKMNPQRS", "a new synthetic password")
        val body = org.json.JSONObject(recoverRequest!!.sentBody.toString(Charsets.UTF_8.name()))
        assertEquals("ABCDEFGHJKMNPQRS", body.getString("recovery_code"))
        assertFalse(recoverRequest!!.sentHeaders.containsKey("Authorization"))

        val rejected = HttpAuthRemote { url ->
            FakeHttpConnection(url, 400, """{"error":{"code":"RECOVERY_FAILED","message":"x"}}""")
        }
        val error = assertThrows(AuthBadRequestException::class.java) {
            rejected.recover(rejected.beginOperation(context), "person", "ABCDEFGHJKMNPQRS", "a new synthetic password")
        }
        assertEquals("RECOVERY_FAILED", error.code)
    }

    @Test
    fun adminResetCodeUsesThePublicPasswordResetEndpoint() {
        var sent: FakeHttpConnection? = null
        val remote = HttpAuthRemote { url -> FakeHttpConnection(url, 204).also { sent = it } }
        remote.resetWithAdminCode(remote.beginOperation(context), "person", "ABCDEFGHJKMNPQRS", "a new synthetic password")
        assertEquals("https://orbit.example.invalid/orbit/api/v1/auth/password-reset", sent!!.url.toString())
        val body = org.json.JSONObject(sent!!.sentBody.toString(Charsets.UTF_8.name()))
        assertEquals(setOf("username", "code", "new_password"), body.keys().asSequence().toSet())
        assertEquals("ABCDEFGHJKMNPQRS", body.getString("code"))
        assertFalse(sent!!.sentHeaders.containsKey("Authorization"))

        val rejected = HttpAuthRemote { url ->
            FakeHttpConnection(url, 400, """{"error":{"code":"RECOVERY_FAILED","message":"x"}}""")
        }
        val error = assertThrows(AuthBadRequestException::class.java) {
            rejected.resetWithAdminCode(rejected.beginOperation(context), "person", "ABCDEFGHJKMNPQRS", "a new synthetic password")
        }
        assertEquals("RECOVERY_FAILED", error.code)
    }

    @Test
    fun deviceLinkEndpointsKeepTheClaimTokenOffTheBearerAndParsePending() {
        val claim = "ClaimTokenClaimTokenClaimTokenClaimToken123"
        var started: FakeHttpConnection? = null
        val start = HttpAuthRemote { url ->
            FakeHttpConnection(
                url,
                201,
                """{"code":"ABCD-EFGH-JKMN-PQRS","claim_token":"$claim",""" +
                    """"expires_at":"2026-12-08T10:03:00Z","poll_interval_seconds":2}""",
            ).also { started = it }
        }
        val link = start.startDeviceLink(start.beginOperation(context), "Synthetic Phone")
        assertEquals("https://orbit.example.invalid/orbit/api/v1/auth/device-links", started!!.url.toString())
        assertFalse(started!!.sentHeaders.containsKey("Authorization"))
        assertEquals(claim, link.claimToken)
        assertEquals(2, link.pollIntervalSeconds)

        val malformed = HttpAuthRemote { url ->
            FakeHttpConnection(url, 201, """{"code":"bad","claim_token":"$claim","expires_at":"x","poll_interval_seconds":2}""")
        }
        assertThrows(AuthTransportException::class.java) {
            malformed.startDeviceLink(malformed.beginOperation(context), "")
        }

        var claimed: FakeHttpConnection? = null
        val pending = HttpAuthRemote { url ->
            FakeHttpConnection(url, 202, """{"status":"pending"}""").also { claimed = it }
        }
        assertEquals(null, pending.claimDeviceLink(pending.beginOperation(context), claim))
        assertFalse(claimed!!.sentHeaders.containsKey("Authorization"))
        val body = org.json.JSONObject(claimed!!.sentBody.toString(Charsets.UTF_8.name()))
        assertEquals(setOf("claim_token"), body.keys().asSequence().toSet())

        val failed = HttpAuthRemote { url ->
            FakeHttpConnection(url, 400, """{"error":{"code":"DEVICE_LINK_FAILED","message":"x"}}""")
        }
        val error = assertThrows(AuthBadRequestException::class.java) {
            failed.claimDeviceLink(failed.beginOperation(context), claim)
        }
        assertEquals("DEVICE_LINK_FAILED", error.code)

        var approved: FakeHttpConnection? = null
        val approve = HttpAuthRemote { url ->
            FakeHttpConnection(url, 200, """{"device_name":null,"approved_at":"2026-12-08T10:01:00Z"}""")
                .also { approved = it }
        }
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"
        assertEquals(null, approve.approveDeviceLink(approve.beginOperation(context), token, "ABCDEFGHJKMNPQRS"))
        assertEquals("https://orbit.example.invalid/orbit/api/v1/me/device-links/approve", approved!!.url.toString())
        assertEquals("Bearer $token", approved!!.sentHeaders["Authorization"])
    }

    @Test
    fun recoveryCodeNormalizationMatchesServer() {
        assertEquals("ABCDEFGHJKMNPQRS", normalizeRecoveryCode("abcd-efgh-jkmn-pqrs"))
        assertEquals("0000111111110000", normalizeRecoveryCode("oooo iiii llll 0000"))
        assertEquals(null, normalizeRecoveryCode("UUUU-UUUU-UUUU-UUUU"))
        assertEquals(null, normalizeRecoveryCode("ABCD-EFGH-JKMN-PQR"))
        assertTrue(isValidNewPassword("twelve chars"))
        assertFalse(isValidNewPassword("short"))
    }

    @Test
    fun sessionRevokedByPasswordResetCarriesTheResetTime() {
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"
        fun remoteWith(status: Int, body: String) = HttpAuthRemote { url -> FakeHttpConnection(url, status, body) }

        val revoked = assertThrows(AuthUnauthorizedException::class.java) {
            remoteWith(
                401,
                """{"error":{"code":"SESSION_REVOKED","message":"x","request_id":"r",""" +
                    """"reason":"password_reset","revoked_at":"2026-12-08T10:00:00Z"}}""",
            ).currentUser(context, token)
        }
        assertEquals(java.time.Instant.parse("2026-12-08T10:00:00Z"), revoked.passwordResetAt)

        val generic = assertThrows(AuthUnauthorizedException::class.java) {
            remoteWith(401, """{"error":{"code":"UNAUTHORIZED","message":"x","request_id":"r"}}""")
                .currentUser(context, token)
        }
        assertEquals(null, generic.passwordResetAt)
        val otherReason = assertThrows(AuthUnauthorizedException::class.java) {
            remoteWith(
                401,
                """{"error":{"code":"SESSION_REVOKED","reason":"other","revoked_at":"2026-12-08T10:00:00Z"}}""",
            ).currentUser(context, token)
        }
        assertEquals(null, otherReason.passwordResetAt)
    }

    @Test
    fun recoveryCooldownIsDistinguishedFromAWrongPassword() {
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"
        val cooldown = assertThrows(AuthForbiddenException::class.java) {
            HttpAuthRemote { url ->
                FakeHttpConnection(
                    url,
                    403,
                    """{"error":{"code":"ACCOUNT_RECOVERY_COOLDOWN","message":"x","request_id":"r","retry_after":120}}""",
                )
            }.changeUsername(remote.beginOperation(context), token, "synthetic-user", "synthetic password")
        }
        assertTrue(cooldown.isRecoveryCooldown)
        assertEquals(120L, cooldown.retryAfterSeconds)

        val wrongPassword = assertThrows(AuthForbiddenException::class.java) {
            HttpAuthRemote { url ->
                FakeHttpConnection(url, 403, """{"error":{"code":"FORBIDDEN","message":"x","request_id":"r"}}""")
            }.changeUsername(remote.beginOperation(context), token, "synthetic-user", "synthetic password")
        }
        assertFalse(wrongPassword.isRecoveryCooldown)
        assertEquals(null, wrongPassword.retryAfterSeconds)
    }

    @Test
    fun parsesRecoveryCooldownUntilFromProfile() {
        fun profileWith(extra: String) = HttpAuthRemote { url ->
            FakeHttpConnection(
                url,
                200,
                """{"id":"00000000-0000-4000-8000-000000000011","display_name":"Synthetic User",""" +
                    """"status":"active","created_at":"2026-12-01T00:00:00Z","role":"user"$extra}""",
            )
        }
        val token = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde"

        assertEquals(
            java.time.Instant.parse("2026-12-09T10:00:00Z"),
            profileWith(""","recovery_cooldown_until":"2026-12-09T10:00:00Z"""").currentUser(context, token)
                .recoveryCooldownUntil,
        )
        assertEquals(null, profileWith("").currentUser(context, token).recoveryCooldownUntil)
        assertThrows(AuthTransportException::class.java) {
            profileWith(""","recovery_cooldown_until":"tomorrow"""").currentUser(context, token)
        }
    }
}
