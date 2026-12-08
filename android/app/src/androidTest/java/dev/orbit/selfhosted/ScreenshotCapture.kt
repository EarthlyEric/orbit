package dev.orbit.selfhosted

import android.os.ParcelFileDescriptor
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.ComposeContentTestRule
import androidx.test.platform.app.InstrumentationRegistry

@Composable
internal fun OrbitScreenshotFrame(content: @Composable () -> Unit) {
    dev.orbit.selfhosted.core.design.OrbitTheme {
        Surface(
            modifier = Modifier.fillMaxSize(),
            color = MaterialTheme.colorScheme.background,
        ) {
            content()
        }
    }
}

internal fun captureOrbitUiIfRequested(
    compose: ComposeContentTestRule,
    fileName: String,
) {
    if (InstrumentationRegistry.getArguments().getString("captureOrbitUi") != "true") return
    compose.waitForIdle()
    Thread.sleep(500)
    InstrumentationRegistry.getInstrumentation().uiAutomation
        .executeShellCommand("screencap -p /sdcard/$fileName")
        .use { descriptor: ParcelFileDescriptor ->
            ParcelFileDescriptor.AutoCloseInputStream(descriptor).readBytes()
        }
}
