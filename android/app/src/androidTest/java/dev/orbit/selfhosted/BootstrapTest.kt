package dev.orbit.selfhosted

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class BootstrapTest {
    @get:Rule
    val compose = createAndroidComposeRule<MainActivity>()

    @Test
    fun bootstrapNavigationWithoutSensitiveData() {
        waitForText("連接你的 Orbit 伺服器")
        captureOrbitUiIfRequested(compose, "orbit-server-home.png")
        compose.onNodeWithText("關於 Orbit").performClick()
        waitForText("關於與隱私")
        compose.onNodeWithContentDescription("返回").assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-about.png")
        compose.onNodeWithContentDescription("返回").performClick()
        waitForText("連接你的 Orbit 伺服器")
    }

    @Test
    fun loginRequiresAnExplicitlySelectedServer() {
        waitForText("連接你的 Orbit 伺服器")
        assertTrue(compose.onAllNodesWithText("電子郵件").fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodesWithText("密碼").fetchSemanticsNodes().isEmpty())
    }

    private fun waitForText(text: String) {
        compose.waitUntil(10_000) { compose.onAllNodesWithText(text).fetchSemanticsNodes().isNotEmpty() }
    }
}
