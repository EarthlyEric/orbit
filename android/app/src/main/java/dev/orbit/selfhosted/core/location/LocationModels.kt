package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.time.Instant

data class LocationFix(
    val recordedAtMillis: Long,
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Float,
    val speedMetersPerSecond: Float?,
    val speedAccuracyMetersPerSecond: Float?,
    val isMock: Boolean,
    val batteryPercent: Int? = null,
    val isCharging: Boolean? = null,
)

data class LocationSample(
    val clientEventId: String,
    val deviceId: String,
    val recordedAt: Instant,
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Double,
    val speedMetersPerSecond: Double?,
    val speedAccuracyMetersPerSecond: Double?,
    val batteryPercent: Int?,
    val isCharging: Boolean?,
    val enqueuedAtMillis: Long,
)

enum class LocationFreshness {
    FRESH,
    DELAYED,
    OFFLINE,
}

enum class LocationMotionState {
    MOVING,
    STATIONARY,
    UNKNOWN,
}

data class PlaceSummary(
    val id: String,
    val name: String,
    val iconKey: String,
)

data class VisibleLocation(
    val ownerId: String,
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Double,
    val recordedAt: Instant,
    val freshness: LocationFreshness,
    val motionState: LocationMotionState,
    val lastReportedAt: Instant,
    val speedKph: Double?,
    val batteryPercent: Int?,
    val isCharging: Boolean?,
    val currentPlace: PlaceSummary?,
)

data class LocationSnapshot(
    val ownLocation: VisibleLocation?,
    val friends: List<VisibleLocation>,
)

data class LocationHistoryPreferences(
    val enabled: Boolean,
    val retentionDays: Int,
    val maxRetentionDays: Int,
)

data class LocationHistoryTrip(
    val id: String,
    val startAt: Instant,
    val endAt: Instant,
    val estimatedDistanceMeters: Double,
    val sampleCount: Int,
    val gapCount: Int,
)

data class LocationHistoryTripPage(
    val items: List<LocationHistoryTrip>,
    val nextCursor: String?,
    val historyEnabled: Boolean,
)

data class LocationHistoryPoint(
    val recordedAt: Instant,
    val latitude: Double,
    val longitude: Double,
    val accuracyMeters: Double,
    val gapBefore: Boolean,
)

data class LocationHistoryRoutePage(
    val tripId: String,
    val points: List<LocationHistoryPoint>,
    val nextCursor: String?,
)

interface LocationSnapshotSource {
    suspend fun loadSnapshot(context: AuthServerContext, expectedUserId: String): LocationSnapshot
}

data class LocationIngestReceipt(
    val eventId: String,
    val receivedAt: Instant,
)

data class LocationQueueScope(
    val instanceId: String,
    val baseUrl: String,
    val userId: String,
    val deviceId: String,
) {
    fun canonicalValue(): String = listOf(instanceId, baseUrl, userId, deviceId).joinToString("\u0000")

    fun authContext(apiBasePath: String = "/api/v1") =
        AuthServerContext(instanceId = instanceId, baseUrl = baseUrl, apiBasePath = apiBasePath)
}

data class LocationRemoteOperation(
    val context: AuthServerContext,
    val requestGeneration: Long,
)

interface LocationRemote {
    fun beginOperation(context: AuthServerContext): LocationRemoteOperation
    fun cancel(context: AuthServerContext)

    fun ingest(
        operation: LocationRemoteOperation,
        accessToken: String,
        sample: LocationSample,
    ): LocationIngestReceipt

    fun ownLatest(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): VisibleLocation?

    fun friendsLatest(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): List<VisibleLocation>
}

interface LocationHistoryRemote {
    fun beginHistoryOperation(context: AuthServerContext): LocationRemoteOperation
    fun cancelHistory(context: AuthServerContext)
    fun historyPreferences(operation: LocationRemoteOperation, accessToken: String): LocationHistoryPreferences
    fun updateHistoryPreferences(
        operation: LocationRemoteOperation,
        accessToken: String,
        enabled: Boolean,
        retentionDays: Int,
    ): LocationHistoryPreferences
    fun historyTrips(
        operation: LocationRemoteOperation,
        accessToken: String,
        from: Instant,
        to: Instant,
        limit: Int,
        cursor: String?,
    ): LocationHistoryTripPage
    fun historyRoute(
        operation: LocationRemoteOperation,
        accessToken: String,
        tripId: String,
        limit: Int,
        cursor: String?,
    ): LocationHistoryRoutePage
    fun clearHistory(operation: LocationRemoteOperation, accessToken: String)
}

interface LocationQueueStore {
    fun read(scope: LocationQueueScope, nowMillis: Long): List<LocationSample>
    fun enqueue(scope: LocationQueueScope, sample: LocationSample, nowMillis: Long)
    fun remove(scope: LocationQueueScope, clientEventId: String, nowMillis: Long)
    fun clear(scope: LocationQueueScope)
}

class LocationSampleRejectedException : Exception()
class LocationQueueException : Exception()
class LocationTransientException(cause: Throwable? = null) : Exception(cause)
class LocationRequestRejectedException : Exception()
