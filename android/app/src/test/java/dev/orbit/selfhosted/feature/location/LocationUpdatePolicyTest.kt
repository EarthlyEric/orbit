package dev.orbit.selfhosted.feature.location

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LocationUpdatePolicyTest {
    private val stationary = AcceptedLocationPoint(
        latitude = 25.0330,
        longitude = 121.5654,
        acceptedAtMillis = 1_000L,
    )

    @Test
    fun foregroundUploadsEachProviderFix() {
        assertTrue(
            LocationUpdatePolicy.shouldUpload(
                foreground = true,
                latitude = stationary.latitude,
                longitude = stationary.longitude,
                nowMillis = 2_000L,
                previous = stationary,
            ),
        )
    }

    @Test
    fun backgroundSuppressesSmallStationaryChangesBeforeHeartbeat() {
        assertFalse(
            LocationUpdatePolicy.shouldUpload(
                foreground = false,
                latitude = stationary.latitude,
                longitude = stationary.longitude,
                nowMillis = stationary.acceptedAtMillis + 60_000L,
                previous = stationary,
            ),
        )
    }

    @Test
    fun backgroundUploadsAfterMovementThreshold() {
        assertTrue(
            LocationUpdatePolicy.shouldUpload(
                foreground = false,
                latitude = stationary.latitude + 0.0003,
                longitude = stationary.longitude,
                nowMillis = stationary.acceptedAtMillis + 60_000L,
                previous = stationary,
            ),
        )
    }

    @Test
    fun backgroundUploadsStationaryHeartbeat() {
        assertTrue(
            LocationUpdatePolicy.shouldUpload(
                foreground = false,
                latitude = stationary.latitude,
                longitude = stationary.longitude,
                nowMillis = stationary.acceptedAtMillis +
                    LocationUpdatePolicy.STATIONARY_UPLOAD_INTERVAL_MILLIS,
                previous = stationary,
            ),
        )
    }
}
