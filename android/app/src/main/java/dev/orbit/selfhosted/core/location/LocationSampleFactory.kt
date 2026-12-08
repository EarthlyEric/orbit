package dev.orbit.selfhosted.core.location

import java.time.Instant
import java.util.UUID

object LocationSampleFactory {
    const val MAX_ACCURACY_METERS = 10_000.0
    const val MAX_SPEED_METERS_PER_SECOND = 120.0
    const val TRUSTED_SPEED_ACCURACY_METERS_PER_SECOND = 5.0
    const val MAX_FUTURE_CLOCK_SKEW_MILLIS = 2 * 60 * 1000L
    const val MAX_QUEUE_SAMPLE_AGE_MILLIS = 15 * 60 * 1000L

    fun create(
        fix: LocationFix,
        deviceId: String,
        nowMillis: Long,
        batterySharingEnabled: Boolean,
        eventId: String = UUID.randomUUID().toString(),
    ): LocationSample? {
        if (fix.isMock) return null
        if (!isUuid(deviceId) || !isUuid(eventId)) return null
        if (!fix.latitude.isFinite() || fix.latitude !in -90.0..90.0) return null
        if (!fix.longitude.isFinite() || fix.longitude !in -180.0..180.0) return null
        if (!fix.accuracyMeters.isFinite() ||
            fix.accuracyMeters <= 0f ||
            fix.accuracyMeters > MAX_ACCURACY_METERS
        ) {
            return null
        }
        if (fix.recordedAtMillis <= 0L ||
            fix.recordedAtMillis > nowMillis + MAX_FUTURE_CLOCK_SKEW_MILLIS ||
            nowMillis - fix.recordedAtMillis > MAX_QUEUE_SAMPLE_AGE_MILLIS
        ) {
            return null
        }

        val speedPair = trustedSpeedPair(fix)
        val hasBattery = batterySharingEnabled
        return LocationSample(
            clientEventId = eventId.lowercase(),
            deviceId = deviceId.lowercase(),
            recordedAt = Instant.ofEpochMilli(fix.recordedAtMillis),
            latitude = fix.latitude,
            longitude = fix.longitude,
            accuracyMeters = fix.accuracyMeters.toDouble(),
            speedMetersPerSecond = speedPair?.first,
            speedAccuracyMetersPerSecond = speedPair?.second,
            batteryPercent = fix.batteryPercent.takeIf { hasBattery && it in 0..100 },
            isCharging = fix.isCharging.takeIf { hasBattery },
            enqueuedAtMillis = nowMillis,
        )
    }

    private fun trustedSpeedPair(fix: LocationFix): Pair<Double, Double>? {
        val speed = fix.speedMetersPerSecond ?: return null
        val speedAccuracy = fix.speedAccuracyMetersPerSecond ?: return null
        if (!speed.isFinite() || !speedAccuracy.isFinite()) return null
        if (speed < 0f || speed > MAX_SPEED_METERS_PER_SECOND) return null
        if (speedAccuracy < 0f || speedAccuracy > TRUSTED_SPEED_ACCURACY_METERS_PER_SECOND) return null
        return speed.toDouble() to speedAccuracy.toDouble()
    }

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value.lowercase() }.getOrDefault(false)
}
