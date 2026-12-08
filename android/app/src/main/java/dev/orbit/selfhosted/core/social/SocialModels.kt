package dev.orbit.selfhosted.core.social

import dev.orbit.selfhosted.core.auth.AuthServerContext

data class Friendship(
    val id: String,
    val requesterId: String,
    val addresseeId: String,
    val status: String,
    val displayName: String,
)

data class SharingGrant(
    val ownerId: String,
    val viewerId: String,
    val status: String,
    val revision: Long,
    val canViewLatest: Boolean,
    val canViewBattery: Boolean,
    val canViewHistory: Boolean,
    val canReceiveGeofence: Boolean,
    val canViewPlace: Boolean,
    val viewerDisplayName: String,
    /** Set only while [status] is "paused" (ADR 0030 §5). */
    val pauseReason: String? = null,
)

/** The viewer's password was reset by an administrator; the owner decides whether to resume. */
const val PAUSE_REASON_VIEWER_RECOVERED_BY_ADMIN = "viewer_recovered_by_admin"

data class SharingGrantUpdate(
    val canViewLatest: Boolean,
    val canViewBattery: Boolean = false,
    val canViewHistory: Boolean = false,
    val canReceiveGeofence: Boolean = false,
    val canViewPlace: Boolean = false,
)

data class SocialRemoteOperation(
    val context: AuthServerContext,
    val requestGeneration: Long,
)

interface SocialRemote {
    fun beginOperation(context: AuthServerContext): SocialRemoteOperation
    fun cancel(context: AuthServerContext)

    fun listFriends(operation: SocialRemoteOperation, accessToken: String): List<Friendship>
    fun invite(operation: SocialRemoteOperation, accessToken: String, addresseeId: String): Friendship
    fun accept(operation: SocialRemoteOperation, accessToken: String, friendshipId: String): Friendship
    fun decline(operation: SocialRemoteOperation, accessToken: String, friendshipId: String): Friendship
    fun block(operation: SocialRemoteOperation, accessToken: String, friendshipId: String): Friendship
    fun remove(operation: SocialRemoteOperation, accessToken: String, friendshipId: String)
    fun listGrants(operation: SocialRemoteOperation, accessToken: String): List<SharingGrant>
    fun putGrant(
        operation: SocialRemoteOperation,
        accessToken: String,
        viewerId: String,
        update: SharingGrantUpdate,
    ): SharingGrant
    fun revokeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String)

    /** Resumes a grant paused by the viewer's administrator-assisted reset, keeping its scopes (ADR 0030 §5). */
    fun resumeGrant(operation: SocialRemoteOperation, accessToken: String, viewerId: String): SharingGrant =
        throw UnsupportedOperationException("resumeGrant")
}

class SocialConflictException : Exception()
class SocialNotFoundException : Exception()
