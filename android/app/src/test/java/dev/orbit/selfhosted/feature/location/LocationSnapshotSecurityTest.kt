package dev.orbit.selfhosted.feature.location

import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.LocationSnapshot
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LocationSnapshotSecurityTest {
    @Test
    fun invalidationRejectsAnInFlightSnapshotCapturedBeforeRevocation() {
        val guard = SnapshotRevisionGuard()
        val requestRevision = guard.capture()

        guard.invalidate()

        assertFalse(guard.isCurrent(requestRevision))
        assertTrue(guard.isCurrent(guard.capture()))
    }

    @Test
    fun hidingCurrentPlacesKeepsLocationButRemovesPrivatePlaceFromEveryOwner() {
        val snapshot = LocationSnapshot(
            ownLocation = location(OWNER_ID, PLACE),
            friends = listOf(location(FRIEND_ID, PLACE)),
        )

        val hidden = snapshot.withoutCurrentPlaces()

        assertEquals(25.033, hidden.ownLocation!!.latitude, 0.001)
        assertNull(hidden.ownLocation?.currentPlace)
        assertEquals(25.033, hidden.friends.single().latitude, 0.001)
        assertNull(hidden.friends.single().currentPlace)
    }

    @Test
    fun removedOrRevokedOwnerIsImmediatelyRemovedFromCachedSnapshot() {
        val snapshot = LocationSnapshot(
            ownLocation = location(OWNER_ID, PLACE),
            friends = listOf(location(FRIEND_ID, PLACE)),
        )

        val hidden = snapshot.withoutOwnerLocation(FRIEND_ID)

        assertEquals(OWNER_ID, hidden.ownLocation?.ownerId)
        assertTrue(hidden.friends.isEmpty())
    }

    private fun location(ownerId: String, place: PlaceSummary) = VisibleLocation(
        ownerId = ownerId,
        latitude = 25.033,
        longitude = 121.5654,
        accuracyMeters = 8.0,
        recordedAt = NOW,
        freshness = LocationFreshness.FRESH,
        motionState = LocationMotionState.STATIONARY,
        lastReportedAt = NOW,
        speedKph = null,
        batteryPercent = null,
        isCharging = null,
        currentPlace = place,
    )

    private companion object {
        const val OWNER_ID = "323e4567-e89b-42d3-a456-426614174000"
        const val FRIEND_ID = "523e4567-e89b-42d3-a456-426614174002"
        val NOW = Instant.parse("2026-11-24T08:00:00Z")
        val PLACE = PlaceSummary(
            id = "423e4567-e89b-42d3-a456-426614174001",
            name = "Synthetic Home",
            iconKey = "home",
        )
    }
}
