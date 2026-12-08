package dev.orbit.selfhosted.core.social

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext

data class SocialSnapshot(
    val friendships: List<Friendship>,
    val grants: List<SharingGrant>,
)

class SocialRepository(
    private val authRepository: AuthRepository,
    private val remote: SocialRemote,
) {
    suspend fun load(context: AuthServerContext, userId: String): SocialSnapshot =
        authenticated(context, userId) { operation, token ->
            SocialSnapshot(
                friendships = remote.listFriends(operation, token),
                grants = remote.listGrants(operation, token),
            )
        }

    suspend fun invite(
        context: AuthServerContext,
        userId: String,
        addresseeId: String,
    ): Friendship = authenticated(context, userId) { operation, token ->
        remote.invite(operation, token, addresseeId)
    }

    suspend fun accept(
        context: AuthServerContext,
        userId: String,
        friendshipId: String,
    ): Friendship = authenticated(context, userId) { operation, token ->
        remote.accept(operation, token, friendshipId)
    }

    suspend fun decline(
        context: AuthServerContext,
        userId: String,
        friendshipId: String,
    ): Friendship = authenticated(context, userId) { operation, token ->
        remote.decline(operation, token, friendshipId)
    }

    suspend fun block(
        context: AuthServerContext,
        userId: String,
        friendshipId: String,
    ): Friendship = authenticated(context, userId) { operation, token ->
        remote.block(operation, token, friendshipId)
    }

    suspend fun remove(
        context: AuthServerContext,
        userId: String,
        friendshipId: String,
    ) {
        authenticated(context, userId) { operation, token ->
            remote.remove(operation, token, friendshipId)
        }
    }

    suspend fun setLatestSharing(
        context: AuthServerContext,
        ownerId: String,
        viewerId: String,
        enabled: Boolean,
        currentGrant: SharingGrant? = null,
    ): SharingGrant? = authenticated(context, ownerId) { operation, token ->
        if (enabled && currentGrant?.status == "paused") {
            // Resuming a paused grant (ADR 0030 §5) keeps the scopes the owner
            // had chosen before the pause.
            remote.resumeGrant(operation, token, viewerId)
        } else if (enabled) {
            val activeGrant = currentGrant?.takeIf { it.status == "active" || it.status == "paused" }
            remote.putGrant(
                operation,
                token,
                viewerId,
                SharingGrantUpdate(
                    canViewLatest = true,
                    canViewBattery = activeGrant?.canViewBattery == true,
                    canViewHistory = activeGrant?.canViewHistory == true,
                    canReceiveGeofence = activeGrant?.canReceiveGeofence == true,
                    canViewPlace = activeGrant?.canViewPlace == true,
                ),
            )
        } else {
            remote.revokeGrant(operation, token, viewerId)
            null
        }
    }

    suspend fun updateGrant(
        context: AuthServerContext,
        ownerId: String,
        viewerId: String,
        update: SharingGrantUpdate,
    ): SharingGrant = authenticated(context, ownerId) { operation, token ->
        remote.putGrant(operation, token, viewerId, update)
    }

    suspend fun resumeGrant(
        context: AuthServerContext,
        ownerId: String,
        viewerId: String,
    ): SharingGrant = authenticated(context, ownerId) { operation, token ->
        remote.resumeGrant(operation, token, viewerId)
    }

    fun cancel(context: AuthServerContext) {
        remote.cancel(context)
    }

    private suspend fun <T> authenticated(
        context: AuthServerContext,
        userId: String,
        action: (SocialRemoteOperation, String) -> T,
    ): T = authRepository.withAuthenticatedAccess(context, userId) { _, token ->
        action(remote.beginOperation(context), token)
    }
}
