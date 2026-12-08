package dev.orbit.selfhosted.core.invitation

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext

class InvitationRepository(
    private val authRepository: AuthRepository,
    private val remote: InvitationRemote,
) {
    suspend fun list(context: AuthServerContext, userId: String): List<RegistrationInvitation> =
        authenticated(context, userId) { operation, token -> remote.list(operation, token) }

    suspend fun create(
        context: AuthServerContext,
        userId: String,
        expiresInSeconds: Long,
    ): CreatedRegistrationInvitation = authenticated(context, userId) { operation, token ->
        remote.create(operation, token, expiresInSeconds)
    }

    suspend fun revoke(context: AuthServerContext, userId: String, invitationId: String) {
        authenticated(context, userId) { operation, token -> remote.revoke(operation, token, invitationId) }
    }

    fun cancel(context: AuthServerContext) {
        remote.cancel(context)
    }

    private suspend fun <T> authenticated(
        context: AuthServerContext,
        userId: String,
        action: (InvitationRemoteOperation, String) -> T,
    ): T = authRepository.withAuthenticatedAccess(context, userId) { _, token ->
        action(remote.beginOperation(context), token)
    }
}
