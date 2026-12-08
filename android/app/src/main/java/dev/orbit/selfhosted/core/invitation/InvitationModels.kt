package dev.orbit.selfhosted.core.invitation

import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import java.net.URLEncoder
import java.time.Instant
import java.util.UUID
import org.json.JSONObject

/** Invitation metadata. The plaintext code is never listed again after creation. */
data class RegistrationInvitation(
    val id: String,
    val createdAtMillis: Long,
    val expiresAtMillis: Long,
    val useCount: Int,
    val revokedAtMillis: Long?,
    val consumedAtMillis: Long?,
) {
    fun status(nowMillis: Long): InvitationStatus = when {
        revokedAtMillis != null -> InvitationStatus.REVOKED
        consumedAtMillis != null || useCount >= 1 -> InvitationStatus.USED
        expiresAtMillis <= nowMillis -> InvitationStatus.EXPIRED
        else -> InvitationStatus.ACTIVE
    }
}

enum class InvitationStatus { ACTIVE, USED, REVOKED, EXPIRED }

data class CreatedRegistrationInvitation(
    val invitation: RegistrationInvitation,
    val code: String,
)

data class InvitationRemoteOperation(
    val context: AuthServerContext,
    val requestGeneration: Long,
)

interface InvitationRemote {
    fun beginOperation(context: AuthServerContext): InvitationRemoteOperation
    fun cancel(context: AuthServerContext)
    fun list(operation: InvitationRemoteOperation, accessToken: String): List<RegistrationInvitation>
    fun create(
        operation: InvitationRemoteOperation,
        accessToken: String,
        expiresInSeconds: Long,
    ): CreatedRegistrationInvitation
    fun revoke(operation: InvitationRemoteOperation, accessToken: String, invitationId: String)
}

/** The server is not in invite-only mode, so invitations cannot be created or are not needed. */
class InvitationNotInviteOnlyException : Exception()
class InvitationNotFoundException : Exception()

object InvitationLifetimes {
    const val ONE_DAY = 86_400L
    const val SEVEN_DAYS = 604_800L
    const val THIRTY_DAYS = 2_592_000L
    val ALLOWED = listOf(ONE_DAY, SEVEN_DAYS, THIRTY_DAYS)
}

private val LOWERCASE_UUID =
    Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
private val INVITE_CODE = Regex("^[A-Za-z0-9_-]{22}$")
private val METADATA_FIELDS =
    setOf("id", "creator_id", "created_at", "expires_at", "max_uses", "use_count", "revoked_at", "consumed_at")

internal fun parseRegistrationInvitation(json: JSONObject): RegistrationInvitation =
    parseInvitation(json, allowCode = false)

internal fun parseCreatedRegistrationInvitation(json: JSONObject): CreatedRegistrationInvitation {
    val invitation = parseInvitation(json, allowCode = true)
    val code = json.opt("code") as? String ?: throw AuthTransportException()
    if (!INVITE_CODE.matches(code)) throw AuthTransportException()
    return CreatedRegistrationInvitation(invitation, code)
}

private fun parseInvitation(json: JSONObject, allowCode: Boolean): RegistrationInvitation {
    val allowed = if (allowCode) METADATA_FIELDS + "code" else METADATA_FIELDS
    if (json.keys().asSequence().any { it !in allowed }) throw AuthTransportException()
    val id = json.opt("id") as? String ?: throw AuthTransportException()
    val creatorId = json.opt("creator_id") as? String ?: throw AuthTransportException()
    if (!LOWERCASE_UUID.matches(id) || !LOWERCASE_UUID.matches(creatorId)) throw AuthTransportException()
    if (json.opt("max_uses") != 1) throw AuthTransportException()
    val useCount = json.opt("use_count") as? Int ?: throw AuthTransportException()
    if (useCount !in 0..1) throw AuthTransportException()
    val createdAt = requiredInstant(json, "created_at")
    val expiresAt = requiredInstant(json, "expires_at")
    if (expiresAt <= createdAt) throw AuthTransportException()
    return RegistrationInvitation(
        id = id,
        createdAtMillis = createdAt,
        expiresAtMillis = expiresAt,
        useCount = useCount,
        revokedAtMillis = optionalInstant(json, "revoked_at"),
        consumedAtMillis = optionalInstant(json, "consumed_at"),
    )
}

private fun requiredInstant(json: JSONObject, field: String): Long {
    val raw = json.opt(field) as? String ?: throw AuthTransportException()
    return runCatching { Instant.parse(raw).toEpochMilli() }.getOrElse { throw AuthTransportException() }
}

private fun optionalInstant(json: JSONObject, field: String): Long? {
    if (!json.has(field) || json.isNull(field)) return null
    return requiredInstant(json, field)
}

/**
 * Builds the `orbit://invite` link that the server page parses back with `parseOrbitInviteQr`.
 * The link carries the one-time code, so it is only shown to the person who created it.
 */
fun orbitInviteLink(serverBaseUrl: String, instanceId: String, code: String): String {
    require(serverBaseUrl.startsWith("https://"))
    require(INVITE_CODE.matches(code))
    UUID.fromString(instanceId)
    require(LOWERCASE_UUID.matches(instanceId))
    return "orbit://invite?server=${encode(serverBaseUrl)}&instance_id=$instanceId&code=$code"
}

private fun encode(value: String): String = URLEncoder.encode(value, Charsets.UTF_8.name())
