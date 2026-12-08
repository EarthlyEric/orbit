package dev.orbit.selfhosted.core.auth

import java.time.Instant
import org.json.JSONObject

data class AuthServerContext(
    val instanceId: String,
    val baseUrl: String,
    val apiBasePath: String,
)

data class AuthRemoteOperation(
    val context: AuthServerContext,
    val requestGeneration: Long = 0,
)

data class AuthScope(
    val instanceId: String,
    val canonicalBaseUrl: String,
    val userId: String,
    val deviceId: String,
)

data class AuthTokenPair(
    val accessToken: String,
    val refreshToken: String,
    val expiresInSeconds: Long,
)

data class StoredAuthSession(
    val accessToken: String,
    val refreshToken: String,
    val accessExpiresAtMillis: Long,
    val refreshExpiresAtMillis: Long,
)

data class AuthenticatedProfile(
    val id: String,
    val displayName: String,
    val role: String,
    val capabilities: List<String> = emptyList(),
    /** UI hint only; the server re-checks invitation authority on every request. */
    val canInviteUsers: Boolean = false,
    /** ADR 0030 account identifier; empty only when an older server omits it. */
    val username: String = "",
    /** False for accounts migrated from email until the user confirms once (PUT /me/username). */
    val usernameConfirmed: Boolean = true,
    /** Unused recovery codes (ADR 0030 §2); null when the server does not report it. */
    val recoveryCodesRemaining: Int? = null,
    /** End of the 24 h post-recovery cooldown (ADR 0030 §5); UI hint only. */
    val recoveryCooldownUntil: Instant? = null,
)

sealed interface RecoveryCodesResult {
    data class Issued(val codes: List<String>) : RecoveryCodesResult
    data object WrongPassword : RecoveryCodesResult
    data object RateLimited : RecoveryCodesResult
    data object SessionExpired : RecoveryCodesResult
    /** Blocked for 24 h after a password reset (ADR 0030 §5). */
    data object RecoveryCooldown : RecoveryCodesResult
    data object Failed : RecoveryCodesResult
}

sealed interface AccountRecoveryResult {
    data object Recovered : AccountRecoveryResult
    /** Every server-side failure looks the same (400 RECOVERY_FAILED). */
    data object Rejected : AccountRecoveryResult
    data object InvalidPassword : AccountRecoveryResult
    data object RateLimited : AccountRecoveryResult
    data object Offline : AccountRecoveryResult
}

private val RECOVERY_CODE_ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ".toSet()

/** Mirrors the server's normalization: case, '-', spaces, O→0, I/L→1; 16 Crockford characters. */
fun normalizeRecoveryCode(raw: String): String? {
    if (raw.length > 64) return null
    val normalized = buildString {
        for (char in raw.uppercase()) {
            when (char) {
                '-', ' ' -> Unit
                'O' -> append('0')
                'I', 'L' -> append('1')
                else -> if (char in RECOVERY_CODE_ALPHABET) append(char) else return null
            }
        }
    }
    return normalized.takeIf { it.length == 16 }
}

/** Which one-time code resets a forgotten password (ADR 0030 §2 and §3). */
enum class RecoveryMethod {
    /** One of the user's own ten recovery codes: `POST /auth/recover`. */
    RecoveryCode,

    /** A 30-minute code issued by an Owner/Admin: `POST /auth/password-reset`. */
    AdminCode,
}

/** A parsed `orbit://reset?server=…&instance_id=…&code=…` link (ADR 0030 §3). */
data class OrbitResetLink(
    val server: String,
    val instanceId: String,
    /** Normalized 16-character code. */
    val code: String,
)

private val RESET_LINK_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

/**
 * Parses an administrator reset link strictly: exactly the three fields, an
 * https server without credentials, query or fragment, a canonical instance
 * UUID and a well-formed code. Anything else is rejected (null).
 */
fun parseOrbitResetLink(raw: String?): OrbitResetLink? =
    parseOrbitCodeLink(raw, "reset")?.let { OrbitResetLink(it.server, it.instanceId, it.code) }

