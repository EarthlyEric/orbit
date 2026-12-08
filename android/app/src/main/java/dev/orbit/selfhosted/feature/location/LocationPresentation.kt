package dev.orbit.selfhosted.feature.location

import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import java.time.Duration
import java.time.Instant

data class LocationPresentation(
    val freshness: LocationFreshness,
    val motionState: LocationMotionState,
    val speedKph: Double?,
    val lastRelevantTime: Instant,
    val currentPlace: PlaceSummary?,
)

fun presentLocation(location: VisibleLocation, now: Instant): LocationPresentation {
    val age = Duration.between(location.recordedAt, now).seconds.coerceAtLeast(0)
    val ageFreshness = when {
        age > OFFLINE_AFTER_SECONDS -> LocationFreshness.OFFLINE
        age > FRESH_AFTER_SECONDS -> LocationFreshness.DELAYED
        else -> LocationFreshness.FRESH
    }
    val freshness = when {
        location.freshness == LocationFreshness.OFFLINE || ageFreshness == LocationFreshness.OFFLINE ->
            LocationFreshness.OFFLINE
        location.freshness == LocationFreshness.DELAYED || ageFreshness == LocationFreshness.DELAYED ->
            LocationFreshness.DELAYED
        else -> LocationFreshness.FRESH
    }
    val motion = if (freshness == LocationFreshness.FRESH) {
        location.motionState
    } else {
        LocationMotionState.UNKNOWN
    }
    val speed = location.speedKph.takeIf {
        freshness == LocationFreshness.FRESH &&
            motion == LocationMotionState.MOVING &&
            it != null
    }
    return LocationPresentation(
        freshness = freshness,
        motionState = motion,
        speedKph = speed,
        currentPlace = location.currentPlace.takeIf { freshness == LocationFreshness.FRESH },
        // A queued stale sample can be received now but describe an old fix.
        // For stale UI, display capture time so it can never look current.
        lastRelevantTime = when (freshness) {
            LocationFreshness.FRESH -> location.lastReportedAt
            LocationFreshness.DELAYED -> minOf(
                location.recordedAt,
                now.minusSeconds(FRESH_AFTER_SECONDS + 1),
            )
            LocationFreshness.OFFLINE -> minOf(
                location.recordedAt,
                now.minusSeconds(OFFLINE_AFTER_SECONDS + 1),
            )
        },
    )
}

private const val FRESH_AFTER_SECONDS = 120L
private const val OFFLINE_AFTER_SECONDS = 15 * 60L
