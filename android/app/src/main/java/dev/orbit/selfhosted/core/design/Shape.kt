// Generated from design/mocha.tokens.json; do not edit.
package dev.orbit.selfhosted.core.design

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Shapes
import androidx.compose.ui.unit.dp

val OrbitShapes = Shapes(
    extraSmall = RoundedCornerShape(8.dp),
    small = RoundedCornerShape(8.dp),
    medium = RoundedCornerShape(12.dp),
    large = RoundedCornerShape(16.dp),
    extraLarge = RoundedCornerShape(24.dp),
)

val OrbitPillShape = RoundedCornerShape(9999.dp)

object OrbitSpacing {
    val unit = 4.dp
    val xs = 4.dp
    val sm = 8.dp
    val md = 12.dp
    val lg = 16.dp
    val xl = 24.dp
    val xxl = 32.dp
    val minTouchTarget = 48.dp
}

object OrbitInteraction {
    const val sosHoldDurationMillis = 1800L
    val sosCancelSlop = 24.dp
    const val notificationBadgeMax = 9
}

object OrbitMotion {
    const val durationShortMs = 100
    const val durationMediumMs = 200
    const val durationLongMs = 300
    const val durationReducedMs = 1
}
