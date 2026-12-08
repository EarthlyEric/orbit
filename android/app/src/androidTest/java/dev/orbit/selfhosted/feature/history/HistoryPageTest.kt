package dev.orbit.selfhosted.feature.history

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.location.LocationHistoryDataSource
import dev.orbit.selfhosted.core.location.LocationHistoryPoint
import dev.orbit.selfhosted.core.location.LocationHistoryPreferences
import dev.orbit.selfhosted.core.location.LocationHistoryRoutePage
import dev.orbit.selfhosted.core.location.LocationHistoryTrip
import dev.orbit.selfhosted.core.location.LocationHistoryTripPage
import dev.orbit.selfhosted.captureOrbitUiIfRequested
import dev.orbit.selfhosted.OrbitScreenshotFrame
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class HistoryPageTest {
    private val server = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid/orbit",
        apiBasePath = "/api/v1",
    )
    private val profile = AuthenticatedProfile(
        id = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
        displayName = "Synthetic owner",
        role = "user",
    )

    @get:Rule
    val compose = createComposeRule()

    @Test
    fun historyIsOffByDefaultAndNeedsConfirmationBeforeOptIn() {
        val repository = FakeHistoryDataSource(enabled = false)
        compose.setContent {
            OrbitScreenshotFrame {
                HistoryPage(
                    server = server,
                    profile = profile,
                    repository = repository,
                    onSessionExpired = {},
                    onBack = {},
                )
            }
        }

        compose.waitForTag("history-enabled")
        captureOrbitUiIfRequested(compose, "orbit-history-off.png")
        compose.onNodeWithText("未記錄位置歷史").assertIsDisplayed()
        compose.onAllNodesWithTag("history-range-1").assertCountEquals(0)

        compose.onNodeWithTag("history-enabled").performClick()
        compose.onNodeWithTag("history-enable-confirm").assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-history-enable-confirm.png")
        assertEquals(0, repository.updateCalls)

        compose.onNodeWithTag("history-enable-confirm").performClick()
        compose.waitUntil(5_000) { repository.updateCalls == 1 && repository.preferences.enabled }
        compose.waitForTag("history-empty")
        compose.onNodeWithTag("history-range-1").assertIsDisplayed()
        compose.onNodeWithText("這段期間沒有行程").assertIsDisplayed()
        assertTrue(repository.lastEnabledValue)
    }

    @Test
    fun tripRouteShowsGapNoticeAndClearRequiresConfirmation() {
        val repository = FakeHistoryDataSource(enabled = true, trips = listOf(TRIP))
        compose.setContent {
            OrbitScreenshotFrame {
                HistoryPage(
                    server = server,
                    profile = profile,
                    repository = repository,
                    onSessionExpired = {},
                    onBack = {},
                )
            }
        }

        compose.waitForTag("history-trip-$TRIP_ID")
        compose.onNodeWithTag("history-trip-$TRIP_ID").performClick()
        compose.waitForTag("history-route-canvas")
        compose.onNodeWithText("中斷處表示沒有資料，不會推測路線。")
            .performScrollTo()
            .assertIsDisplayed()
        compose.onNodeWithTag("history-playback").performScrollTo().assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-history-route.png")

        compose.onNodeWithTag("history-menu").performClick()
        compose.onNodeWithTag("history-clear").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("刪除全部位置歷史？").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("刪除全部位置歷史？").assertIsDisplayed()
        assertEquals(0, repository.clearCalls)
        compose.onNodeWithTag("history-clear-confirm").performClick()

        compose.waitUntil(5_000) { repository.clearCalls == 1 }
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("已刪除全部位置歷史").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onAllNodesWithTag("history-trip-$TRIP_ID").assertCountEquals(0)
        assertTrue(repository.tripsRequested)
    }

    @Test
    fun authorizationDenialClearsTripAndRouteFromTheScreen() {
        val repository = FakeHistoryDataSource(enabled = true, trips = listOf(TRIP))
        repository.denyRoute = true
        compose.setContent {
            MaterialTheme {
                HistoryPage(
                    server = server,
                    profile = profile,
                    repository = repository,
                    onSessionExpired = {},
                    onBack = {},
                )
            }
        }

        compose.waitForTag("history-trip-$TRIP_ID")
        compose.onNodeWithTag("history-trip-$TRIP_ID").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("沒有權限查看這段歷史。").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onAllNodesWithTag("history-trip-$TRIP_ID").assertCountEquals(0)
        compose.onAllNodesWithTag("history-route-canvas").assertCountEquals(0)
        compose.onAllNodesWithText("25.033", substring = true).assertCountEquals(0)
        assertFalse(repository.routeReturned)
    }

    private fun androidx.compose.ui.test.junit4.ComposeContentTestRule.waitForTag(tag: String) {
        waitUntil(5_000) { onAllNodesWithTag(tag).fetchSemanticsNodes().size > 0 }
    }

    private class FakeHistoryDataSource(
        enabled: Boolean,
        trips: List<LocationHistoryTrip> = emptyList(),
    ) : LocationHistoryDataSource {
        var preferences = LocationHistoryPreferences(enabled, retentionDays = 30, maxRetentionDays = 90)
        private var tripItems = trips
        var updateCalls = 0
        var clearCalls = 0
        var lastEnabledValue = false
        var tripsRequested = false
        var denyRoute = false
        var routeReturned = false

        override suspend fun preferences(
            context: AuthServerContext,
            expectedUserId: String,
        ) = preferences

        override suspend fun updatePreferences(
            context: AuthServerContext,
            expectedUserId: String,
            enabled: Boolean,
            retentionDays: Int,
        ): LocationHistoryPreferences {
            updateCalls += 1
            lastEnabledValue = enabled
            preferences = preferences.copy(enabled = enabled, retentionDays = retentionDays)
            return preferences
        }

        override suspend fun trips(
            context: AuthServerContext,
            expectedUserId: String,
            from: Instant,
            to: Instant,
            limit: Int,
            cursor: String?,
        ): LocationHistoryTripPage {
            tripsRequested = true
            return LocationHistoryTripPage(
                items = tripItems,
                nextCursor = null,
                historyEnabled = preferences.enabled,
            )
        }

        override suspend fun route(
            context: AuthServerContext,
            expectedUserId: String,
            tripId: String,
            limit: Int,
            cursor: String?,
        ): LocationHistoryRoutePage {
            if (denyRoute) throw AuthForbiddenException()
            routeReturned = true
            return LocationHistoryRoutePage(
                tripId = tripId,
                points = listOf(
                    LocationHistoryPoint(
                        recordedAt = Instant.parse("2026-11-25T09:00:00Z"),
                        latitude = 25.033,
                        longitude = 121.5654,
                        accuracyMeters = 8.0,
                        gapBefore = false,
                    ),
                    LocationHistoryPoint(
                        recordedAt = Instant.parse("2026-11-25T09:05:00Z"),
                        latitude = 25.04,
                        longitude = 121.57,
                        accuracyMeters = 9.0,
                        gapBefore = true,
                    ),
                ),
                nextCursor = null,
            )
        }

        override suspend fun clear(context: AuthServerContext, expectedUserId: String) {
            clearCalls += 1
            tripItems = emptyList()
        }

        override fun cancel(context: AuthServerContext) = Unit
    }

    private companion object {
        const val TRIP_ID = "223e4567-e89b-42d3-a456-426614174000"
        val TRIP = LocationHistoryTrip(
            id = TRIP_ID,
            startAt = Instant.parse("2026-11-25T09:00:00Z"),
            endAt = Instant.parse("2026-11-25T09:05:00Z"),
            estimatedDistanceMeters = 900.0,
            sampleCount = 2,
            gapCount = 1,
        )
    }
}
