package dev.orbit.selfhosted.core.design

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import org.junit.Rule
import org.junit.Test

class OrbitComponentsTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun sharedControlsExposeDependencyReasonAndMinimumTouchTarget() {
        compose.setContent {
            OrbitTheme {
                Column {
                    OrbitSwitchRow(
                        headline = "可信目前地點",
                        checked = false,
                        onCheckedChange = {},
                        enabled = false,
                        disabledReason = "請先開啟最新位置分享",
                    )
                    OrbitButton(
                        text = "儲存",
                        onClick = {},
                    )
                }
            }
        }

        compose.onNodeWithText("請先開啟最新位置分享").assertIsDisplayed()
        compose.onNode(hasText("可信目前地點") and hasClickAction())
            .assertIsNotEnabled()
            .assertHeightIsAtLeast(OrbitSpacing.minTouchTarget)
        compose.onNode(hasText("儲存") and hasClickAction())
            .assertHeightIsAtLeast(OrbitSpacing.minTouchTarget)
    }
}
