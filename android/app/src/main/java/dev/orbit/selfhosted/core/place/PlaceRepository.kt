package dev.orbit.selfhosted.core.place

import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.location.LocationRemoteOperation
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

data class OwnedPlace(
    val id: String,
    val name: String,
    val iconKey: String,
    val latitude: Double,
    val longitude: Double,
    val radiusMeters: Int,
    val priority: Int,
    val enabled: Boolean,
    val createdAt: Instant,
    val updatedAt: Instant,
)

data class PlaceInput(
    val name: String,
    val iconKey: String,
    val latitude: Double,
    val longitude: Double,
    val radiusMeters: Int,
    val priority: Int = 0,
    val enabled: Boolean = true,
)

data class PlaceUpdate(
    val name: String? = null,
    val iconKey: String? = null,
    val latitude: Double? = null,
    val longitude: Double? = null,
    val radiusMeters: Int? = null,
    val priority: Int? = null,
    val enabled: Boolean? = null,
)

data class GeofenceOption(val placeId: String)

data class GeofenceSubscription(
    val placeId: String,
    val alias: String,
    val enabled: Boolean,
    val updatedAt: Instant,
)

interface PlaceRemote {
    fun beginPlaceOperation(context: AuthServerContext): LocationRemoteOperation
    fun cancelPlace(context: AuthServerContext)
    fun listOwnedPlaces(operation: LocationRemoteOperation, accessToken: String): List<OwnedPlace>
    fun createPlace(operation: LocationRemoteOperation, accessToken: String, input: PlaceInput): OwnedPlace
    fun updatePlace(
        operation: LocationRemoteOperation,
        accessToken: String,
        placeId: String,
        update: PlaceUpdate,
    ): OwnedPlace
    fun deletePlace(operation: LocationRemoteOperation, accessToken: String, placeId: String)
    fun geofenceOptions(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
    ): List<GeofenceOption>
    fun geofenceSubscriptions(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
    ): List<GeofenceSubscription>
    fun setGeofenceSubscription(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
        placeId: String,
        alias: String,
        enabled: Boolean,
    ): GeofenceSubscription
    fun deleteGeofenceSubscription(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
        placeId: String,
    )
}

interface PlaceDataSource {
    suspend fun listOwned(context: AuthServerContext, userId: String): List<OwnedPlace>
    suspend fun create(context: AuthServerContext, userId: String, input: PlaceInput): OwnedPlace
    suspend fun update(
        context: AuthServerContext,
        userId: String,
        placeId: String,
        update: PlaceUpdate,
    ): OwnedPlace
    suspend fun delete(context: AuthServerContext, userId: String, placeId: String)
    suspend fun options(context: AuthServerContext, viewerId: String, ownerId: String): List<GeofenceOption>
    suspend fun subscriptions(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
    ): List<GeofenceSubscription>
    suspend fun setSubscription(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
        placeId: String,
        alias: String,
        enabled: Boolean,
    ): GeofenceSubscription
    suspend fun deleteSubscription(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
        placeId: String,
    )

    fun cancel(context: AuthServerContext)
}

class PlaceRepository(
    private val authRepository: AuthRepository,
    private val remote: PlaceRemote,
) : PlaceDataSource {
    override suspend fun listOwned(context: AuthServerContext, userId: String): List<OwnedPlace> =
        authenticated(context, userId) { operation, token -> remote.listOwnedPlaces(operation, token) }

    override suspend fun create(context: AuthServerContext, userId: String, input: PlaceInput): OwnedPlace =
        authenticated(context, userId) { operation, token -> remote.createPlace(operation, token, input) }

    override suspend fun update(
        context: AuthServerContext,
        userId: String,
        placeId: String,
        update: PlaceUpdate,
    ): OwnedPlace = authenticated(context, userId) { operation, token ->
        remote.updatePlace(operation, token, placeId, update)
    }

    override suspend fun delete(context: AuthServerContext, userId: String, placeId: String) {
        authenticated(context, userId) { operation, token -> remote.deletePlace(operation, token, placeId) }
    }

    override suspend fun options(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
    ): List<GeofenceOption> = authenticated(context, viewerId) { operation, token ->
        remote.geofenceOptions(operation, token, ownerId)
    }

    override suspend fun subscriptions(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
    ): List<GeofenceSubscription> = authenticated(context, viewerId) { operation, token ->
        remote.geofenceSubscriptions(operation, token, ownerId)
    }

    override suspend fun setSubscription(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
        placeId: String,
        alias: String,
        enabled: Boolean,
    ): GeofenceSubscription = authenticated(context, viewerId) { operation, token ->
        remote.setGeofenceSubscription(operation, token, ownerId, placeId, alias, enabled)
    }

    override suspend fun deleteSubscription(
        context: AuthServerContext,
        viewerId: String,
        ownerId: String,
        placeId: String,
    ) {
        authenticated(context, viewerId) { operation, token ->
            remote.deleteGeofenceSubscription(operation, token, ownerId, placeId)
        }
    }

    override fun cancel(context: AuthServerContext) = remote.cancelPlace(context)

    private suspend fun <T> authenticated(
        context: AuthServerContext,
        userId: String,
        action: (LocationRemoteOperation, String) -> T,
    ): T = withContext(Dispatchers.IO) {
        authRepository.withAuthenticatedAccess(context, userId) { _, token ->
            action(remote.beginPlaceOperation(context), token)
        }
    }
}
