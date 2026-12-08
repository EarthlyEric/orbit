package dev.orbit.selfhosted.feature.admin

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.lifecycle.Lifecycle
import androidx.test.ext.junit.runners.AndroidJUnit4
import dev.orbit.selfhosted.core.admin.AdminAuditEvent
import dev.orbit.selfhosted.core.admin.AdminAuditReader
import dev.orbit.selfhosted.core.admin.AdminAuditSnapshot
import dev.orbit.selfhosted.core.admin.AdminDeviceSummary
import dev.orbit.selfhosted.core.admin.AdminDevicesException
import dev.orbit.selfhosted.core.admin.AdminDevicesReader
import dev.orbit.selfhosted.core.admin.AdminDevicesSnapshot
import dev.orbit.selfhosted.core.admin.AdminOverviewException
import dev.orbit.selfhosted.core.admin.AdminOverviewReader
import dev.orbit.selfhosted.core.admin.AdminOverviewSnapshot
import dev.orbit.selfhosted.core.admin.AdminServiceStatus
import dev.orbit.selfhosted.core.admin.AdminServicesException
import dev.orbit.selfhosted.core.admin.AdminServicesReader
import dev.orbit.selfhosted.core.admin.AdminServicesSnapshot
import dev.orbit.selfhosted.core.admin.AdminUserSummary
import dev.orbit.selfhosted.core.admin.AdminUsersException
import dev.orbit.selfhosted.core.admin.AdminUsersReader
import dev.orbit.selfhosted.core.admin.AdminUsersSnapshot
import dev.orbit.selfhosted.core.auth.AdminAccessInfo
import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AdminElevationToken
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import dev.orbit.selfhosted.captureOrbitUiIfRequested
import dev.orbit.selfhosted.OrbitScreenshotFrame
import kotlinx.coroutines.runBlocking
import java.util.UUID
import java.time.Instant
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicBoolean
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AdminAccessPageTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun ownerCanStepUpAndManuallyLockWithoutPersistingElevation() {
        val remote = FakeRemote(OWNER)
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val devicesReader = FakeAdminDevicesReader()
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        login(repository, OWNER)
        compose.setContent {
            OrbitScreenshotFrame {
                AdminAccessPage(
                    server = SERVER,
                    profile = OWNER,
                    repository = repository,
                    overviewReader = overviewReader,
                    usersReader = FakeAdminUsersReader(),
                    servicesReader = servicesReader,
                    auditReader = auditReader,
                    devicesReader = devicesReader,
                    onBack = {},
                    onSessionExpired = {},
                )
            }
        }

        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) {
            overviewReader.readCalls == 1 &&
                servicesReader.readCalls == 1 &&
                auditReader.readCalls == 1 &&
                devicesReader.readCalls == 1
        }
        compose.onNodeWithText("4").assertIsDisplayed()
        compose.onNodeWithText("2").assertIsDisplayed()
        compose.onNodeWithText("9").assertIsDisplayed()
        compose.onNodeWithText("更新於 ", substring = true).assertIsDisplayed()
        compose.onNodeWithText("Orbit API").assertIsDisplayed()
        compose.onNodeWithText("Redis").assertIsDisplayed()
        compose.onNodeWithText("無法連線").assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-admin.png")
        assertEquals(1, overviewReader.readCalls)
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("沒有操作紀錄"))
        compose.onNodeWithText("沒有操作紀錄").assertIsDisplayed()
        assertEquals(1, auditReader.readCalls)
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("裝置 01234567"))
        compose.onNodeWithText("裝置 01234567").assertIsDisplayed()
        compose.onNodeWithText("電量 73%", substring = true).assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-admin-lists.png")
        assertEquals(1, devicesReader.readCalls)
        assertEquals(1, store.sessions.size)
        assertTrue(store.sessions.values.single().accessToken.matches(Regex("^[A-Za-z0-9_-]{43}$")))

        compose.onNodeWithTag("admin-lock").performClick()
        assertTrue(overviewReader.cancelledContexts.contains(SERVER))
        assertTrue(servicesReader.cancelledContexts.contains(SERVER))
        assertTrue(auditReader.cancelledContexts.contains(SERVER))
        assertTrue(devicesReader.cancelledContexts.contains(SERVER))
        compose.onNodeWithTag("admin-password").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithTag("admin-lock").fetchSemanticsNodes().isEmpty())
        assertEquals(1, store.sessions.size)
    }

    @Test
    fun auditCapabilityLoadsMinimalEventsAndPaginates() {
        val remote = FakeRemote(OWNER)
        val auditReader = FakeAdminAuditReader().apply {
            pages[null] = AdminAuditSnapshot(
                items = listOf(
                    AdminAuditEvent(
                        id = "100",
                        actorId = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
                        action = "admin.user.suspended",
                        targetType = "user",
                        targetId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
                        result = "success",
                        requestId = "req-synthetic-100",
                        occurredAt = Instant.parse("2026-11-25T08:00:00Z"),
                    ),
                ),
                nextCursor = "99",
            )
            pages["99"] = AdminAuditSnapshot(
                items = listOf(
                    AdminAuditEvent(
                        id = "99",
                        actorId = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
                        action = "admin.user.reactivated",
                        targetType = "user",
                        targetId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
                        result = "success",
                        requestId = "req-synthetic-99",
                        occurredAt = Instant.parse("2026-11-25T07:00:00Z"),
                    ),
                ),
                nextCursor = null,
            )
        }
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = FakeAdminOverviewReader(),
                usersReader = FakeAdminUsersReader(),
                servicesReader = FakeAdminServicesReader(),
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }

        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) { auditReader.readCalls == 1 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("停用使用者"))
        compose.onNodeWithText("停用使用者").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText("reason").fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodesWithText("metadata").fetchSemanticsNodes().isEmpty())

        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasTestTag("admin-audit-next-page"))
        compose.onNodeWithTag("admin-audit-next-page").performClick()
        compose.waitUntil(5_000) { auditReader.readCalls == 2 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("恢復使用者"))
        compose.onNodeWithText("恢復使用者").assertIsDisplayed()
        assertEquals(listOf(null, "99"), auditReader.cursors)
    }

    @Test
    fun revokedAuditCapabilityCancelsRequestAndClearsVisibleEvents() {
        val remote = FakeRemote(OWNER)
        val auditReader = FakeAdminAuditReader().apply {
            pages[null] = AdminAuditSnapshot(
                items = listOf(
                    AdminAuditEvent(
                        id = "100",
                        actorId = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
                        action = "admin.user.suspended",
                        targetType = "user",
                        targetId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
                        result = "success",
                        requestId = "req-synthetic-100",
                        occurredAt = Instant.parse("2026-11-25T08:00:00Z"),
                    ),
                ),
                nextCursor = null,
            )
        }
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = FakeAdminOverviewReader(),
                usersReader = FakeAdminUsersReader(),
                servicesReader = FakeAdminServicesReader(),
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) { auditReader.readCalls == 1 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("停用使用者"))
        compose.onNodeWithText("停用使用者").assertIsDisplayed()

        remote.adminCapabilities = remote.adminCapabilities - "admin.audit.read"
        compose.waitUntil(10_000) {
            auditReader.cancelledContexts.size >= 2 &&
                compose.onAllNodesWithText("沒有權限查看操作紀錄")
                    .fetchSemanticsNodes().isNotEmpty()
        }
        assertTrue(
            compose.onAllNodesWithText("停用使用者")
                .fetchSemanticsNodes().isEmpty(),
        )
        assertEquals(1, auditReader.readCalls)
    }

    @Test
    fun deviceCapabilityGatesFetchAndRevocationClearsDeviceSummaries() {
        val remote = FakeRemote(OWNER).apply {
            adminCapabilities = adminCapabilities - "admin.devices.read"
        }
        val devicesReader = FakeAdminDevicesReader()
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = FakeAdminOverviewReader(),
                usersReader = FakeAdminUsersReader(),
                servicesReader = FakeAdminServicesReader(),
                auditReader = FakeAdminAuditReader(),
                devicesReader = devicesReader,
                onBack = {},
                onSessionExpired = {},
            )
        }

        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.onNodeWithText("沒有權限查看裝置").assertIsDisplayed()
        assertEquals(0, devicesReader.readCalls)

        remote.adminCapabilities = remote.adminCapabilities + "admin.devices.read"
        compose.waitUntil(10_000) { devicesReader.readCalls == 1 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("裝置 01234567"))
        compose.onNodeWithText("裝置 01234567").assertIsDisplayed()

        remote.adminCapabilities = remote.adminCapabilities - "admin.devices.read"
        compose.waitUntil(10_000) {
            devicesReader.cancelledContexts.size >= 2 &&
                compose.onAllNodesWithText("沒有權限查看裝置")
                    .fetchSemanticsNodes().isNotEmpty()
        }
        assertTrue(
            compose.onAllNodesWithText("裝置 01234567")
                .fetchSemanticsNodes().isEmpty(),
        )
        assertEquals(1, devicesReader.readCalls)
    }

    @Test
    fun usersCapabilityGatesFetchPaginatesAndRevocationClearsSummaries() {
        val remote = FakeRemote(OWNER).apply {
            adminCapabilities = adminCapabilities - "admin.users.status"
        }
        val usersReader = FakeAdminUsersReader().apply {
            pages[null] = AdminUsersSnapshot(
                items = listOf(
                    AdminUserSummary(
                        id = USER_ID_A,
                        displayName = "Synthetic User A",
                        status = "active",
                        createdAt = Instant.parse("2026-11-25T09:00:00Z"),
                    ),
                ),
                nextCursor = USER_ID_A,
            )
            pages[USER_ID_A] = AdminUsersSnapshot(
                items = listOf(
                    AdminUserSummary(
                        id = USER_ID_B,
                        displayName = "Synthetic User B",
                        status = "suspended",
                        createdAt = Instant.parse("2026-11-25T08:00:00Z"),
                    ),
                ),
                nextCursor = null,
            )
        }
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = FakeAdminOverviewReader(),
                usersReader = usersReader,
                servicesReader = FakeAdminServicesReader(),
                auditReader = FakeAdminAuditReader(),
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }

        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("沒有權限查看使用者")
                .fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(0, usersReader.readCalls)

        remote.adminCapabilities = remote.adminCapabilities + "admin.users.status"
        compose.waitUntil(10_000) { usersReader.readCalls == 1 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("Synthetic User A"))
        compose.onNodeWithText("Synthetic User A").assertIsDisplayed()
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("啟用"))
        compose.onNodeWithText("啟用").assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText("email").fetchSemanticsNodes().isEmpty())
        assertTrue(compose.onAllNodesWithText("座標").fetchSemanticsNodes().isEmpty())

        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasTestTag("admin-users-next-page"))
        compose.onNodeWithTag("admin-users-next-page").performClick()
        compose.waitUntil(5_000) { usersReader.readCalls == 2 }
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("Synthetic User B"))
        compose.onNodeWithText("Synthetic User B").assertIsDisplayed()
        compose.onNodeWithTag("admin-access-content")
            .performScrollToNode(hasText("已停用"))
        compose.onNodeWithText("已停用").assertIsDisplayed()
        assertEquals(listOf(null, USER_ID_A), usersReader.cursors)

        remote.adminCapabilities = remote.adminCapabilities - "admin.users.status"
        compose.waitUntil(10_000) {
            usersReader.cancelledContexts.size >= 3 &&
                compose.onAllNodesWithText("沒有權限查看使用者")
                    .fetchSemanticsNodes().isNotEmpty()
        }
        assertTrue(
            compose.onAllNodesWithText("Synthetic User A")
                .fetchSemanticsNodes().isEmpty(),
        )
        assertTrue(
            compose.onAllNodesWithText("Synthetic User B")
                .fetchSemanticsNodes().isEmpty(),
        )
        assertEquals(2, usersReader.readCalls)
    }

    @Test
    fun userDirectRouteIsDeniedAndNormalSessionRemains() {
        val remote = FakeRemote(USER).apply { stepUpError = AuthForbiddenException() }
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        login(repository, USER)
        val sessionExpired = AtomicBoolean(false)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = USER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = { sessionExpired.set(true) },
            )
        }

        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.onNodeWithText("此帳號沒有管理權限。").assertIsDisplayed()
        assertTrue(store.sessions.isNotEmpty())
        assertFalse(sessionExpired.get())
        assertEquals(0, overviewReader.readCalls)
        assertEquals(0, servicesReader.readCalls)
        assertEquals(0, auditReader.readCalls)
    }

    @Test
    fun overviewCapabilityIsCheckedBeforeReadingAndExpiredElevationKeepsNormalSession() {
        val remote = FakeRemote(OWNER).apply {
            adminCapabilities = listOf("app.admin.step_up")
        }
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.onNodeWithText("沒有權限查看總覽").assertIsDisplayed()
        assertEquals(0, overviewReader.readCalls)
        assertEquals(0, servicesReader.readCalls)
        assertEquals(0, auditReader.readCalls)
        assertTrue(
            compose.onAllNodesWithText("Orbit API")
                .fetchSemanticsNodes().isEmpty(),
        )
        assertTrue(store.sessions.isNotEmpty())
    }

    @Test
    fun rejectedOverviewElevationLocksAdminPageWithoutLoggingOut() {
        val remote = FakeRemote(OWNER)
        val overviewReader = FakeAdminOverviewReader().apply {
            failure = AuthElevationRejectedException()
        }
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        login(repository, OWNER)
        val sessionExpired = AtomicBoolean(false)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = { sessionExpired.set(true) },
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()

        compose.onNodeWithTag("admin-password").assertIsDisplayed()
        assertTrue(store.sessions.isNotEmpty())
        assertFalse(sessionExpired.get())
    }

    @Test
    fun roleRevocationLocksTheElevatedPageOnNextServerCheck() {
        val remote = FakeRemote(OWNER)
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("admin-lock").fetchSemanticsNodes().isNotEmpty()
        }

        remote.currentRole = "user"
        compose.waitUntil(10_000) { remote.adminAccessCalls >= 2 }
        compose.waitUntil(10_000) {
            compose.onAllNodesWithText("此帳號沒有管理權限。").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag("admin-password").assertIsDisplayed()
    }

    @Test
    fun appBackgroundClearsTheElevation() {
        val remote = FakeRemote(OWNER)
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("admin-lock").fetchSemanticsNodes().isNotEmpty()
        }

        compose.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        compose.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("App 曾離開畫面，已自動鎖定。")
                .fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag("admin-password").assertIsDisplayed()
        assertTrue(remote.cancelledContexts.contains(SERVER))
        assertTrue(overviewReader.cancelledContexts.contains(SERVER))
        assertTrue(servicesReader.cancelledContexts.contains(SERVER))
        assertTrue(auditReader.cancelledContexts.contains(SERVER))
    }

    @Test
    fun expiredElevationReturnsToLockedForm() {
        val remote = FakeRemote(OWNER).apply { elevationTtlMillis = 2_000L }
        val overviewReader = FakeAdminOverviewReader()
        val servicesReader = FakeAdminServicesReader()
        val auditReader = FakeAdminAuditReader()
        val repository = repository(remote, FakeTokenStore())
        login(repository, OWNER)
        compose.setContent {
            AdminAccessPage(
                server = SERVER,
                profile = OWNER,
                repository = repository,
                overviewReader = overviewReader,
                usersReader = FakeAdminUsersReader(),
                servicesReader = servicesReader,
                auditReader = auditReader,
                devicesReader = FakeAdminDevicesReader(),
                onBack = {},
                onSessionExpired = {},
            )
        }
        compose.onNodeWithTag("admin-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("admin-mfa-code").performTextInput("123456")
        compose.onNodeWithTag("admin-step-up").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("admin-lock").fetchSemanticsNodes().isNotEmpty()
        }

        compose.waitUntil(6_000) {
            compose.onAllNodesWithText("驗證已過期，請重新驗證。")
                .fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag("admin-password").assertIsDisplayed()
    }

    private fun login(repository: AuthRepository, profile: AuthenticatedProfile) {
        val state = runBlocking {
            repository.login(SERVER, "synthetic@example.invalid", "synthetic-password")
        }
        assertTrue(state is AuthSessionState.SignedIn)
        if (state is AuthSessionState.SignedIn) assertEquals(profile.id, state.profile.id)
    }

    private fun repository(remote: FakeRemote, store: FakeTokenStore) = AuthRepository(
        remote = remote,
        tokenStore = store,
        installationId = InstallationIdProvider { DEVICE_ID },
    )

    private class FakeRemote(
        private val profile: AuthenticatedProfile,
    ) : AuthRemote {
        var stepUpError: Exception? = null
        @Volatile
        var currentRole = profile.role
        var elevationTtlMillis = 60_000L
        @Volatile
        var adminAccessCalls = 0
        @Volatile
        var adminCapabilities = listOf(
            "app.admin.step_up",
            "admin.overview.read",
            "admin.services.read",
            "admin.audit.read",
            "admin.devices.read",
            "admin.users.status",
        )
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override fun login(context: AuthServerContext, email: String, password: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)

        override fun currentUser(context: AuthServerContext, accessToken: String) = profile

        override fun refresh(context: AuthServerContext, refreshToken: String) =
            AuthTokenPair(ACCESS_TOKEN, REFRESH_TOKEN, 900)

        override fun logout(context: AuthServerContext, accessToken: String) = Unit

        override fun registerDevice(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            request: dev.orbit.selfhosted.core.auth.DeviceRegistrationRequest,
        ) = dev.orbit.selfhosted.core.auth.RegisteredDevice(request.deviceId, "active")

        override fun stepUpAdmin(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            password: String,
            mfaCode: String,
        ): AdminElevationToken {
            stepUpError?.let { throw it }
            assertEquals("synthetic-password", password)
            assertEquals("123456", mfaCode)
            return AdminElevationToken(ELEVATION_TOKEN, System.currentTimeMillis() + elevationTtlMillis)
        }

        override fun adminAccess(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            elevationToken: String,
        ): AdminAccessInfo {
            adminAccessCalls++
            return AdminAccessInfo(operation.context.instanceId, currentRole, adminCapabilities)
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeAdminOverviewReader : AdminOverviewReader {
        var readCalls = 0
        var failure: Exception? = null
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override suspend fun read(
            context: AuthServerContext,
            elevationToken: String,
        ): AdminOverviewSnapshot {
            readCalls++
            assertEquals(ELEVATION_TOKEN, elevationToken)
            failure?.let { throw it }
            return AdminOverviewSnapshot(
                activeDevices = 4,
                webSocketConnections = 2,
                locationIngestLastFiveMinutes = 9,
                generatedAt = Instant.parse("2026-11-25T08:00:00Z"),
            )
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeAdminServicesReader : AdminServicesReader {
        var readCalls = 0
        var failure: Exception? = null
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override suspend fun read(
            context: AuthServerContext,
            elevationToken: String,
        ): AdminServicesSnapshot {
            readCalls++
            assertEquals(ELEVATION_TOKEN, elevationToken)
            failure?.let { throw it }
            val checkedAt = Instant.parse("2026-11-25T08:00:00Z")
            return AdminServicesSnapshot(
                listOf(
                    AdminServiceStatus("api", "healthy", checkedAt),
                    AdminServiceStatus("postgres", "healthy", checkedAt),
                    AdminServiceStatus("redis", "down", checkedAt),
                ),
            )
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeAdminAuditReader : AdminAuditReader {
        var readCalls = 0
        val pages = mutableMapOf<String?, AdminAuditSnapshot>()
        val cursors = CopyOnWriteArrayList<String?>()
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override suspend fun read(
            context: AuthServerContext,
            elevationToken: String,
            cursor: String?,
        ): AdminAuditSnapshot {
            readCalls++
            assertEquals(ELEVATION_TOKEN, elevationToken)
            cursors.add(cursor)
            return pages[cursor] ?: AdminAuditSnapshot(emptyList(), null)
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeAdminDevicesReader : AdminDevicesReader {
        var readCalls = 0
        val cursors = CopyOnWriteArrayList<String?>()
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override suspend fun read(
            context: AuthServerContext,
            elevationToken: String,
            cursor: String?,
        ): AdminDevicesSnapshot {
            readCalls++
            assertEquals(ELEVATION_TOKEN, elevationToken)
            cursors.add(cursor)
            return if (cursor == null) {
                AdminDevicesSnapshot(
                    items = listOf(
                        AdminDeviceSummary(
                            deviceRef = "0123456789abcdef".repeat(4),
                            platform = "android",
                            appVersion = "0.4.1",
                            status = "active",
                            lastSeenAt = Instant.parse("2026-11-25T08:00:00Z"),
                            batteryPct = 73,
                        ),
                    ),
                    nextCursor = null,
                )
            } else {
                AdminDevicesSnapshot(emptyList(), null)
            }
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeAdminUsersReader : AdminUsersReader {
        var readCalls = 0
        val pages = mutableMapOf<String?, AdminUsersSnapshot>()
        val cursors = CopyOnWriteArrayList<String?>()
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()

        override suspend fun read(
            context: AuthServerContext,
            elevationToken: String,
            cursor: String?,
        ): AdminUsersSnapshot {
            readCalls++
            assertEquals(ELEVATION_TOKEN, elevationToken)
            cursors.add(cursor)
            return pages[cursor] ?: AdminUsersSnapshot(emptyList(), null)
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
        }
    }

    private class FakeTokenStore : AuthTokenStore {
        val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String) =
            active[Triple(instanceId, canonicalBaseUrl, deviceId)]

        override fun read(scope: AuthScope) = sessions[scope]

        override fun save(scope: AuthScope, session: StoredAuthSession) {
            sessions[scope] = session
        }

        override fun activate(scope: AuthScope) {
            active[Triple(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)] = scope.userId
        }

        override fun clear(scope: AuthScope) {
            sessions.remove(scope)
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            active.remove(Triple(instanceId, canonicalBaseUrl, deviceId))
        }
    }

    private companion object {
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
        const val USER_ID_A = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
        const val USER_ID_B = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
        val ACCESS_TOKEN = "A".repeat(43)
        val REFRESH_TOKEN = "B".repeat(43)
        val ELEVATION_TOKEN = "E".repeat(43)
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val OWNER = AuthenticatedProfile(
            id = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
            displayName = "Synthetic Owner",
            role = "owner",
        )
        val USER = AuthenticatedProfile(
            id = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            displayName = "Synthetic User",
            role = "user",
        )
    }
}
