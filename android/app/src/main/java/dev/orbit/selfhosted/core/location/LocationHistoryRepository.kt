package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

interface LocationHistoryDataSource {
    suspend fun preferences(context: AuthServerContext, expectedUserId: String): LocationHistoryPreferences

    suspend fun updatePreferences(
        context: AuthServerContext,
        expectedUserId: String,
        enabled: Boolean,
        retentionDays: Int,
    ): LocationHistoryPreferences

    suspend fun trips(
        context: AuthServerContext,
        expectedUserId: String,
        from: Instant,
        to: Instant,
        limit: Int,
        cursor: String?,
    ): LocationHistoryTripPage

    suspend fun route(
        context: AuthServerContext,
        expectedUserId: String,
        tripId: String,
        limit: Int,
        cursor: String?,
    ): LocationHistoryRoutePage

    suspend fun clear(context: AuthServerContext, expectedUserId: String)

    fun cancel(context: AuthServerContext)
}

class LocationHistoryRepository(
    private val authRepository: AuthRepository,
    private val remote: LocationHistoryRemote,
) : LocationHistoryDataSource {
    override suspend fun preferences(
        context: AuthServerContext,
        expectedUserId: String,
    ): LocationHistoryPreferences =
        withContext(Dispatchers.IO) {
            withAuthenticated(context, expectedUserId) { operation, token ->
                remote.historyPreferences(operation, token)
            }
        }

    override suspend fun updatePreferences(
        context: AuthServerContext,
        expectedUserId: String,
        enabled: Boolean,
        retentionDays: Int,
    ): LocationHistoryPreferences = withContext(Dispatchers.IO) {
        withAuthenticated(context, expectedUserId) { operation, token ->
            remote.updateHistoryPreferences(operation, token, enabled, retentionDays)
        }
    }

    override suspend fun trips(
        context: AuthServerContext,
        expectedUserId: String,
        from: Instant,
        to: Instant,
        limit: Int,
        cursor: String?,
    ): LocationHistoryTripPage = withContext(Dispatchers.IO) {
        withAuthenticated(context, expectedUserId) { operation, token ->
            remote.historyTrips(operation, token, from, to, limit, cursor)
        }
    }

    override suspend fun route(
        context: AuthServerContext,
        expectedUserId: String,
        tripId: String,
        limit: Int,
        cursor: String?,
    ): LocationHistoryRoutePage = withContext(Dispatchers.IO) {
        withAuthenticated(context, expectedUserId) { operation, token ->
            remote.historyRoute(operation, token, tripId, limit, cursor)
        }
    }

    override suspend fun clear(context: AuthServerContext, expectedUserId: String) = withContext(Dispatchers.IO) {
        withAuthenticated(context, expectedUserId) { operation, token ->
            remote.clearHistory(operation, token)
        }
    }

    override fun cancel(context: AuthServerContext) {
        remote.cancelHistory(context)
    }

    private suspend fun <T> withAuthenticated(
        context: AuthServerContext,
        expectedUserId: String,
        action: (LocationRemoteOperation, String) -> T,
    ): T {
        val operation = remote.beginHistoryOperation(context)
        return authRepository.withAuthenticatedAccess(context, expectedUserId) { _, token ->
            action(operation, token)
        }
    }
}
