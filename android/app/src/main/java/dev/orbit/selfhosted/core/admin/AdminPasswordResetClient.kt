package dev.orbit.selfhosted.core.admin

import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.device.DeviceHttpTransport
import dev.orbit.selfhosted.core.device.OkHttpDeviceTransport
import java.net.URI
import java.net.URLEncoder
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import org.json.JSONException
import org.json.JSONObject

/** One-time view of an administrator-issued reset code (ADR 0030 §3); kept only in memory. */
data class IssuedPasswordReset(
    val userId: String,
    val code: String,
    val expiresAt: Instant,
)

sealed interface AdminPasswordResetResult {
    data class Issued(val reset: IssuedPasswordReset) : AdminPasswordResetResult
    data object Revoked : AdminPasswordResetResult

    /** No outstanding code (already used, expired or replaced). */
    data object NotFound : AdminPasswordResetResult

    /** The target changed state (e.g. suspended) or the role rule denies it. */
    data object Conflict : AdminPasswordResetResult

    /** Capability missing or MFA older than 5 minutes: step up again. */
    data object Forbidden : AdminPasswordResetResult
    data object InvalidReason : AdminPasswordResetResult
    data object Failed : AdminPasswordResetResult
}

interface AdminPasswordResetClient {
    suspend fun issue(
        context: AuthServerContext,
        elevationToken: String,
        userId: String,
        reason: String,
    ): AdminPasswordResetResult

    suspend fun revoke(
        context: AuthServerContext,
        elevationToken: String,
        userId: String,
    ): AdminPasswordResetResult
}

/** Builds the `orbit://reset` link for a locally rendered QR (same rules as `orbit://invite`). */
fun orbitResetLink(serverBaseUrl: String, instanceId: String, code: String): String {
    fun encode(value: String) = URLEncoder.encode(value, Charsets.UTF_8.name())
    return "orbit://reset?server=${encode(serverBaseUrl)}&instance_id=${encode(instanceId)}&code=${encode(code)}"
}

class HttpAdminPasswordResetClient(
    private val transport: DeviceHttpTransport = OkHttpDeviceTransport(),
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : AdminPasswordResetClient {
    override suspend fun issue(
        context: AuthServerContext,
        elevationToken: String,
        userId: String,
        reason: String,
    ): AdminPasswordResetResult {
        val trimmed = reason.trim()
        if (trimmed.codePointCount(0, trimmed.length) !in 5..250 || trimmed.any { it.isISOControl() }) {
            return AdminPasswordResetResult.InvalidReason
        }
        val body = JSONObject().put("reason", trimmed).toString().toByteArray(Charsets.UTF_8)
        val response = send(context, elevationToken, userId, "POST", body) ?: return AdminPasswordResetResult.Failed
        return when (response.first) {
            201 -> parseIssued(userId, response.second) ?: AdminPasswordResetResult.Failed
            else -> mapError(response.first)
        }
    }

    override suspend fun revoke(
        context: AuthServerContext,
        elevationToken: String,
        userId: String,
    ): AdminPasswordResetResult {
        val response = send(context, elevationToken, userId, "DELETE", null) ?: return AdminPasswordResetResult.Failed
        return when (response.first) {
            204 -> AdminPasswordResetResult.Revoked
            else -> mapError(response.first)
        }
    }

    private fun mapError(status: Int): AdminPasswordResetResult = when (status) {
        400 -> AdminPasswordResetResult.InvalidReason
        401 -> throw AuthElevationRejectedException()
        403 -> AdminPasswordResetResult.Forbidden
        404 -> AdminPasswordResetResult.NotFound
        409 -> AdminPasswordResetResult.Conflict
        else -> AdminPasswordResetResult.Failed
    }

    private suspend fun send(
        context: AuthServerContext,
        elevationToken: String,
        userId: String,
        method: String,
        body: ByteArray?,
    ): Pair<Int, ByteArray>? {
        if (!OPAQUE_TOKEN.matches(elevationToken)) throw AuthElevationRejectedException()
        if (!CANONICAL_UUID.matches(userId)) return null
        val url = buildUrl(context, userId) ?: return null
        val callerContext = currentCoroutineContext()
        return withContext(ioDispatcher) {
            val headers = buildMap {
                put("Accept", "application/json")
                put("Authorization", "Bearer $elevationToken")
                put("Cache-Control", "no-store")
                if (body != null) put("Content-Type", "application/json")
            }
            val response = runCatching {
                transport.execute(
                    contextKey = contextKey(context),
                    url = url,
                    method = method,
                    headers = headers,
                    body = body,
                    maxResponseBytes = MAX_RESPONSE_BYTES,
                    shouldCancel = { !callerContext.isActive },
                )
            }.getOrNull() ?: return@withContext null
            // A code must never sit in an HTTP cache.
            if (response.statusCode == 201 && !hasNoStore(response.cacheControl)) return@withContext null
            response.statusCode to response.body
        }
    }

    private fun parseIssued(userId: String, body: ByteArray): AdminPasswordResetResult? {
        if (body.size > MAX_RESPONSE_BYTES) return null
        val payload = try {
            JSONObject(body.toString(Charsets.UTF_8))
        } catch (_: JSONException) {
            return null
        }
        if (payload.keys().asSequence().toSet() != RESPONSE_FIELDS) return null
        val code = payload.opt("code") as? String ?: return null
        if (!DISPLAY_CODE.matches(code)) return null
        val expiresAt = (payload.opt("expires_at") as? String)
            ?.let { runCatching { Instant.parse(it) }.getOrNull() }
            ?: return null
        return AdminPasswordResetResult.Issued(IssuedPasswordReset(userId, code, expiresAt))
    }

    private fun buildUrl(context: AuthServerContext, userId: String): URI? {
        val base = runCatching { URI(context.baseUrl) }.getOrNull() ?: return null
        val rawPath = base.rawPath.orEmpty()
        if (!base.scheme.equals("https", ignoreCase = true) ||
            base.host.isNullOrBlank() ||
            base.rawUserInfo != null ||
            base.rawQuery != null ||
            base.rawFragment != null ||
            context.apiBasePath != API_BASE_PATH ||
            !isUuid(context.instanceId) ||
            ENCODED_PATH_SEPARATOR.containsMatchIn(rawPath) ||
            ENCODED_DOT.containsMatchIn(rawPath) ||
            rawPath.split('/').any { it == "." || it == ".." }
        ) {
            return null
        }
        val prefix = rawPath.trimEnd('/')
        return runCatching {
            URI(
                "https",
                null,
                base.host.lowercase(),
                if (base.port == 443) -1 else base.port,
                "$prefix$API_BASE_PATH/admin/users/$userId/password-reset-codes",
                null,
                null,
            )
        }.getOrNull()
    }

    private fun hasNoStore(header: String?): Boolean =
        header.orEmpty().split(',').any { it.trim().equals("no-store", ignoreCase = true) }

    private fun contextKey(context: AuthServerContext) =
        "${context.instanceId}|${context.baseUrl}|${context.apiBasePath}|password-reset"

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val MAX_RESPONSE_BYTES = 4 * 1024
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val CANONICAL_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val DISPLAY_CODE = Regex("^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$")
        val RESPONSE_FIELDS = setOf("code", "expires_at")
        val ENCODED_PATH_SEPARATOR = Regex("%2f|%5c", RegexOption.IGNORE_CASE)
        val ENCODED_DOT = Regex("%2e", RegexOption.IGNORE_CASE)
    }
}
