package dev.orbit.selfhosted.feature.location

import dev.orbit.selfhosted.core.location.LocationSnapshot

internal class SnapshotRevisionGuard {
    private var revision = 0L

    fun capture(): Long = revision

    fun invalidate() {
        revision += 1
    }

    fun isCurrent(capturedRevision: Long): Boolean = capturedRevision == revision
}

internal fun LocationSnapshot.withoutCurrentPlaces(): LocationSnapshot = copy(
    ownLocation = ownLocation?.copy(currentPlace = null),
    friends = friends.map { it.copy(currentPlace = null) },
)

internal fun LocationSnapshot.withoutOwnerLocation(ownerId: String): LocationSnapshot = copy(
    ownLocation = ownLocation?.takeUnless { it.ownerId == ownerId },
    friends = friends.filterNot { it.ownerId == ownerId },
)
