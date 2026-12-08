package dev.orbit.selfhosted.core.invitation

import dev.orbit.selfhosted.core.auth.AuthConflictException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.util.Locale
import java.util.UUID
import java.util.concurrent.CancellationException
import org.json.JSONObject

/** Bearer client for `/registration-invitations`; the server re-checks who may invite on every call. */
class HttpInvitationRemote(
    private val connectionFactory: (URL) -> HttpURLConnection = { it.openConnection() as HttpURLConnection },
) : InvitationRemote {
    private val requestLock = Any()
    private val activeConnections = mutableMapOf<AuthServerContext, MutableSet<HttpURLConnection>>()
    private val requestGenerations = mutableMapOf<AuthServerContext, Long>()

    override fun beginOperation(context: AuthServerContext): InvitationRemoteOperation =
        synchronized(requestLock) {
            InvitationRemoteOperation(context, requestGenerations[context] ?: 0L)
        }

    override fun cancel(context: AuthServerContext) {
        val connections = synchronized(requestLock) {
            requestGenerations[context] = (requestGenerations[context] ?: 0L) + 1L
            activeConnections[context]?.toList().orEmpty()
        }
        connections.forEach { connection -> runCatching { connection.disconnect() } }
    }

    override fun list(
        operation: InvitationRemoteOperation,
        accessToken: String,
    ): List<RegistrationInvitation> {
        val response = request(operation, COLLECTION_PATH, "GET", accessToken)
        if (response.keys().asSequence().toSet() != setOf("items")) throw AuthTransportException()
        val items = response.optJSONArray("items") ?: throw AuthTransportException()
        return buildList {
            for (index in 0 until items.length()) {
                add(parseRegistrationInvitation(items.optJSONObject(index) ?: throw AuthTransportException()))
            }
        }
    }

    override fun create(
        operation: InvitationRemoteOperation,
        accessToken: String,
        expiresInSeconds: Long,
    ): CreatedRegistrationInvitation {
        require(expiresInSeconds in InvitationLifetimes.ALLOWED)
        return parseCreatedRegistrationInvitation(
            request(
                operation,
                COLLECTION_PATH,
                "POST",
                accessToken,
                JSONObject().put("expires_in_seconds", expiresInSeconds),
            ),
        )
    }

    override fun revoke(operation: InvitationRemoteOperation, accessToken: String, invitationId: String) {
        require(LOWERCASE_UUID.matches(invitationId))
        UUID.fromString(invitationId)
        request(operation, "$COLLECTION_PATH/$invitationId", "DELETE", accessToken, allowNoContent = true)
    }

    private fun request(
        operation: InvitationRemoteOperation,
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
            if ((requestGenerations[context] ?: 0L) != operation.requestGeneration) {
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
                connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            }
            val status = connection.responseCode
            ensureCurrent(operation, connection)
            if (status in 300..399) throw AuthRedirectRejectedException()
            requireNoStore(connection)
            when (status) {
                HttpURLConnection.HTTP_UNAUTHORIZED -> throw AuthUnauthorizedException()
                HttpURLConnection.HTTP_FORBIDDEN -> throw AuthForbiddenException()
                HttpURLConnection.HTTP_NOT_FOUND -> throw InvitationNotFoundException()
                HttpURLConnection.HTTP_CONFLICT -> throw conflictFrom(connection)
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
        } catch (error: AuthConflictException) {
            throw error
        } catch (error: InvitationNotFoundException) {
            throw error
        } catch (error: InvitationNotInviteOnlyException) {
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

    /** 409 means either "not invite-only" or "invitation no longer available"; only the code tells them apart. */
    private fun conflictFrom(connection: HttpURLConnection): Exception {
        val code = runCatching {
            val bytes = connection.errorStream?.use(::readBounded) ?: return@runCatching null
            JSONObject(bytes.toString(Charsets.UTF_8)).optJSONObject("error")?.optString("code")
        }.getOrNull()
        return if (code == NOT_INVITE_ONLY_CODE) InvitationNotInviteOnlyException() else AuthConflictException()
    }

    private fun requireNoStore(connection: HttpURLConnection) {
        val directives = connection.getHeaderField("Cache-Control")
            ?.split(",")
            ?.map { it.trim().lowercase(Locale.ROOT) }
            .orEmpty()
        if ("no-store" !in directives) throw AuthTransportException()
    }

    private fun ensureCurrent(operation: InvitationRemoteOperation, connection: HttpURLConnection? = null) {
        if (!isCurrent(operation)) {
            connection?.let { runCatching { it.disconnect() } }
            throw CancellationException("Server context changed")
        }
    }

    private fun isCurrent(operation: InvitationRemoteOperation): Boolean =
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
        require(endpointPath == COLLECTION_PATH || ITEM_PATH.matches(endpointPath))
        val base = URI(context.baseUrl)
        require(base.scheme.equals("https", ignoreCase = true))
        require(base.host != null && base.rawUserInfo == null)
        require(base.rawQuery == null && base.rawFragment == null)
        val rawPath = base.rawPath.orEmpty()
        require('\\' !in rawPath && !rawPath.contains("//") && !ENCODED_PATH_SEPARATOR.containsMatchIn(rawPath))
        require(rawPath.split('/').none { it == "." || it == ".." })
        require(!context.baseUrl.endsWith('/') || rawPath == "/")
        val prefix = rawPath.trimEnd('/')
        val rawAuthority = base.rawAuthority ?: error("missing authority")
        val full = URI.create("${base.scheme}://$rawAuthority$prefix${context.apiBasePath}$endpointPath")
        require(full.scheme.equals("https", ignoreCase = true))
        return full.toURL()
    }

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val COLLECTION_PATH = "/registration-invitations"
        const val NOT_INVITE_ONLY_CODE = "REGISTRATION_NOT_INVITE_ONLY"
        const val TIMEOUT_MILLIS = 8_000
        const val MAX_RESPONSE_BYTES = 64 * 1024
        const val HTTP_TOO_MANY_REQUESTS = 429
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val LOWERCASE_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val ITEM_PATH = Regex("^/registration-invitations/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val ENCODED_PATH_SEPARATOR = Regex("(?i)%2f|%5c|%2e")
    }
}
