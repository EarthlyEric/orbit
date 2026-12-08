package dev.orbit.selfhosted.feature.location

import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sin
import kotlin.math.sqrt

internal data class AcceptedLocationPoint(
    val latitude: Double,
    val longitude: Double,
    val acceptedAtMillis: Long,
)

internal object LocationUpdatePolicy {
    const val FOREGROUND_INTERVAL_MILLIS = 5_000L
    const val BACKGROUND_INTERVAL_MILLIS = 30_000L
    const val BACKGROUND_MINIMUM_DISTANCE_METERS = 25f
    const val STATIONARY_UPLOAD_INTERVAL_MILLIS = 5 * 60 * 1_000L

    fun shouldUpload(
        foreground: Boolean,
        latitude: Double,
        longitude: Double,
        nowMillis: Long,
        previous: AcceptedLocationPoint?,
    ): Boolean {
        if (foreground || previous == null) return true
        val distance = distanceMeters(
            previous.latitude,
            previous.longitude,
            latitude,
            longitude,
        )
        return distance >= BACKGROUND_MINIMUM_DISTANCE_METERS ||
            nowMillis - previous.acceptedAtMillis >= STATIONARY_UPLOAD_INTERVAL_MILLIS
    }

    private fun distanceMeters(
        firstLatitude: Double,
        firstLongitude: Double,
        secondLatitude: Double,
        secondLongitude: Double,
    ): Double {
        val earthRadiusMeters = 6_371_000.0
        val firstLat = Math.toRadians(firstLatitude)
        val secondLat = Math.toRadians(secondLatitude)
        val deltaLat = Math.toRadians(secondLatitude - firstLatitude)
        val deltaLon = Math.toRadians(secondLongitude - firstLongitude)
        val a = sin(deltaLat / 2) * sin(deltaLat / 2) +
            cos(firstLat) * cos(secondLat) *
            sin(deltaLon / 2) * sin(deltaLon / 2)
        return earthRadiusMeters * 2 * atan2(sqrt(a), sqrt(1 - a))
    }
}
