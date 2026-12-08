package dev.orbit.selfhosted.feature.location

import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class LocationPresentationTest {
    @Test
    fun freshMovingShowsOnlyTrustedSpeedAndServerLastReport() {
        val displayed = presentLocation(location(LocationFreshness.FRESH, LocationMotionState.MOVING, 14.5), NOW)

        assertEquals(LocationFreshness.FRESH, displayed.freshness)
        assertEquals(LocationMotionState.MOVING, displayed.motionState)
        assertEquals(14.5, displayed.speedKph!!, 0.001)
        assertEquals(RECEIVED_AT, displayed.lastRelevantTime)
    }

    @Test
    fun stationaryAndUnknownNeverShowSpeed() {
        val stationary = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.STATIONARY, 0.0),
            NOW,
        )
        val unknown = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.UNKNOWN, 12.0),
            NOW,
        )

        assertNull(stationary.speedKph)
        assertEquals(LocationMotionState.STATIONARY, stationary.motionState)
        assertNull(unknown.speedKph)
    }

    @Test
    fun staleAndOfflineDowngradeMotionAndUseCaptureTimeNotRecentReceipt() {
        val delayed = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.MOVING, 14.5),
            NOW.plusSeconds(121),
        )
        val offline = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.MOVING, 14.5),
            NOW.plusSeconds(901),
        )

        assertEquals(LocationFreshness.DELAYED, delayed.freshness)
        assertEquals(LocationMotionState.UNKNOWN, delayed.motionState)
        assertNull(delayed.speedKph)
        assertEquals(RECORDED_AT, delayed.lastRelevantTime)
        assertEquals(LocationFreshness.OFFLINE, offline.freshness)
        assertEquals(LocationMotionState.UNKNOWN, offline.motionState)
        assertNull(offline.speedKph)
        assertEquals(RECORDED_AT, offline.lastRelevantTime)
    }

    @Test
    fun serverStaleStateWithRecentTimestampCannotLookCurrent() {
        val offline = presentLocation(
            location(LocationFreshness.OFFLINE, LocationMotionState.MOVING, 14.5),
            NOW,
        )

        assertEquals(LocationFreshness.OFFLINE, offline.freshness)
        assertNull(offline.speedKph)
        assertEquals(NOW.minusSeconds(901), offline.lastRelevantTime)
    }

    @Test
    fun currentPlaceIsVisibleOnlyWhileEffectiveFreshnessIsFresh() {
        val fresh = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.STATIONARY, null, PLACE),
            NOW,
        )
        val delayed = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.STATIONARY, null, PLACE),
            NOW.plusSeconds(121),
        )
        val offline = presentLocation(
            location(LocationFreshness.FRESH, LocationMotionState.STATIONARY, null, PLACE),
            NOW.plusSeconds(901),
        )

        assertEquals(PLACE, fresh.currentPlace)
        assertNull(delayed.currentPlace)
        assertNull(offline.currentPlace)
    }

    private fun location(
        freshness: LocationFreshness,
        motion: LocationMotionState,
        speed: Double?,
        currentPlace: PlaceSummary? = null,
    ) = VisibleLocation(
        ownerId = OWNER_ID,
        latitude = 25.033,
        longitude = 121.5654,
        accuracyMeters = 8.0,
        recordedAt = RECORDED_AT,
        freshness = freshness,
        motionState = motion,
        lastReportedAt = RECEIVED_AT,
        speedKph = speed,
        batteryPercent = null,
        isCharging = null,
        currentPlace = currentPlace,
    )

    private companion object {
        const val OWNER_ID = "323e4567-e89b-42d3-a456-426614174000"
        val RECORDED_AT = Instant.parse("2026-11-24T00:00:00Z")
        val RECEIVED_AT = Instant.parse("2026-11-24T00:00:02Z")
        val NOW = Instant.parse("2026-11-24T00:00:05Z")
        val PLACE = PlaceSummary(
            id = "423e4567-e89b-42d3-a456-426614174001",
            name = "Synthetic Home",
            iconKey = "home",
        )
    }
}