private fun parseOrbitCodeLink(raw: String?, host: String): OrbitResetLink? {
    if (raw.isNullOrBlank() || raw.length > 2048) return null
    val uri = runCatching { java.net.URI(raw.trim()) }.getOrNull() ?: return null
    if (uri.scheme != "orbit" || uri.host != host || !uri.path.isNullOrEmpty() || uri.rawFragment != null) {
        return null
    }
    val query = uri.rawQuery ?: return null
    val fields = mutableMapOf<String, String>()
    for (part in query.split('&')) {
        val separator = part.indexOf('=')
        if (separator <= 0) return null
        val name = part.substring(0, separator)
        val value = runCatching {
            java.net.URLDecoder.decode(part.substring(separator + 1), Charsets.UTF_8.name())
        }.getOrNull() ?: return null
        if (fields.put(name, value) != null) return null
    }
    if (fields.keys != setOf("server", "instance_id", "code")) return null
    val server = fields.getValue("server")
    val serverUri = runCatching { java.net.URI(server) }.getOrNull() ?: return null
    if (
        serverUri.scheme != "https" || serverUri.host.isNullOrBlank() || serverUri.rawUserInfo != null ||
        serverUri.rawQuery != null || serverUri.rawFragment != null
    ) {
        return null
    }
    val instanceId = fields.getValue("instance_id")
    if (!RESET_LINK_UUID.matches(instanceId)) return null
    val code = normalizeRecoveryCode(fields.getValue("code")) ?: return null
    return OrbitResetLink(server = server, instanceId = instanceId, code = code)
}

/** What the login page should do with an `orbit://reset` link it was handed. */
sealed interface PendingResetLink {
    /** Open the reset form for the selected server with this code filled in. */
    data class Code(val code: String) : PendingResetLink

    /** The link belongs to a server that is not saved on this device. */
    data object UnknownServer : PendingResetLink

    data object Invalid : PendingResetLink
}

/** A QR device link started on this (not yet signed-in) device (ADR 0030 §6). */
data class DeviceLinkStart(
    /** Display-form pairing code shown as the QR; harmless without [claimToken]. */
    val code: String,
    /** Never shown, logged or put in the QR: only this device may claim the session. */
    val claimToken: String,
    val expiresAtMillis: Long,
    val pollIntervalSeconds: Int,
) {
    override fun toString(): String = "DeviceLinkStart(expiresAtMillis=$expiresAtMillis)"
}

/** Result of one claim poll on the new device. */
sealed interface DeviceLinkClaimState {
    data object Pending : DeviceLinkClaimState
    data class SignedIn(val session: AuthSessionState) : DeviceLinkClaimState
    /** Expired, already claimed, or invalidated (approver logged out, password reset). */
    data object Failed : DeviceLinkClaimState
    data object Offline : DeviceLinkClaimState
}

/** Result of approving a pairing code on a signed-in device. */
sealed interface DeviceLinkApproveResult {
    /** [deviceName] is untrusted text typed on the new device. */
    data class Approved(val deviceName: String?) : DeviceLinkApproveResult
    /** Every server-side failure looks the same (400 DEVICE_LINK_FAILED). */
    data object Rejected : DeviceLinkApproveResult
    data object RateLimited : DeviceLinkApproveResult
    data object SessionExpired : DeviceLinkApproveResult
    /** Blocked for 24 h after a password reset (ADR 0030 §5). */
    data object RecoveryCooldown : DeviceLinkApproveResult
    data object Failed : DeviceLinkApproveResult
}

/** A parsed `orbit://device-link?server=…&instance_id=…&code=…` link (ADR 0030 §6). */
data class OrbitDeviceLink(
    val server: String,
    val instanceId: String,
    /** Normalized 16-character code. */
    val code: String,
)

/** Builds the QR content locally from the server the new device is talking to. */
fun buildOrbitDeviceLink(server: String, instanceId: String, code: String): String {
    val normalized = requireNotNull(normalizeRecoveryCode(code))
    require(RESET_LINK_UUID.matches(instanceId))
    val encodedServer = java.net.URLEncoder.encode(server, Charsets.UTF_8.name())
    return "orbit://device-link?server=$encodedServer&instance_id=$instanceId&code=$normalized"
}

/** Strict parser with the same rules as [parseOrbitResetLink]. */
fun parseOrbitDeviceLink(raw: String?): OrbitDeviceLink? =
    parseOrbitCodeLink(raw, "device-link")?.let { OrbitDeviceLink(it.server, it.instanceId, it.code) }

/** What the signed-in "我的" page should do with an `orbit://device-link` it was handed. */
sealed interface PendingDeviceLink {
    data class Code(val code: String) : PendingDeviceLink

    /** The link names another server than the selected one: never approve it here. */
    data object OtherServer : PendingDeviceLink

    data object Invalid : PendingDeviceLink
}

/** Server password policy: 12–128 characters. */
fun isValidNewPassword(password: String): Boolean =
    password.codePointCount(0, password.length) in 12..128

