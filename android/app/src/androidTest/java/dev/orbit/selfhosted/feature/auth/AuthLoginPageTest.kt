package dev.orbit.selfhosted.feature.auth

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.graphics.Color
import android.os.ParcelFileDescriptor
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsControllerCompat
import dev.orbit.selfhosted.core.design.OrbitTheme
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthRemote
import dev.orbit.selfhosted.core.auth.AuthScope
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTokenPair
import dev.orbit.selfhosted.core.auth.AuthTokenStore
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.InstallationIdProvider
import dev.orbit.selfhosted.core.auth.StoredAuthSession
import java.util.UUID
import java.util.concurrent.CountDownLatch
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AuthLoginPageTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun explicitServerLoginAndLogoutFlow() {
        val remote = FakeRemote()
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        val captureUi =
            InstrumentationRegistry.getArguments().getString("captureOrbitUi") == "true"
        compose.setContent {
            if (captureUi) {
                OrbitScreenshotFrame {
                    AuthLoginPage(server = SERVER, repository = repository, onBack = {})
                }
            } else {
                AuthLoginPage(server = SERVER, repository = repository, onBack = {})
            }
        }
        captureUiIfRequested("orbit-login.png")

        compose.onNodeWithTag("auth-username").performTextInput("person")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isNotEmpty()
        }
        captureUiIfRequested("orbit-signed-in-menu.png")
        compose.onNodeWithTag("auth-logout").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("已登出。").fetchSemanticsNodes().isNotEmpty()
        }

        assertEquals("person", remote.loginUsername)
        assertNull(store.activeUserId(SERVER.instanceId, SERVER.baseUrl, DEVICE_ID))
        compose.onNodeWithTag("auth-username").assertIsDisplayed()
    }

    @Test
    fun inviteRegistrationSubmitsPrivateCodeAndDisplayName() {
        val remote = FakeRemote()
        val repository = repository(remote, FakeTokenStore())
        val inviteCode = "A".repeat(22)
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                registrationInviteCode = inviteCode,
                onBack = {},
            )
        }

        compose.onNodeWithTag("auth-display-name").performTextInput("Invited Person")
        compose.onNodeWithTag("auth-username").performTextInput("invited")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isNotEmpty()
        }

        assertEquals("invited", remote.registerUsername)
        assertEquals("Invited Person", remote.registerDisplayName)
        assertEquals(inviteCode, remote.registerInviteCode)
    }

    @Test
    fun signedInUserSeesAccountMenuButNoAdminEntry() {
        val remote = FakeRemote()
        val repository = repository(remote, FakeTokenStore())
        val openedProfile = AtomicReference<AuthenticatedProfile?>()
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                adminEntryEnabled = true,
                onOpenHistory = openedProfile::set,
                onBack = {},
            )
        }
        compose.onNodeWithTag("auth-username").performTextInput("person")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isNotEmpty()
        }

        // Map, friends, places and safety live in the bottom navigation, not in this menu.
        compose.onNodeWithTag("open-devices").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("open-history").performScrollTo().assertIsDisplayed().performClick()
        assertTrue(compose.onAllNodesWithTag("open-admin").fetchSemanticsNodes().isEmpty())
        assertEquals(PROFILE, openedProfile.get())
    }

    @Test
    fun migratedAccountMustConfirmUsernameBeforeEnteringTheApp() {
        val remote = FakeRemote(PROFILE.copy(username = "synthetic-person", usernameConfirmed = false))
        val repository = repository(remote, FakeTokenStore())
        val openedProfile = AtomicReference<AuthenticatedProfile?>()
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                openMapOnSignIn = true,
                onOpenMap = openedProfile::set,
                onBack = {},
            )
        }
        compose.onNodeWithTag("auth-username").performTextInput("legacy@example.invalid")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("username-confirm-submit").fetchSemanticsNodes().isNotEmpty()
        }
        // Map, push and menus stay closed until the username is confirmed.
        assertNull(openedProfile.get())
        assertTrue(compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isEmpty())

        remote.rejectChangePassword = true
        compose.onNodeWithTag("username-confirm-password").performTextInput("wrong-password")
        compose.onNodeWithTag("username-confirm-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("username-confirm-error").fetchSemanticsNodes().isNotEmpty()
        }
        assertNull(openedProfile.get())

        remote.rejectChangePassword = false
        compose.onNodeWithTag("username-confirm-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("username-confirm-submit").performClick()
        compose.waitUntil(5_000) { openedProfile.get() != null }

        assertEquals("synthetic-person", remote.changedUsername)
        assertEquals("synthetic-password", remote.changePassword)
        assertTrue(openedProfile.get()!!.usernameConfirmed)
    }

    @Test
    fun registrationShowsRecoveryCodesOnceBeforeOpeningTheApp() {
        val remote = FakeRemote().apply { registerCodes = SYNTHETIC_CODES }
        val repository = repository(remote, FakeTokenStore())
        val openedProfile = AtomicReference<AuthenticatedProfile?>()
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                registrationInviteCode = "A".repeat(22),
                openMapOnSignIn = true,
                onOpenMap = openedProfile::set,
                onBack = {},
            )
        }
        compose.onNodeWithTag("auth-display-name").performTextInput("Invited Person")
        compose.onNodeWithTag("auth-username").performTextInput("invited")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("recovery-codes-list").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("1. ${SYNTHETIC_CODES[0]}").assertIsDisplayed()
        // The app stays closed until the user confirms the codes are saved.
        assertNull(openedProfile.get())
        compose.onNodeWithTag("recovery-codes-continue").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("recovery-codes-saved").performScrollTo().performClick()
        compose.onNodeWithTag("recovery-codes-continue").assertIsEnabled().performClick()
        compose.waitUntil(5_000) { openedProfile.get() != null }
        assertTrue(compose.onAllNodesWithTag("recovery-codes-list").fetchSemanticsNodes().isEmpty())
    }

    @Test
    fun forgotPasswordRecoversWithCodeAndReturnsToLogin() {
        val remote = FakeRemote()
        val repository = repository(remote, FakeTokenStore())
        compose.setContent { AuthLoginPage(server = SERVER, repository = repository, onBack = {}) }

        compose.onNodeWithTag("auth-open-recover").performScrollTo().performClick()
        compose.onNodeWithTag("recover-username").performTextInput("Person")
        compose.onNodeWithTag("recover-code").performTextInput("abcd efgh jkmn pqrs")
        compose.onNodeWithTag("recover-new-password").performTextInput("a new synthetic password")
        compose.onNodeWithTag("recover-confirm-password").performTextInput("a different password!")
        compose.onNodeWithTag("recover-submit").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("recover-confirm-password").performTextClearance()
        compose.onNodeWithTag("recover-confirm-password").performTextInput("a new synthetic password")

        remote.recoverError = dev.orbit.selfhosted.core.auth.AuthBadRequestException("RECOVERY_FAILED")
        compose.onNodeWithTag("recover-submit").performScrollTo().performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("recover-error").fetchSemanticsNodes().isNotEmpty()
        }
        assertNull(remote.recoverArgs)

        remote.recoverError = null
        compose.onNodeWithTag("recover-new-password").performTextInput("a new synthetic password")
        compose.onNodeWithTag("recover-confirm-password").performTextInput("a new synthetic password")
        compose.onNodeWithTag("recover-submit").performScrollTo().performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("密碼已重設，所有裝置都已登出。請用新密碼登入。")
                .fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals(Triple("person", "ABCDEFGHJKMNPQRS", "a new synthetic password"), remote.recoverArgs)
        compose.onNodeWithTag("auth-submit").assertIsDisplayed()
    }

    @Test
    fun signedInUserCanRegenerateRecoveryCodesWithPassword() {
        val remote = FakeRemote(PROFILE.copy(recoveryCodesRemaining = 2))
        val repository = repository(remote, FakeTokenStore())
        compose.setContent { AuthLoginPage(server = SERVER, repository = repository, onBack = {}) }
        compose.onNodeWithTag("auth-username").performTextInput("person")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithText("只剩 2 組，建議重新產生").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("open-recovery-codes").performScrollTo().performClick()
        compose.onNodeWithTag("recovery-regenerate-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("recovery-regenerate-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("recovery-codes-list").fetchSemanticsNodes().isNotEmpty()
        }
        assertEquals("synthetic-password", remote.regeneratePassword)
        compose.onNodeWithTag("recovery-codes-saved").performScrollTo().performClick()
        compose.onNodeWithTag("recovery-codes-continue").performScrollTo().performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("尚有 10 組可用").fetchSemanticsNodes().isNotEmpty()
        }
    }

    @Test
    fun firstSignInCanOpenTheMapFirstHomeAutomatically() {
        val remote = FakeRemote()
        val repository = repository(remote, FakeTokenStore())
        val openedProfile = AtomicReference<AuthenticatedProfile?>()
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                openMapOnSignIn = true,
                onOpenMap = openedProfile::set,
                onBack = {},
            )
        }

        compose.onNodeWithTag("auth-username").performTextInput("person")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()

        compose.waitUntil(5_000) { openedProfile.get() != null }
        assertEquals(PROFILE, openedProfile.get())
        assertTrue(remote.cancelledContexts.isEmpty())
    }

    @Test
    fun signedInOwnerCanOpenTheAdminEntryWhenEnabled() {
        val owner = PROFILE.copy(role = "owner")
        val repository = repository(FakeRemote(owner), FakeTokenStore())
        val openedProfile = AtomicReference<AuthenticatedProfile?>()
        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                adminEntryEnabled = true,
                onOpenAdmin = openedProfile::set,
                onBack = {},
            )
        }
        compose.onNodeWithTag("auth-username").performTextInput("owner")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) {
            compose.onAllNodesWithTag("my-display-name").fetchSemanticsNodes().isNotEmpty()
        }

        compose.onNodeWithTag("open-admin").performScrollTo().assertIsDisplayed().performClick()
        assertEquals(owner, openedProfile.get())
    }

    @Test
    fun expiredStoredSessionIsShownAndCleared() {
        val remote = FakeRemote()
        val store = FakeTokenStore()
        val scope = AuthScope(SERVER.instanceId, SERVER.baseUrl, PROFILE.id, DEVICE_ID)
        store.sessions[scope] = StoredAuthSession("A".repeat(43), "B".repeat(43), 1, 2)
        store.activate(scope)
        val repository = repository(remote, store)
        compose.setContent {
            AuthLoginPage(server = SERVER, repository = repository, onBack = {})
        }

        compose.waitUntil(5_000) {
            compose.onAllNodesWithText("登入已失效，請重新登入。").fetchSemanticsNodes().isNotEmpty()
        }

        assertNull(store.activeUserId(SERVER.instanceId, SERVER.baseUrl, DEVICE_ID))
        assertNull(store.read(scope))
        compose.onNodeWithTag("auth-username").assertIsDisplayed()
    }

    @Test
    fun switchingServersWhileLoginIsBusyCancelsOldRequestAndDiscardsLateTokens() {
        val remote = FakeRemote()
        val loginStarted = CountDownLatch(1)
        val loginRelease = CountDownLatch(1)
        remote.loginStarted = loginStarted
        remote.loginRelease = loginRelease
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        var showLogin by mutableStateOf(true)

        compose.setContent {
            if (showLogin) {
                AuthLoginPage(server = SERVER, repository = repository, onBack = { showLogin = false })
            }
        }
        compose.onNodeWithTag("auth-username").performTextInput("person")
        compose.onNodeWithTag("auth-password").performTextInput("synthetic-password")
        compose.onNodeWithTag("auth-submit").performClick()
        compose.waitUntil(5_000) { loginStarted.count == 0L }

        compose.onNodeWithTag("auth-back").assertIsEnabled().performClick()
        compose.waitUntil(5_000) { !showLogin }

        assertTrue(remote.cancelledContexts.contains(SERVER))
        assertTrue(store.sessions.isEmpty())
        assertNull(store.activeUserId(SERVER.instanceId, SERVER.baseUrl, DEVICE_ID))
    }

    @Test
    fun enteringDifferentInstanceRequiresFreshLoginInsteadOfRestoringItsOldToken() {
        val remote = FakeRemote()
        val store = FakeTokenStore()
        val oldScope = AuthScope(SERVER.instanceId, SERVER.baseUrl, PROFILE.id, DEVICE_ID)
        store.sessions[oldScope] = StoredAuthSession("A".repeat(43), "B".repeat(43), 9_000, 90_000)
        store.activate(oldScope)
        val repository = repository(remote, store)
        val requirementHandled = AtomicBoolean(false)

        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                requireFreshLogin = true,
                onFreshLoginRequirementHandled = { requirementHandled.set(true) },
                onBack = {},
            )
        }

        compose.waitUntil(5_000) {
            requirementHandled.get() &&
                store.sessions.isEmpty() &&
                store.activeUserId(SERVER.instanceId, SERVER.baseUrl, DEVICE_ID) == null
        }

        compose.onNodeWithTag("auth-username").assertIsDisplayed()
        assertEquals(0, remote.profileCalls)
        assertTrue(remote.cancelledContexts.contains(SERVER))
    }

    @Suppress("DEPRECATION")
    @Composable
    private fun OrbitScreenshotFrame(content: @Composable () -> Unit) {
        val view = LocalView.current
        SideEffect {
            val window = view.context.findActivity()?.window ?: return@SideEffect
            WindowCompat.setDecorFitsSystemWindows(window, false)
            window.statusBarColor = Color.TRANSPARENT
            window.navigationBarColor = Color.TRANSPARENT
            WindowInsetsControllerCompat(window, view).apply {
                isAppearanceLightStatusBars = false
                isAppearanceLightNavigationBars = false
            }
        }
        OrbitTheme {
            Surface(
                modifier = Modifier.fillMaxSize(),
                color = androidx.compose.material3.MaterialTheme.colorScheme.background,
                content = content,
            )
        }
    }

    private fun Context.findActivity(): Activity? {
        var current: Context = this
        while (current is ContextWrapper) {
            if (current is Activity) return current
            current = current.baseContext
        }
        return current as? Activity
    }

    private fun captureUiIfRequested(fileName: String) {
        if (InstrumentationRegistry.getArguments().getString("captureOrbitUi") != "true") return
        compose.waitForIdle()
        Thread.sleep(2_000)
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.uiAutomation.executeShellCommand(
            "screencap -p /sdcard/$fileName",
        ).use { descriptor: ParcelFileDescriptor ->
            ParcelFileDescriptor.AutoCloseInputStream(descriptor).readBytes()
        }
    }

    @Test
    fun freshLoginStorageReadFailureBlocksRestoreAndShowsError() {
        val remote = FakeRemote()
        val store = FakeTokenStore()
        val oldScope = AuthScope(SERVER.instanceId, SERVER.baseUrl, PROFILE.id, DEVICE_ID)
        store.sessions[oldScope] = StoredAuthSession("A".repeat(43), "B".repeat(43), 9_000, 90_000)
        store.activate(oldScope)
        store.failActiveUserRead = true
        val repository = repository(remote, store)

        compose.setContent {
            AuthLoginPage(
                server = SERVER,
                repository = repository,
                requireFreshLogin = true,
                onBack = {},
            )
        }

        compose.waitUntil(10_000) {
            compose.onAllNodesWithText("安全憑證儲存不可用，未保留登入憑證。")
                .fetchSemanticsNodes().isNotEmpty()
        }

        assertEquals(0, remote.profileCalls)
        assertTrue(store.sessions.containsKey(oldScope))
        assertTrue(remote.cancelledContexts.contains(SERVER))
    }

    private fun repository(remote: FakeRemote, store: FakeTokenStore) = AuthRepository(
        remote = remote,
        tokenStore = store,
        installationId = InstallationIdProvider { DEVICE_ID },
    )

    private class FakeRemote(
        private var profile: AuthenticatedProfile = PROFILE,
    ) : AuthRemote {
        var registerCodes: List<String> = emptyList()
        var regeneratePassword: String? = null
        var recoverArgs: Triple<String, String, String>? = null
        var recoverError: Exception? = null
        var changedUsername: String? = null
        var changePassword: String? = null
        var rejectChangePassword = false

        var loginUsername: String? = null
        var registerUsername: String? = null
        var registerDisplayName: String? = null
        var registerInviteCode: String? = null
        var profileCalls = 0
        var loginStarted: CountDownLatch? = null
        var loginRelease: CountDownLatch? = null
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()
        private var tokenIndex = 0

        override fun login(context: AuthServerContext, username: String, password: String): AuthTokenPair {
            loginUsername = username
            loginStarted?.countDown()
            loginRelease?.await(5, TimeUnit.SECONDS)
            tokenIndex++
            return AuthTokenPair("A".repeat(42) + tokenIndex, "B".repeat(42) + tokenIndex, 900)
        }

        override fun register(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            username: String,
            password: String,
            displayName: String,
            inviteCode: String,
        ): List<String> {
            registerUsername = username
            registerDisplayName = displayName
            registerInviteCode = inviteCode
            return registerCodes
        }

        override fun regenerateRecoveryCodes(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            currentPassword: String,
        ): List<String> {
            regeneratePassword = currentPassword
            return SYNTHETIC_CODES.reversed()
        }

        override fun recover(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            username: String,
            recoveryCode: String,
            newPassword: String,
        ) {
            recoverError?.let { throw it }
            recoverArgs = Triple(username, recoveryCode, newPassword)
        }

        override fun currentUser(context: AuthServerContext, accessToken: String): AuthenticatedProfile {
            profileCalls++
            return profile
        }

        override fun changeUsername(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            username: String,
            currentPassword: String,
        ): AuthenticatedProfile {
            if (rejectChangePassword) throw dev.orbit.selfhosted.core.auth.AuthForbiddenException()
            changedUsername = username
            changePassword = currentPassword
            profile = profile.copy(username = username, usernameConfirmed = true)
            return profile
        }

        override fun refresh(context: AuthServerContext, refreshToken: String) =
            AuthTokenPair("C".repeat(43), "D".repeat(43), 900)

        override fun logout(context: AuthServerContext, accessToken: String) = Unit

        override fun registerDevice(
            operation: dev.orbit.selfhosted.core.auth.AuthRemoteOperation,
            accessToken: String,
            request: dev.orbit.selfhosted.core.auth.DeviceRegistrationRequest,
        ) = dev.orbit.selfhosted.core.auth.RegisteredDevice(request.deviceId, "active")

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
            loginRelease?.countDown()
        }
    }

    private class FakeTokenStore : AuthTokenStore {
        val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val activeUsers = mutableMapOf<Triple<String, String, String>, String>()
        var failActiveUserRead = false

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String? {
            check(!failActiveUserRead)
            return activeUsers[Triple(instanceId, canonicalBaseUrl, deviceId)]
        }

        override fun read(scope: AuthScope): StoredAuthSession? = sessions[scope]

        override fun save(scope: AuthScope, session: StoredAuthSession) {
            sessions[scope] = session
        }

        override fun activate(scope: AuthScope) {
            activeUsers[Triple(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)] = scope.userId
        }

        override fun clear(scope: AuthScope) {
            sessions.remove(scope)
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            val key = Triple(instanceId, canonicalBaseUrl, deviceId)
            activeUsers.remove(key)?.let { sessions.remove(AuthScope(instanceId, canonicalBaseUrl, it, deviceId)) }
        }
    }

    private companion object {
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val PROFILE = AuthenticatedProfile(
            id = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
            displayName = "Synthetic Person",
            role = "user",
        )
        val SYNTHETIC_CODES = List(10) { index -> "ABCD-EFGH-JKMN-PQ${'A' + index}${index}" }
        val DEVICE_ID = UUID.fromString("a72ccf79-3f0f-457c-8a9a-19a5093d74b3").toString()
    }
}
