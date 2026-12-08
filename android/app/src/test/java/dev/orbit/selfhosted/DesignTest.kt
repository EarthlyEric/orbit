package dev.orbit.selfhosted

import dev.orbit.selfhosted.core.design.OrbitColors
import dev.orbit.selfhosted.core.design.OrbitFixedColors
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStateLayers
import dev.orbit.selfhosted.core.design.OrbitTypography
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DesignTest {
    @Test
    fun generatedThemeUsesOpaqueDarkSurfaceAndAccessibleTargets() {
        assertEquals(1f, OrbitColors.background.alpha)
        assertTrue(OrbitColors.background.red < OrbitColors.onBackground.red)
        assertTrue(OrbitSpacing.minTouchTarget.value >= 48f)
        assertTrue(OrbitTypography.bodyLarge.lineHeight.value >= OrbitTypography.bodyLarge.fontSize.value * 1.5f)
    }

    @Test
    fun completeColorSchemeAndRuntimeLayersStayExplicit() {
        assertEquals(1f, OrbitColors.surfaceContainerLowest.alpha)
        assertEquals(1f, OrbitColors.surfaceContainerHighest.alpha)
        assertEquals(1f, OrbitColors.tertiary.alpha)
        assertEquals(1f, OrbitColors.inverseSurface.alpha)
        assertEquals(1f, OrbitColors.outlineVariant.alpha)
        assertEquals(1f, OrbitColors.errorContainer.alpha)
        assertEquals(1f, OrbitFixedColors.primaryFixed.alpha)
        assertEquals(1f, OrbitFixedColors.tertiaryFixedDim.alpha)
        assertEquals(0.72f, OrbitStateLayers.scrimAlpha)
        assertTrue(OrbitStateLayers.draggedAlpha <= 0.16f)
    }
}