sealed interface UsernameChangeResult {
    data class Changed(val profile: AuthenticatedProfile) : UsernameChangeResult
    data object WrongPassword : UsernameChangeResult
    data object Unavailable : UsernameChangeResult
    data object TooSoon : UsernameChangeResult
    data object RateLimited : UsernameChangeResult
    data object SessionExpired : UsernameChangeResult
    /** Blocked for 24 h after a password reset (ADR 0030 §5). */
    data object RecoveryCooldown : UsernameChangeResult
    data object Failed : UsernameChangeResult
}

data class DeviceRegistrationRequest(
    val deviceId: String,
    val name: String,
    val appVersion: String,
)

data class RegisteredDevice(
    val id: String,
    val status: String,
)

data class AdminElevationToken(
    val token: String,
    val expiresAtMillis: Long,
)

data class AdminAccessInfo(
    val instanceId: String,
    val role: String,
    val capabilities: List<String>,
)

sealed interface AuthSessionState {
    data object SignedOut : AuthSessionState
    data object SessionExpired : AuthSessionState
    /** The session ended because the account's password was reset at [resetAt] (ADR 0030 §5). */
    data class PasswordReset(val resetAt: Instant) : AuthSessionState
    data object InvalidCredentials : AuthSessionState
    data object RateLimited : AuthSessionState
    data object RegistrationDenied : AuthSessionState
    data object RegistrationConflict : AuthSessionState
    data object Offline : AuthSessionState
    data object SecureStorageUnavailable : AuthSessionState
    /**
     * [recoveryCodes] is non-empty only right after registration: the codes are
     * shown once and must be saved before the app opens (ADR 0030 §2).
     */
    data class SignedIn(
        val profile: AuthenticatedProfile,
        val recoveryCodes: List<String> = emptyList(),
    ) : AuthSessionState
}

data class LogoutResult(
    val serverSessionRevoked: Boolean,
    val localSecretsCleared: Boolean,
)

private val USERNAME_PATTERN = Regex("^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$")
private val USERNAME_REPEATED_SEPARATOR = Regex("[._-]{2}")

/**
 * Mirrors the server's ADR 0030 username format after trimming and
 * lower-casing. The server stays authoritative: reserved names and names
 * retired by another account are only rejected there.
 */
fun isValidUsername(raw: String): Boolean {
    val username = raw.trim().lowercase()
    return USERNAME_PATTERN.matches(username) && !USERNAME_REPEATED_SEPARATOR.containsMatchIn(username)
}

interface AuthRemote {
    fun beginOperation(context: AuthServerContext): AuthRemoteOperation =
        AuthRemoteOperation(context)

    fun login(context: AuthServerContext, username: String, password: String): AuthTokenPair
    fun login(operation: AuthRemoteOperation, username: String, password: String): AuthTokenPair =
        login(operation.context, username, password)

    fun register(
        operation: AuthRemoteOperation,
        username: String,
        password: String,
        displayName: String,
        inviteCode: String,
    ): List<String> {
        throw AuthTransportException()
    }

    /** Returns ten new codes, shown once. */
    fun regenerateRecoveryCodes(
        operation: AuthRemoteOperation,
        accessToken: String,
        currentPassword: String,
    ): List<String> = throw AuthTransportException()

    /** Unauthenticated; 204 on success. */
    fun recover(
        operation: AuthRemoteOperation,
        username: String,
        recoveryCode: String,
        newPassword: String,
    ): Unit = throw AuthTransportException()

    /** Unauthenticated administrator-issued code (ADR 0030 §3); 204 on success. */
    fun resetWithAdminCode(
        operation: AuthRemoteOperation,
        username: String,
        code: String,
        newPassword: String,
    ): Unit = throw AuthTransportException()

    /** Unauthenticated (ADR 0030 §6). [deviceName] may be empty. */
    fun startDeviceLink(operation: AuthRemoteOperation, deviceName: String): DeviceLinkStart =
        throw AuthTransportException()

    /** Unauthenticated; null while the request is not approved (HTTP 202). */
    fun claimDeviceLink(operation: AuthRemoteOperation, claimToken: String): AuthTokenPair? =
        throw AuthTransportException()

    /** Returns the untrusted device name of the approved request, or null. */
    fun approveDeviceLink(operation: AuthRemoteOperation, accessToken: String, code: String): String? =
        throw AuthTransportException()

    fun currentUser(context: AuthServerContext, accessToken: String): AuthenticatedProfile
    fun currentUser(operation: AuthRemoteOperation, accessToken: String): AuthenticatedProfile =
        currentUser(operation.context, accessToken)

    fun refresh(context: AuthServerContext, refreshToken: String): AuthTokenPair
    fun refresh(operation: AuthRemoteOperation, refreshToken: String): AuthTokenPair =
        refresh(operation.context, refreshToken)

