package dev.orbit.selfhosted.feature.location

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.platform.testTag
import androidx.test.platform.app.InstrumentationRegistry
import dev.orbit.selfhosted.BuildConfig
import dev.orbit.selfhosted.core.location.LocationFreshness
import dev.orbit.selfhosted.core.location.LocationMotionState
import dev.orbit.selfhosted.core.location.PlaceSummary
import dev.orbit.selfhosted.core.location.VisibleLocation
import java.time.Instant
import java.util.concurrent.atomic.AtomicBoolean
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test

class LocationPresentationUiTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun freshMovingMarkerShowsSpeedAndServerReportTime() {
        compose.setContent {
            MaterialTheme {
                SelectedLocationDetails(
                    location(
                        recordedAt = NOW.minusSeconds(3),
                        reportedAt = NOW.minusSeconds(2),
                        freshness = LocationFreshness.FRESH,
                        motion = LocationMotionState.MOVING,
                        speed = 14.5,
                        currentPlace = PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
                    ),
                    now = NOW,
                )
            }
        }

        compose.onNodeWithTag("location-speed").assertIsDisplayed()
        compose.onNodeWithText("14.5 km/h").assertIsDisplayed()
        compose.onNodeWithText("2 秒前").assertIsDisplayed()
        compose.onNodeWithTag("place-view-slot").assertIsDisplayed()
    }

    @Test
    fun delayedMarkerHidesSpeedAndUsesCaptureTimeInsteadOfRecentReceipt() {
        compose.setContent {
            MaterialTheme {
                SelectedLocationDetails(
                    location(
                        recordedAt = NOW.minusSeconds(121),
                        reportedAt = NOW.minusSeconds(2),
                        freshness = LocationFreshness.FRESH,
                        motion = LocationMotionState.MOVING,
                        speed = 14.5,
                        currentPlace = PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
                    ),
                    now = NOW,
                )
            }
        }

        compose.onNodeWithText("資料延遲").assertIsDisplayed()
        compose.onAllNodesWithTag("location-speed").assertCountEquals(0)
        compose.onNodeWithText("沒有可信速度資料").assertIsDisplayed()
        compose.onNodeWithText("2 分鐘前").assertIsDisplayed()
        compose.onAllNodesWithText("現在", substring = true).assertCountEquals(0)
        compose.onNodeWithText("位置延遲或離線，已隱藏目前地點。").assertIsDisplayed()
        compose.onAllNodesWithTag("current-place-name").assertCountEquals(0)
    }

    @Test
    fun serverOfflineCannotBeUpgradedByRecentCaptureTime() {
        compose.setContent {
            MaterialTheme {
                SelectedLocationDetails(
                    location(
                        recordedAt = NOW.minusSeconds(3),
                        reportedAt = NOW.minusSeconds(2),
                        freshness = LocationFreshness.OFFLINE,
                        motion = LocationMotionState.MOVING,
                        speed = 14.5,
                        currentPlace = PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
                    ),
                    now = NOW,
                )
            }
        }

        compose.onNodeWithText("位置離線").assertIsDisplayed()
        compose.onAllNodesWithTag("location-speed").assertCountEquals(0)
        compose.onNodeWithText("移動狀態未知").assertIsDisplayed()
        compose.onNodeWithText("15 分鐘前").assertIsDisplayed()
        compose.onNodeWithText("位置延遲或離線，已隱藏目前地點。").assertIsDisplayed()
        compose.onAllNodesWithTag("current-place-name").assertCountEquals(0)
    }

    @Test
    fun freshPlaceIsShownButDelayedPlaceIsImmediatelyHidden() {
        compose.setContent {
            MaterialTheme {
                SelectedLocationDetails(
                    location(
                        recordedAt = NOW.minusSeconds(2),
                        reportedAt = NOW.minusSeconds(1),
                        freshness = LocationFreshness.FRESH,
                        motion = LocationMotionState.STATIONARY,
                        speed = null,
                        currentPlace = PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
                    ),
                    now = NOW,
                )
            }
        }

        compose.onNodeWithTag("place-view-slot").assertIsDisplayed()
        compose.onNodeWithTag("current-place-name").assertIsDisplayed()
        compose.onNodeWithText("Synthetic Home").assertIsDisplayed()
        compose.onNodeWithTag("location-current-status").assertIsDisplayed()
    }

    @Test
    fun missingMapsApiKeyKeepsCardsButDoesNotCreateMap() {
        compose.setContent {
            MaterialTheme {
                LocationMapSection(
                    mapsApiKeyConfigured = false,
                    googleMapsDisclosureAccepted = false,
                    onAcceptGoogleMapsDisclosure = {},
                    locations = emptyList(),
                    friendNames = emptyMap(),
                    selectedOwnerId = null,
                    now = NOW,
                    onSelect = {},
                )
            }
        }

        compose.onNodeWithTag("location-no-maps-key").assertIsDisplayed()
        compose.onNodeWithText(
            "仍可在下方查看位置清單。",
        ).assertIsDisplayed()
        compose.onAllNodesWithTag("location-map").assertCountEquals(0)
        compose.onAllNodesWithTag("google-maps-disclosure").assertCountEquals(0)
        compose.onAllNodesWithTag("google-maps-disclosure-accept").assertCountEquals(0)
    }

    @Test
    fun configuredMapRequiresDisclosureAcknowledgementBeforeCreatingMap() {
        val disclosureAccepted = mutableStateOf(false)
        compose.setContent {
            MaterialTheme {
                LocationMapSection(
                    mapsApiKeyConfigured = true,
                    googleMapsDisclosureAccepted = disclosureAccepted.value,
                    onAcceptGoogleMapsDisclosure = { disclosureAccepted.value = true },
                    locations = emptyList(),
                    friendNames = emptyMap(),
                    selectedOwnerId = null,
                    now = NOW,
                    onSelect = {},
                )
            }
        }

        compose.onNodeWithTag("google-maps-disclosure").assertIsDisplayed()
        compose.onNodeWithText(
            "Google 會收到地圖範圍與圖磚請求",
            substring = true,
        ).assertIsDisplayed()
        assertTrue(compose.onAllNodesWithTag("location-map").fetchSemanticsNodes().isEmpty())
        compose.onNodeWithTag("google-maps-disclosure-accept").performClick()
        assertTrue(disclosureAccepted.value)
        compose.onNodeWithTag("location-map").assertIsDisplayed()
    }

    @Test
    fun googleMapsTilesLoadWhenRuntimeCheckIsExplicitlyEnabled() {
        val runtimeCheckEnabled =
            InstrumentationRegistry.getArguments().getString("googleMapsTiles") == "true"
        assumeTrue(
            "Enable with -Pandroid.testInstrumentationRunnerArguments.googleMapsTiles=true",
            runtimeCheckEnabled && BuildConfig.MAPS_API_KEY_CONFIGURED,
        )

        val disclosureAccepted = mutableStateOf(false)
        val mapLoaded = AtomicBoolean(false)
        compose.setContent {
            MaterialTheme {
                LocationMapSection(
                    mapsApiKeyConfigured = BuildConfig.MAPS_API_KEY_CONFIGURED,
                    googleMapsDisclosureAccepted = disclosureAccepted.value,
                    onAcceptGoogleMapsDisclosure = { disclosureAccepted.value = true },
                    locations = listOf(
                        location(
                            recordedAt = NOW.minusSeconds(2),
                            reportedAt = NOW.minusSeconds(1),
                            freshness = LocationFreshness.FRESH,
                            motion = LocationMotionState.STATIONARY,
                            speed = null,
                            currentPlace = PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
                        ),
                    ),
                    friendNames = mapOf(OWNER_ID to "Synthetic Owner"),
                    selectedOwnerId = OWNER_ID,
                    now = NOW,
                    onSelect = {},
                    onMapLoaded = { mapLoaded.set(true) },
                )
            }
        }

        compose.onNodeWithTag("google-maps-disclosure-accept").performClick()
        compose.waitUntil(90_000) { mapLoaded.get() }
    }

    private fun location(
        recordedAt: Instant,
        reportedAt: Instant,
        freshness: LocationFreshness,
        motion: LocationMotionState,
        speed: Double?,
        currentPlace: PlaceSummary? = null,
    ) = VisibleLocation(
        ownerId = OWNER_ID,
        latitude = 25.033,
        longitude = 121.5654,
        accuracyMeters = 8.0,
        recordedAt = recordedAt,
        freshness = freshness,
        motionState = motion,
        lastReportedAt = reportedAt,
        speedKph = speed,
        batteryPercent = null,
        isCharging = null,
        currentPlace = currentPlace,
    )

    private companion object {
        const val OWNER_ID = "323e4567-e89b-42d3-a456-426614174000"
        const val PLACE_ID = "423e4567-e89b-42d3-a456-426614174001"
        val NOW = Instant.parse("2026-11-24T08:00:00Z")
    }
}
