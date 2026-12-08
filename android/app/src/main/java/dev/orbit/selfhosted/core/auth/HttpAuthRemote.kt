package dev.orbit.selfhosted.core.auth

import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.util.concurrent.CancellationException
import java.util.Locale
import java.time.Instant
import java.util.UUID
import org.json.JSONObject

class HttpAuthRemote(
    private val connectionFactory: (URL) -> HttpURLConnection = { it.openConnection() as HttpURLConnection },
) : AuthRemote {
    private val requestLock = Any()
    private val activeConnections = mutableMapOf<AuthServerContext, MutableSet<HttpURLConnection>>()
    private val requestGenerations = mutableMapOf<AuthServerContext, Long>()

    override fun beginOperation(context: AuthServerContext): AuthRemoteOperation =
        synchronized(requestLock) {
            AuthRemoteOperation(context, requestGenerations[context] ?: 0L)
        }

    override fun cancel(context: AuthServerContext) {
        val connections = synchronized(requestLock) {
            requestGenerations[context] = (requestGenerations[context] ?: 0L) + 1L
            activeConnections[context]?.toList().orEmpty()
        }
        connections.forEach { connection -> runCatching { connection.disconnect() } }
    }

    override fun login(
        context: AuthServerContext,
        username: String,
        password: String,
    ): AuthTokenPair = login(beginOperation(context), username, password)

    override fun login(
        operation: AuthRemoteOperation,
        username: String,
        password: String,
    ): AuthTokenPair {
        val response = this.request(
            operation = operation,
            path = "/auth/login",
            method = "POST",
            body = JSONObject().put("username", username).put("password", password),
        )
        return response.toTokenPair()
    }

    override fun register(
        operation: AuthRemoteOperation,
        username: String,
        password: String,
        displayName: String,
        inviteCode: String,
    ): List<String> {
        val response = request(
            operation = operation,
            path = "/auth/register",
            method = "POST",
            body = JSONObject()
                .put("username", username)
                .put("password", password)
                .put("display_name", displayName)
                .put("invite_code", inviteCode),
        )
        val id = response.optString("id")
        val role = response.optString("role")
        if (!UUID_PATTERN.matches(id) || role != "user") throw AuthTransportException()
        // Omitted when the server could not issue codes; the user regenerates them later.
        return if (response.has("recovery_codes")) response.recoveryCodes() else emptyList()
    }

    override fun regenerateRecoveryCodes(
        operation: AuthRemoteOperation,
        accessToken: String,
        currentPassword: String,
    ): List<String> {
        require(currentPassword.isNotEmpty())
        return request(
            operation = operation,
            path = "/me/recovery-codes",
            method = "POST",
            body = JSONObject().put("current_password", currentPassword),
            bearer = accessToken,
        ).recoveryCodes()
    }

    override fun recover(
        operation: AuthRemoteOperation,
        username: String,
        recoveryCode: String,
        newPassword: String,
    ) {
        request(
            operation = operation,
            path = "/auth/recover",
            method = "POST",
            body = JSONObject()
                .put("username", username)
                .put("recovery_code", recoveryCode)
                .put("new_password", newPassword),
            allowNoContent = true,
        )
    }

    override fun resetWithAdminCode(
        operation: AuthRemoteOperation,
        username: String,
        code: String,
        newPassword: String,
    ) {
        request(
            operation = operation,
            path = "/auth/password-reset",
            method = "POST",
            body = JSONObject()
                .put("username", username)
                .put("code", code)
                .put("new_password", newPassword),
            allowNoContent = true,
        )
    }

    override fun startDeviceLink(operation: AuthRemoteOperation, deviceName: String): DeviceLinkStart {
        val body = JSONObject()
        if (deviceName.isNotBlank()) body.put("device_name", deviceName.trim())
        val response = request(operation = operation, path = "/auth/device-links", method = "POST", body = body)
        val code = response.optString("code")
        val claimToken = response.optString("claim_token")
        val expiresAt = runCatching { java.time.Instant.parse(response.optString("expires_at")) }.getOrNull()
        val pollInterval = response.optInt("poll_interval_seconds", -1)
        if (!RECOVERY_CODE.matches(code) || !OPAQUE_TOKEN.matches(claimToken) || expiresAt == null ||
            pollInterval !in 1..MAX_POLL_INTERVAL_SECONDS
        ) {
            throw AuthTransportException()
        }
        return DeviceLinkStart(code, claimToken, expiresAt.toEpochMilli(), pollInterval)
    }

    override fun claimDeviceLink(operation: AuthRemoteOperation, claimToken: String): AuthTokenPair? {
        require(OPAQUE_TOKEN.matches(claimToken))
        val response = request(
            operation = operation,
            path = "/auth/device-links/claim",
            method = "POST",
            body = JSONObject().put("claim_token", claimToken),
        )
        if (response.optString("status") == "pending" && !response.has("access_token")) return null
        return response.toTokenPair()
    }

    override fun approveDeviceLink(operation: AuthRemoteOperation, accessToken: String, code: String): String? {
        val response = request(
            operation = operation,
            path = "/me/device-links/approve",
            method = "POST",
            body = JSONObject().put("code", code),
            bearer = accessToken,
        )
        if (!response.has("approved_at")) throw AuthTransportException()
        return if (response.isNull("device_name")) null else response.optString("device_name").take(MAX_DEVICE_NAME)
    }

    private fun JSONObject.recoveryCodes(): List<String> {
        val array = optJSONArray("recovery_codes") ?: throw AuthTransportException()
        val codes = buildList {
            for (index in 0 until array.length()) {
                val code = array.opt(index)
                if (code !is String || !RECOVERY_CODE.matches(code)) throw AuthTransportException()
                add(code)
            }
        }
        if (codes.size != RECOVERY_CODE_COUNT || codes.toSet().size != codes.size) throw AuthTransportException()
        return codes
    }

    override fun currentUser(context: AuthServerContext, accessToken: String): AuthenticatedProfile =
        currentUser(beginOperation(context), accessToken)

    override fun currentUser(
        operation: AuthRemoteOperation,
        accessToken: String,
    ): AuthenticatedProfile {
        val response = request(
            operation = operation,
            path = "/me",
            method = "GET",
            bearer = accessToken,
        )
        return response.toProfile()
    }

    override fun changeUsername(
        operation: AuthRemoteOperation,
        accessToken: String,
        username: String,
        currentPassword: String,
    ): AuthenticatedProfile {
        require(currentPassword.isNotEmpty())
        val response = request(
            operation = operation,
            path = "/me/username",
            method = "PUT",
            body = JSONObject().put("username", username).put("current_password", currentPassword),
            bearer = accessToken,
        )
        return response.toProfile()
    }

    private fun JSONObject.toProfile(): AuthenticatedProfile {
        val response = this
        val capabilitiesJson = response.optJSONArray("capabilities")
        if (response.has("capabilities") && capabilitiesJson == null) {
            throw AuthTransportException()
        }
        val capabilities = capabilitiesJson?.let { jsonArray ->
            buildList {
                for (index in 0 until jsonArray.length()) {
                    val capability = jsonArray.opt(index)
                    if (capability !is String) throw AuthTransportException()
                    add(capability)
                }
            }
        } ?: emptyList()
        val canInviteUsers = when (val raw = response.opt("can_invite_users")) {
            null -> false
            is Boolean -> raw
            else -> throw AuthTransportException()
        }
        val username = when (val raw = response.opt("username")) {
            null -> ""
            is String -> raw
            else -> throw AuthTransportException()
        }
        // Absent on servers before migration 018; treat as confirmed so nothing blocks.
        val usernameConfirmed = when (val raw = response.opt("username_confirmed")) {
            null -> true
            is Boolean -> raw
            else -> throw AuthTransportException()
        }
        val recoveryCodesRemaining = when (val raw = response.opt("recovery_codes_remaining")) {
            null -> null
            is Int -> raw.takeIf { it in 0..RECOVERY_CODE_COUNT } ?: throw AuthTransportException()
            else -> throw AuthTransportException()
        }
        val recoveryCooldownUntil = when (val raw = response.opt("recovery_cooldown_until")) {
            null -> null
            is String -> runCatching { Instant.parse(raw) }.getOrElse { throw AuthTransportException() }
            else -> throw AuthTransportException()
        }
        return AuthenticatedProfile(
            id = response.getString("id"),
            displayName = response.getString("display_name"),
            role = response.getString("role"),
            capabilities = capabilities,
            canInviteUsers = canInviteUsers,
            username = username,
            usernameConfirmed = usernameConfirmed,
            recoveryCodesRemaining = recoveryCodesRemaining,
            recoveryCooldownUntil = recoveryCooldownUntil,
        )
    }

    override fun refresh(context: AuthServerContext, refreshToken: String): AuthTokenPair =
        refresh(beginOperation(context), refreshToken)

    override fun refresh(
        operation: AuthRemoteOperation,
        refreshToken: String,
    ): AuthTokenPair {
        val response = request(
            operation = operation,
            path = "/auth/refresh",
            method = "POST",
            body = JSONObject().put("refresh_token", refreshToken),
        )
        return response.toTokenPair()
    }

    override fun logout(context: AuthServerContext, accessToken: String) =
        logout(beginOperation(context), accessToken)

    override fun logout(operation: AuthRemoteOperation, accessToken: String) {
        request(
            operation = operation,
            path = "/auth/logout",
            method = "POST",
            bearer = accessToken,
            allowNoContent = true,
        )
    }

    override fun registerDevice(
        operation: AuthRemoteOperation,
        accessToken: String,
        request: DeviceRegistrationRequest,
    ): RegisteredDevice {
        require(UUID_PATTERN.matches(request.deviceId))
        val response = this.request(
            operation = operation,
            path = "/devices",
            method = "POST",
            body = JSONObject()
                .put("device_id", request.deviceId)
                .put("name", request.name)
                .put("platform", "android")
                .put("app_version", request.appVersion),
            bearer = accessToken,
        )
        val registered = RegisteredDevice(
            id = response.getString("id"),
            status = response.getString("status"),
        )
        if (!UUID_PATTERN.matches(registered.id) ||
            registered.id != request.deviceId ||
            registered.status != "active"
        ) {
            throw AuthTransportException()
        }
        return registered
    }

    override fun stepUpAdmin(
        operation: AuthRemoteOperation,
        accessToken: String,
        password: String,
        mfaCode: String,
    ): AdminElevationToken {
        require(password.isNotEmpty())
        require(Regex("^[0-9]{6}$").matches(mfaCode))
        val response = request(
            operation = operation,
            path = "/admin/access/step-up",
            method = "POST",
            body = JSONObject().put("password", password).put("mfa_code", mfaCode),
            bearer = accessToken,
        )
        if (response.getString("token_type") != "Bearer") throw AuthTransportException()
        val token = response.getString("elevation_token")
        val expiresAt = runCatching {
            Instant.parse(response.getString("expires_at")).toEpochMilli()
        }.getOrElse { throw AuthTransportException() }
        val now = System.currentTimeMillis()
        if (!OPAQUE_TOKEN.matches(token) || expiresAt <= now || expiresAt > now + MAX_ELEVATION_TTL_MILLIS + CLOCK_SKEW_MILLIS) {
            throw AuthTransportException()
        }
        return AdminElevationToken(token = token, expiresAtMillis = expiresAt)
    }

    override fun adminAccess(
        operation: AuthRemoteOperation,
        elevationToken: String,
    ): AdminAccessInfo {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthUnauthorizedException()
        val response = request(
            operation = operation,
            path = "/admin/access/me",
            method = "GET",
            bearer = elevationToken,
        )
        val instanceId = response.getString("instance_id")
        val role = response.getString("role")
        if (runCatching { UUID.fromString(instanceId) }.isFailure || role !in ADMIN_ROLES) {
            throw AuthTransportException()
        }
        val capabilitiesJson = response.optJSONArray("capabilities")
            ?: throw AuthTransportException()
        val capabilities = buildList {
            for (index in 0 until capabilitiesJson.length()) {
                val capability = capabilitiesJson.opt(index)
                if (capability !is String) throw AuthTransportException()
                add(capability)
            }
        }
        return AdminAccessInfo(instanceId, role, capabilities)
    }

    private fun request(
        operation: AuthRemoteOperation,
        path: String,
        method: String,
        body: JSONObject? = null,
        bearer: String? = null,
        allowNoContent: Boolean = false,
    ): JSONObject {
        val context = operation.context
        ensureCurrent(operation)
        val connection = connectionFactory(buildUrl(context, path))
        val registered = synchronized(requestLock) {
            val currentGeneration = requestGenerations[context] ?: 0L
            if (currentGeneration != operation.requestGeneration) {
                false
            } else {
                activeConnections.getOrPut(context) { mutableSetOf() }.add(connection)
                true
            }
        }
        if (!registered) {
            runCatching { connection.disconnect() }
            throw CancellationException("Server context changed")
        }
        try {
            ensureCurrent(operation, connection)
            connection.requestMethod = method
            connection.instanceFollowRedirects = false
            connection.connectTimeout = TIMEOUT_MILLIS
            connection.readTimeout = TIMEOUT_MILLIS
            connection.useCaches = false
            connection.setRequestProperty("Accept", "application/json")
            connection.setRequestProperty("Cache-Control", "no-store")
            if (bearer != null) {
                connection.setRequestProperty("Authorization", "Bearer $bearer")
            }
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                connection.outputStream.use { output ->
                    output.write(body.toString().toByteArray(Charsets.UTF_8))
                }
            }

            val status = connection.responseCode
            ensureCurrent(operation, connection)
            if (status in 300..399) {
                throw AuthRedirectRejectedException()
            }
            requireNoStore(connection)
            if (status == HttpURLConnection.HTTP_BAD_REQUEST) {
                throw AuthBadRequestException(errorCode(connection))
            }
            if (status == HttpURLConnection.HTTP_UNAUTHORIZED) {
                throw unauthorizedFromErrorBody(errorBody(connection))
            }
            if (status == HttpURLConnection.HTTP_FORBIDDEN) {
                throw forbiddenFromErrorBody(errorBody(connection))
            }
            if (status == HttpURLConnection.HTTP_CONFLICT) {
                throw AuthConflictException(errorCode(connection))
            }
            if (status == HTTP_TOO_MANY_REQUESTS) {
                throw AuthRateLimitedException()
            }
            if (allowNoContent && status == HttpURLConnection.HTTP_NO_CONTENT) {
                return JSONObject()
            }
            if (status !in 200..299) {
                throw AuthTransportException()
            }
            val bytes = connection.inputStream.use(::readBounded)
            ensureCurrent(operation, connection)
            return JSONObject(bytes.toString(Charsets.UTF_8))
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthUnauthorizedException) {
            throw error
        } catch (error: AuthForbiddenException) {
            throw error
        } catch (error: AuthConflictException) {
            throw error
        } catch (error: AuthBadRequestException) {
            throw error
        } catch (error: AuthRateLimitedException) {
            throw error
        } catch (error: AuthRedirectRejectedException) {
            throw error
        } catch (error: AuthTransportException) {
            throw error
        } catch (error: Exception) {
            if (!isCurrent(operation)) {
                throw CancellationException("Server context changed").also { it.initCause(error) }
            }
            throw AuthTransportException()
        } finally {
            try {
                connection.disconnect()
            } finally {
                synchronized(requestLock) {
                    activeConnections[context]?.let { connections ->
                        connections.remove(connection)
                        if (connections.isEmpty()) activeConnections.remove(context)
                    }
                }
            }
        }
    }

    private fun ensureCurrent(
        operation: AuthRemoteOperation,
        connection: HttpURLConnection? = null,
    ) {
        if (!isCurrent(operation)) {
            connection?.let { runCatching { it.disconnect() } }
            throw CancellationException("Server context changed")
        }
    }

    private fun isCurrent(operation: AuthRemoteOperation): Boolean =
        synchronized(requestLock) {
            (requestGenerations[operation.context] ?: 0L) == operation.requestGeneration
        }

    private fun errorBody(connection: HttpURLConnection): ByteArray? = runCatching {
        connection.errorStream?.use(::readBounded)
    }.getOrNull()

    private fun errorCode(connection: HttpURLConnection): String? = runCatching {
        val bytes = connection.errorStream?.use(::readBounded) ?: return@runCatching null
        JSONObject(bytes.toString(Charsets.UTF_8)).optJSONObject("error")?.optString("code")
            ?.takeIf { ERROR_CODE.matches(it) }
    }.getOrNull()

    private fun requireNoStore(connection: HttpURLConnection) {
        val directives = connection.getHeaderField("Cache-Control")
            ?.split(",")
            ?.map { it.trim().lowercase(Locale.ROOT) }
            .orEmpty()
        if ("no-store" !in directives) {
            throw AuthTransportException()
        }
    }

    private fun JSONObject.toTokenPair(): AuthTokenPair = AuthTokenPair(
        accessToken = getString("access_token"),
        refreshToken = getString("refresh_token"),
        expiresInSeconds = getLong("expires_in"),
    )

    internal fun buildUrl(context: AuthServerContext, endpointPath: String): URL {
        UUID.fromString(context.instanceId)
        require(endpointPath in AUTH_ENDPOINTS)
        require(context.apiBasePath == API_BASE_PATH)
        val base = URI(context.baseUrl)
        require(base.scheme.equals("https", ignoreCase = true))
        require(base.host != null && base.rawUserInfo == null)
        require(base.rawQuery == null && base.rawFragment == null)
        require(base.rawPath.orEmpty().let(::safeBasePath))
        require(!context.baseUrl.endsWith('/') || base.rawPath == "/")

        val prefix = base.rawPath.orEmpty().trimEnd('/')
        val rawAuthority = base.rawAuthority ?: error("missing authority")
        val full = URI.create(
            "${base.scheme}://$rawAuthority$prefix${context.apiBasePath}$endpointPath",
        )
        require(full.scheme.equals("https", ignoreCase = true))
        return full.toURL()
    }

    private fun safeBasePath(path: String): Boolean {
        if ('\\' in path || path.contains("//") || ENCODED_PATH_SEPARATOR.containsMatchIn(path)) return false
        return path.split('/').none { it == "." || it == ".." }
    }

    private fun readBounded(input: InputStream): ByteArray {
        val output = ByteArrayOutputStream()
        val buffer = ByteArray(2_048)
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            if (output.size() + read > MAX_RESPONSE_BYTES) throw AuthTransportException()
            output.write(buffer, 0, read)
        }
        return output.toByteArray()
    }

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val TIMEOUT_MILLIS = 8_000
        const val MAX_RESPONSE_BYTES = 32 * 1024
        const val HTTP_TOO_MANY_REQUESTS = 429
        const val MAX_ELEVATION_TTL_MILLIS = 5 * 60 * 1_000L
        const val CLOCK_SKEW_MILLIS = 30 * 1_000L
        val ENCODED_PATH_SEPARATOR = Regex("(?i)%2f|%5c|%2e")
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val ERROR_CODE = Regex("^[A-Z_]{1,64}$")
        val RECOVERY_CODE = Regex("^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$")
        const val RECOVERY_CODE_COUNT = 10
        const val MAX_POLL_INTERVAL_SECONDS = 30
        const val MAX_DEVICE_NAME = 80
        val ADMIN_ROLES = setOf("owner", "admin")
        val UUID_PATTERN = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val AUTH_ENDPOINTS = setOf(
            "/auth/login",
            "/auth/register",
            "/auth/refresh",
            "/auth/logout",
            "/me",
            "/me/username",
            "/me/recovery-codes",
            "/auth/recover",
            "/auth/password-reset",
            "/auth/device-links",
            "/auth/device-links/claim",
            "/me/device-links/approve",
            "/devices",
            "/admin/access/step-up",
            "/admin/access/me",
        )
    }
}