    fun logout(context: AuthServerContext, accessToken: String)
    fun logout(operation: AuthRemoteOperation, accessToken: String) =
        logout(operation.context, accessToken)

    fun changeUsername(
        operation: AuthRemoteOperation,
        accessToken: String,
        username: String,
        currentPassword: String,
    ): AuthenticatedProfile = throw AuthTransportException()

    fun registerDevice(
        operation: AuthRemoteOperation,
        accessToken: String,
        request: DeviceRegistrationRequest,
    ): RegisteredDevice = throw AuthTransportException()

    fun stepUpAdmin(
        operation: AuthRemoteOperation,
        accessToken: String,
        password: String,
        mfaCode: String,
    ): AdminElevationToken = throw AuthTransportException()

    fun adminAccess(
        operation: AuthRemoteOperation,
        elevationToken: String,
    ): AdminAccessInfo = throw AuthTransportException()

    fun cancel(context: AuthServerContext) = Unit
}

interface AuthTokenStore {
    fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String?
    fun read(scope: AuthScope): StoredAuthSession?
    fun save(scope: AuthScope, session: StoredAuthSession)
    fun activate(scope: AuthScope)
    fun clear(scope: AuthScope)
    fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String)
}

fun interface InstallationIdProvider {
    fun getOrCreate(): String
}

/**
 * HTTP 401. [passwordResetAt] is set when the server answered SESSION_REVOKED
 * with reason password_reset (ADR 0030 §5): the session ended because the
 * account's password was reset, so the app can tell the user.
 */
class AuthUnauthorizedException(val passwordResetAt: Instant? = null) : Exception()
class AuthDeviceRegistrationException(cause: Throwable? = null) : Exception(cause)
/**
 * HTTP 403. [code] is ACCOUNT_RECOVERY_COOLDOWN while the account is inside the
 * 24 h cooldown after a password reset; [retryAfterSeconds] then says how long.
 */
class AuthForbiddenException(val code: String? = null, val retryAfterSeconds: Long? = null) : Exception() {
    val isRecoveryCooldown: Boolean get() = code == ERROR_ACCOUNT_RECOVERY_COOLDOWN
}

const val ERROR_ACCOUNT_RECOVERY_COOLDOWN = "ACCOUNT_RECOVERY_COOLDOWN"
private const val ERROR_SESSION_REVOKED = "SESSION_REVOKED"
private const val SESSION_REVOKED_PASSWORD_RESET = "password_reset"
private val ORBIT_ERROR_CODE = Regex("^[A-Z_]{1,64}$")

/** Builds the 401 exception from a bounded error body; unknown shapes stay generic. */
fun unauthorizedFromErrorBody(body: ByteArray?): AuthUnauthorizedException {
    val error = errorObject(body) ?: return AuthUnauthorizedException()
    if (error.optString("code") != ERROR_SESSION_REVOKED ||
        error.optString("reason") != SESSION_REVOKED_PASSWORD_RESET
    ) {
        return AuthUnauthorizedException()
    }
    val revokedAt = runCatching { Instant.parse(error.optString("revoked_at")) }.getOrNull()
    return AuthUnauthorizedException(passwordResetAt = revokedAt)
}

/** Builds the 403 exception from a bounded error body. */
fun forbiddenFromErrorBody(body: ByteArray?): AuthForbiddenException {
    val error = errorObject(body) ?: return AuthForbiddenException()
    val code = error.optString("code").takeIf { ORBIT_ERROR_CODE.matches(it) }
    val retryAfter = error.optLong("retry_after", -1L).takeIf { code == ERROR_ACCOUNT_RECOVERY_COOLDOWN && it > 0 }
    return AuthForbiddenException(code, retryAfter)
}

private fun errorObject(body: ByteArray?): JSONObject? = body?.let {
    runCatching { JSONObject(it.toString(Charsets.UTF_8)).optJSONObject("error") }.getOrNull()
}
class AuthStepUpRejectedException(cause: Throwable? = null) : Exception(cause)
class AuthElevationRejectedException(cause: Throwable? = null) : Exception(cause)
class AuthRateLimitedException : Exception()
/** [code] is the server's stable error code (for example USERNAME_CHANGE_TOO_SOON) when present. */
class AuthConflictException(val code: String? = null) : Exception()
class AuthRedirectRejectedException : Exception()
class AuthTransportException : Exception()
/** HTTP 400 with the server's stable error code (for example RECOVERY_FAILED). */
class AuthBadRequestException(val code: String? = null) : Exception()
class AuthSecureStorageException(cause: Throwable? = null) : Exception(cause)
