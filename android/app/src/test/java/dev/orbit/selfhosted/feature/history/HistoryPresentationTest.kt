package dev.orbit.selfhosted.feature.history

import dev.orbit.selfhosted.core.location.LocationHistoryPoint
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertNotNull
import org.junit.Test

class HistoryPresentationTest {
    @Test
    fun routeReplaySplitsAtGapsWithoutConnectingUnobservedSegments() {
        val points = listOf(
            point("2026-11-20T08:00:00Z", gapBefore = false),
            point("2026-11-20T08:00:30Z", gapBefore = false),
            point("2026-11-20T08:10:00Z", gapBefore = true),
            point("2026-11-20T08:10:30Z", gapBefore = false),
            point("2026-11-20T08:20:00Z", gapBefore = true),
        )

        val segments = splitHistoryRouteAtGaps(points)

        assertEquals(listOf(2, 2, 1), segments.map { it.size })
        assertEquals(listOf(points[0], points[1]), segments[0])
        assertEquals(listOf(points[2], points[3]), segments[1])
        assertEquals(listOf(points[4]), segments[2])
    }

    @Test
    fun dateFilterAllowsAtMostSevenCalendarDaysAndRejectsFutureOrOldDates() {
        val today = LocalDate.now(ZoneOffset.UTC)

        assertNotNull(parseHistoryRange(today.minusDays(6).toString(), today.toString()))
        assertNull(parseHistoryRange(today.minusDays(7).toString(), today.toString()))
        assertNull(parseHistoryRange(today.toString(), today.plusDays(1).toString()))
        assertNull(parseHistoryRange(today.minusDays(91).toString(), today.minusDays(91).toString()))
        assertNull(parseHistoryRange("not-a-date", today.toString()))
    }

    private fun point(recordedAt: String, gapBefore: Boolean) = LocationHistoryPoint(
        recordedAt = Instant.parse(recordedAt),
        latitude = 25.0,
        longitude = 121.5,
        accuracyMeters = 5.0,
        gapBefore = gapBefore,
    )
}
