package dev.orbit.selfhosted.core.social

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.forbiddenFromErrorBody
import dev.orbit.selfhosted.core.auth.unauthorizedFromErrorBody
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.util.Locale
import java.util.UUID
import java.util.concurrent.CancellationException
import org.json.JSONArray
import org.json.JSONObject

class HttpSocialRemote(
    private val connectionFactory: (URL) -> HttpURLConnection = { it.openConnection() as HttpURLConnection },
) : SocialRemote {
    private val requestLock = Any()
    private val activeConnections = mutableMapOf<AuthServerContext, MutableSet<HttpURLConnection>>()
    private val requestGenerations = mutableMapOf<AuthServerContext, Long>()

    override fun beginOperation(context: AuthServerContext): SocialRemoteOperation =
        synchronized(requestLock) {
            SocialRemoteOperation(context, requestGenerations[context] ?: 0L)
        }

    override fun cancel(context: AuthServerContext) {
        val connections = synchronized(requestLock) {
            requestGenerations[context] = (requestGenerations[context] ?: 0L) + 1L
            activeConnections[context]?.toList().orEmpty()
        }
        connections.forEach { connection -> runCatching { connection.disconnect() } }
    }

    override fun listFriends(operation: SocialRemoteOperation, accessToken: String): List<Friendship> =
        parseItems(request(operation, "/friends", "GET", accessToken), ::parseFriendship)

    override fun invite(
        operation: SocialRemoteOperation,
        accessToken: String,
        addresseeId: String,
    ): Friendship {
        requireUuid(addresseeId)
        return parseFriendship(
            request(
                operation,
                "/friends/invitations",
                "POST",
                accessToken,
                JSONObject().put("addressee_id", addresseeId),
            ),
        )
    }

    override fun accept(
        operation: SocialRemoteOperation,
        accessToken: String,
        friendshipId: String,
    ): Friendship = parseFriendship(
        request(operation, "/friends/invitations/${pathId(friendshipId)}/accept", "POST", accessToken),
    )

    override fun decline(
        operation: SocialRemoteOperation,
        accessToken: String,
        friendshipId: String,
    ): Friendship = parseFriendship(
        request(operation, "/friends/invitations/${pathId(friendshipId)}/decline", "POST", accessToken),
    )

    override fun block(
        operation: SocialRemoteOperation,
        accessToken: String,
        friendshipId: String,
    ): Friendship = parseFriendship(
        request(operation, "/friends/${pathId(friendshipId)}/block", "POST", accessToken),
    )

    override fun remove(
        operation: SocialRemoteOperation,
        accessToken: String,
        friendshipId: String,
    ) {
        request(operation, "/friends/${pathId(friendshipId)}", "DELETE", accessToken, allowNoContent = true)
    }

    override fun listGrants(operation: SocialRemoteOperation, accessToken: String): List<SharingGrant> =
        parseItems(request(operation, "/sharing/grants", "GET", accessToken), ::parseGrant)

    override fun putGrant(
        operation: SocialRemoteOperation,
        accessToken: String,
        viewerId: String,
        update: SharingGrantUpdate,
    ): SharingGrant {
        requireUuid(viewerId)
        val body = JSONObject()
            .put("can_view_latest", update.canViewLatest)
            .put("can_view_battery", update.canViewBattery)
            .put("can_view_history", update.canViewHistory)
            .put("can_receive_geofence", update.canReceiveGeofence)
            .put("can_view_place", update.canViewPlace)
        return parseGrant(
            request(operation, "/sharing/grants/$viewerId", "PUT", accessToken, body),
        )
    }

    override fun resumeGrant(
        operation: SocialRemoteOperation,
        accessToken: String,
        viewerId: String,
    ): SharingGrant {
        requireUuid(viewerId)
        return parseGrant(request(operation, "/sharing/grants/$viewerId/resume", "POST", accessToken))
    }

    override fun revokeGrant(
        operation: SocialRemoteOperation,
        accessToken: String,
        viewerId: String,
    ) {
        requireUuid(viewerId)
        request(operation, "/sharing/grants/$viewerId", "DELETE", accessToken, allowNoContent = true)
    }

    private fun request(
        operation: SocialRemoteOperation,
        path: String,
        method: String,
        accessToken: String,
        body: JSONObject? = null,
        allowNoContent: Boolean = false,
    ): JSONObject {
        require(OPAQUE_TOKEN.matches(accessToken))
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
            connection.setRequestProperty("Authorization", "Bearer $accessToken")
            if (body != null) {
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                connection.outputStream.use { output ->
                    output.write(body.toString().toByteArray(Charsets.UTF_8))
                }
            }
            val status = connection.responseCode
            ensureCurrent(operation, connection)
            if (status in 300..399) throw AuthRedirectRejectedException()
            requireNoStore(connection)
            when (status) {
                HttpURLConnection.HTTP_UNAUTHORIZED ->
                    throw unauthorizedFromErrorBody(runCatching { connection.errorStream?.use(::readBounded) }.getOrNull())
                HttpURLConnection.HTTP_FORBIDDEN ->
                    throw forbiddenFromErrorBody(runCatching { connection.errorStream?.use(::readBounded) }.getOrNull())
                HttpURLConnection.HTTP_NOT_FOUND -> throw SocialNotFoundException()
                HttpURLConnection.HTTP_CONFLICT -> throw SocialConflictException()
                HTTP_TOO_MANY_REQUESTS -> throw AuthRateLimitedException()
            }
            if (allowNoContent && status == HttpURLConnection.HTTP_NO_CONTENT) return JSONObject()
            if (status !in 200..299) throw AuthTransportException()
            val bytes = connection.inputStream.use(::readBounded)
            ensureCurrent(operation, connection)
            return JSONObject(bytes.toString(Charsets.UTF_8))
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthUnauthorizedException) {
            throw error
        } catch (error: AuthForbiddenException) {
            throw error
        } catch (error: AuthRedirectRejectedException) {
            throw error
        } catch (error: AuthRateLimitedException) {
            throw error
        } catch (error: SocialNotFoundException) {
            throw error
        } catch (error: SocialConflictException) {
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

    private fun <T> parseItems(response: JSONObject, parse: (JSONObject) -> T): List<T> {
        val items = response.optJSONArray("items") ?: throw AuthTransportException()
        return buildList {
            for (index in 0 until items.length()) {
                add(parse(items.optJSONObject(index) ?: throw AuthTransportException()))
            }
        }
    }

    private fun parseFriendship(json: JSONObject): Friendship {
        val id = json.getString("id")
        val requesterId = json.getString("requester_id")
        val addresseeId = json.getString("addressee_id")
        val status = json.getString("status")
        requireResponseUuid(id)
        requireResponseUuid(requesterId)
        requireResponseUuid(addresseeId)
        if (requesterId == addresseeId || status !in FRIENDSHIP_STATUSES) throw AuthTransportException()
        return Friendship(
            id = id,
            requesterId = requesterId,
            addresseeId = addresseeId,
            status = status,
            displayName = json.optString("display_name", ""),
        )
    }

    private fun parseGrant(json: JSONObject): SharingGrant {
        val ownerId = json.getString("owner_id")
        val viewerId = json.getString("viewer_id")
        val status = json.getString("status")
        val revision = json.getLong("revision")
        requireResponseUuid(ownerId)
        requireResponseUuid(viewerId)
        if (ownerId == viewerId || status !in GRANT_STATUSES || revision < 0) throw AuthTransportException()
        val pauseReason = if (json.has("pause_reason") && !json.isNull("pause_reason")) {
            json.getString("pause_reason")
        } else {
            null
        }
        if ((status == "paused") != (pauseReason != null) ||
            (pauseReason != null && pauseReason !in PAUSE_REASONS)
        ) {
            throw AuthTransportException()
        }
        return SharingGrant(
            ownerId = ownerId,
            viewerId = viewerId,
            status = status,
            revision = revision,
            canViewLatest = json.getBoolean("can_view_latest"),
            canViewBattery = json.getBoolean("can_view_battery"),
            canViewHistory = json.getBoolean("can_view_history"),
            canReceiveGeofence = json.getBoolean("can_receive_geofence"),
            canViewPlace = json.getBoolean("can_view_place"),
            viewerDisplayName = json.optString("viewer_display_name", ""),
            pauseReason = pauseReason,
        )
    }

    private fun requireNoStore(connection: HttpURLConnection) {
        val directives = connection.getHeaderField("Cache-Control")
            ?.split(",")
            ?.map { it.trim().lowercase(Locale.ROOT) }
            .orEmpty()
        if ("no-store" !in directives) throw AuthTransportException()
    }

    private fun ensureCurrent(
        operation: SocialRemoteOperation,
        connection: HttpURLConnection? = null,
    ) {
        if (!isCurrent(operation)) {
            connection?.let { runCatching { it.disconnect() } }
            throw CancellationException("Server context changed")
        }
    }

    private fun isCurrent(operation: SocialRemoteOperation): Boolean =
        synchronized(requestLock) {
            (requestGenerations[operation.context] ?: 0L) == operation.requestGeneration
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

    internal fun buildUrl(context: AuthServerContext, endpointPath: String): URL {
        UUID.fromString(context.instanceId)
        require(context.apiBasePath == API_BASE_PATH)
        require(allowedPath(endpointPath))
        val base = URI(context.baseUrl)
        require(base.scheme.equals("https", ignoreCase = true))
        require(base.host != null && base.rawUserInfo == null)
        require(base.rawQuery == null && base.rawFragment == null)
        require(safeBasePath(base.rawPath.orEmpty()))
        require(!context.baseUrl.endsWith('/') || base.rawPath == "/")
        val prefix = base.rawPath.orEmpty().trimEnd('/')
        val rawAuthority = base.rawAuthority ?: error("missing authority")
        val full = URI.create("${base.scheme}://$rawAuthority$prefix${context.apiBasePath}$endpointPath")
        require(full.scheme.equals("https", ignoreCase = true))
        return full.toURL()
    }

    private fun allowedPath(path: String): Boolean {
        if (path in STATIC_PATHS) return true
        return FRIEND_ACTION_PATH.matches(path) || FRIEND_DELETE_PATH.matches(path) ||
            INVITATION_ACTION_PATH.matches(path) || GRANT_PATH.matches(path) ||
            GRANT_RESUME_PATH.matches(path)
    }

    private fun pathId(id: String): String {
        requireUuid(id)
        return id
    }

    private fun requireUuid(value: String) {
        require(LOWERCASE_UUID.matches(value))
        UUID.fromString(value)
    }

    private fun requireResponseUuid(value: String) {
        if (!LOWERCASE_UUID.matches(value) || runCatching { UUID.fromString(value) }.isFailure) {
            throw AuthTransportException()
        }
    }

    private fun safeBasePath(path: String): Boolean {
        if ('\\' in path || path.contains("//") || ENCODED_PATH_SEPARATOR.containsMatchIn(path)) return false
        return path.split('/').none { it == "." || it == ".." }
    }

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val TIMEOUT_MILLIS = 8_000
        const val MAX_RESPONSE_BYTES = 32 * 1024
        const val HTTP_TOO_MANY_REQUESTS = 429
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        const val UUID_PATH_PATTERN =
            "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
        val LOWERCASE_UUID = Regex("^$UUID_PATH_PATTERN$")
        val ENCODED_PATH_SEPARATOR = Regex("(?i)%2f|%5c|%2e")
        val FRIENDSHIP_STATUSES = setOf("pending", "accepted", "declined", "blocked", "removed")
        val GRANT_STATUSES = setOf("active", "paused", "revoked")
        val PAUSE_REASONS = setOf(PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN)
        val STATIC_PATHS = setOf("/friends", "/friends/invitations", "/sharing/grants")
        val FRIEND_ACTION_PATH = Regex("^/friends/$UUID_PATH_PATTERN/(?:block)$")
        val FRIEND_DELETE_PATH = Regex("^/friends/$UUID_PATH_PATTERN$")
        val INVITATION_ACTION_PATH = Regex("^/friends/invitations/$UUID_PATH_PATTERN/(?:accept|decline)$")
        val GRANT_PATH = Regex("^/sharing/grants/$UUID_PATH_PATTERN$")
        val GRANT_RESUME_PATH = Regex("^/sharing/grants/$UUID_PATH_PATTERN/resume$")
    }
}
