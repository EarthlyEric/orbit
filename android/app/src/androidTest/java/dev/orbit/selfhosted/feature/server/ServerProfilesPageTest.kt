package dev.orbit.selfhosted.feature.server

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import dev.orbit.selfhosted.OrbitScreenshotFrame
import dev.orbit.selfhosted.captureOrbitUiIfRequested
import dev.orbit.selfhosted.core.server.DiscoveryCheck
import dev.orbit.selfhosted.core.server.DiscoveryIncompatibility
import dev.orbit.selfhosted.core.server.OrbitServerDiscovery
import dev.orbit.selfhosted.core.server.OrbitServerDiscoveryClient
import dev.orbit.selfhosted.core.server.ServerConnectionFailure
import dev.orbit.selfhosted.core.server.ServerProfile
import dev.orbit.selfhosted.core.server.ServerProfileRepository
import dev.orbit.selfhosted.core.server.ServerProfileStore
import dev.orbit.selfhosted.core.server.ServerProfileTestResult
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class ServerProfilesPageTest {
    @get:Rule
    val compose = createComposeRule()

    @Test
    fun firstLaunchRequiresServerSetupBeforeLogin() {
        val repository = ServerProfileRepository(
            MemoryProfileStore(),
            OrbitServerDiscoveryClient { DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE) },
        )
        compose.setContent {
            OrbitScreenshotFrame {
                ServerProfilesPage(
                    repository = repository,
                    selectedProfileId = null,
                    onUseForLogin = {},
                    onAbout = {},
                )
            }
        }

        waitForTag("server-open-selector")
        assertTrue(compose.onAllNodesWithTag("server-profile-list").fetchSemanticsNodes().isEmpty())
        captureOrbitUiIfRequested(compose, "orbit-server-welcome.png")

        compose.onNodeWithTag("server-open-selector").performClick()
        waitForTag("server-base-url")
        compose.onNodeWithTag("server-base-url").assertIsDisplayed()
        compose.onNodeWithTag("server-name").assertIsDisplayed()
        captureOrbitUiIfRequested(compose, "orbit-server-add.png")
    }

    @Test
    fun offlineProfileIsSavedButNeverOpensLogin() {
        val store = MemoryProfileStore()
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE) },
        )
        val selectedForLogin = AtomicReference<ServerProfile?>(null)
        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = null,
                onUseForLogin = selectedForLogin::set,
                onAbout = {},
            )
        }

        openAddSheet()
        compose.onNodeWithTag("server-base-url").performTextInput("https://orbit.example.invalid/prefix/")
        compose.onNodeWithTag("server-name").performTextInput("Synthetic server")
        compose.onNodeWithTag("server-save").performClick()
        waitForText("無法連線到伺服器。")

        runBlocking {
            val profile = store.profiles.first().single()
            assertEquals("https://orbit.example.invalid/prefix", profile.baseUrl)
            assertNull(profile.instanceId)
            assertNull(repository.authContext(profile))
        }
        assertNull(selectedForLogin.get())
    }

    @Test
    fun cleartextHttpProfileIsRejectedWithoutSaving() = runBlocking {
        val store = MemoryProfileStore()
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE) },
        )
        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = null,
                onUseForLogin = {},
                onAbout = {},
            )
        }

        openAddSheet()
        compose.onNodeWithTag("server-base-url").performTextInput("http://orbit.example.invalid/prefix")
        compose.onNodeWithTag("server-name").performTextInput("Cleartext server")
        compose.onNodeWithTag("server-save").performClick()

        waitForText("請輸入有效的 HTTPS 網址。")
        compose.onNodeWithTag("server-feedback").assertIsDisplayed()
        assertTrue(store.profiles.first().isEmpty())
    }

    @Test
    fun tlsVerificationFailureIsVisibleAndNeverOpensLogin() {
        val repository = ServerProfileRepository(
            MemoryProfileStore(),
            OrbitServerDiscoveryClient { DiscoveryCheck.Failed(ServerConnectionFailure.TLS_ERROR) },
        )
        val selectedForLogin = AtomicReference<ServerProfile?>(null)
        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = null,
                onUseForLogin = selectedForLogin::set,
                onAbout = {},
            )
        }

        openAddSheet()
        compose.onNodeWithTag("server-base-url").performTextInput("https://untrusted.example.invalid")
        compose.onNodeWithTag("server-save").performClick()

        waitForText("TLS 憑證驗證失敗，已中止連線。")
        assertNull(selectedForLogin.get())
    }

    @Test
    fun unsupportedApiVersionIsVisibleAndNeverOpensLogin() {
        val profile = ServerProfile(
            profileId = "c72afe01-00b0-4000-8000-000000000003",
            displayName = "Incompatible server",
            baseUrl = "https://incompatible.example.invalid",
            instanceId = null,
            apiVersion = null,
            lastConnectedAtMillis = null,
        )
        val repository = ServerProfileRepository(
            MemoryProfileStore(listOf(profile)),
            OrbitServerDiscoveryClient {
                DiscoveryCheck.Incompatible(DiscoveryIncompatibility.UNSUPPORTED_API_VERSION)
            },
        )
        val selectedForLogin = AtomicReference<ServerProfile?>(null)
        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = profile.profileId,
                onUseForLogin = selectedForLogin::set,
                onAbout = {},
            )
        }

        waitForTag("server-use-${profile.profileId}")
        compose.onNodeWithTag("server-use-${profile.profileId}").performClick()
        waitForText("伺服器版本與此 App 不相容。", substring = true)
        compose.onNodeWithTag("server-status-${profile.profileId}", useUnmergedTree = true).assertIsDisplayed()
        assertNull(selectedForLogin.get())
        assertNull(repository.authContext(profile))
    }

    @Test
    fun changedServerIdentityRequiresExplicitConfirmationBeforeAddingProfile() = runBlocking {
        val profile = ServerProfile(
            profileId = "c72afe01-00b0-4000-8000-000000000001",
            displayName = "Synthetic server",
            baseUrl = "https://orbit.example.invalid",
            instanceId = SERVER_A.instanceId,
            apiVersion = 1,
            lastConnectedAtMillis = 1_800_000_000_000L,
        )
        val store = MemoryProfileStore(listOf(profile))
        val discovery = AtomicReference(DiscoveryCheck.Compatible(SERVER_A))
        val repository = ServerProfileRepository(store, OrbitServerDiscoveryClient { discovery.get() })
        assertEquals(
            SERVER_A.instanceId,
            (repository.testConnection(profile.profileId) as ServerProfileTestResult.Connected).profile.instanceId,
        )
        discovery.set(DiscoveryCheck.Compatible(SERVER_B))
        val selectedForLogin = AtomicReference<ServerProfile?>(null)

        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = profile.profileId,
                onUseForLogin = selectedForLogin::set,
                onAbout = {},
            )
        }

        waitForTag("server-use-${profile.profileId}")
        compose.onNodeWithTag("server-use-${profile.profileId}").performClick()
        waitForText("伺服器身分已改變")
        assertEquals(1, store.profiles.first().size)
        assertNull(selectedForLogin.get())

        compose.onNodeWithTag("server-identity-confirm").performClick()
        compose.waitUntil(5_000) { store.currentProfiles.size == 2 }
        val profiles = store.profiles.first()
        assertEquals(SERVER_A.instanceId, profiles.single { it.profileId == profile.profileId }.instanceId)
        assertEquals(SERVER_B.instanceId, profiles.single { it.profileId != profile.profileId }.instanceId)
        assertNull(selectedForLogin.get())
    }

    @Test
    fun switchingToDifferentInstanceRequiresConfirmationAndCanBeCancelled() = runBlocking {
        val first = ServerProfile(
            profileId = "c72afe01-00b0-4000-8000-000000000001",
            displayName = "Server A",
            baseUrl = "https://a.example.invalid",
            instanceId = SERVER_A.instanceId,
            apiVersion = 1,
            lastConnectedAtMillis = 1_800_000_000_000L,
        )
        val second = ServerProfile(
            profileId = "c72afe01-00b0-4000-8000-000000000002",
            displayName = "Server B",
            baseUrl = "https://b.example.invalid",
            instanceId = SERVER_B.instanceId,
            apiVersion = 1,
            lastConnectedAtMillis = 1_800_000_000_000L,
        )
        val repository = ServerProfileRepository(
            MemoryProfileStore(listOf(first, second)),
            OrbitServerDiscoveryClient { baseUrl ->
                DiscoveryCheck.Compatible(if (baseUrl == "https://a.example.invalid") SERVER_A else SERVER_B)
            },
        )
        assertTrue(repository.testConnection(first.profileId) is ServerProfileTestResult.Connected)
        assertTrue(repository.testConnection(second.profileId) is ServerProfileTestResult.Connected)
        val selectedForLogin = AtomicReference<ServerProfile?>(null)

        compose.setContent {
            OrbitScreenshotFrame {
                ServerProfilesPage(
                    repository = repository,
                    selectedProfileId = first.profileId,
                    onUseForLogin = selectedForLogin::set,
                    onAbout = {},
                )
            }
        }

        val targetUseTag = "server-use-${second.profileId}"
        waitForTag(targetUseTag)
        captureOrbitUiIfRequested(compose, "orbit-server-list.png")
        compose.onNodeWithTag(targetUseTag).performClick()
        waitForText("切換到「Server B」？")
        assertNull(selectedForLogin.get())
        compose.onNodeWithTag("server-switch-cancel").performClick()
        assertNull(selectedForLogin.get())

        compose.onNodeWithTag(targetUseTag).performClick()
        waitForTag("server-switch-confirm")
        compose.onNodeWithTag("server-switch-confirm").performClick()
        assertEquals(second.profileId, selectedForLogin.get()?.profileId)
        assertEquals(second.instanceId, selectedForLogin.get()?.instanceId)
    }

    @Test
    fun profileCanBeEditedDefaultedAndDeletedThroughRowMenu() {
        val profile = ServerProfile(
            profileId = "c72afe01-00b0-4000-8000-000000000001",
            displayName = "Old name",
            baseUrl = "https://old.example.invalid/prefix",
            instanceId = SERVER_A.instanceId,
            apiVersion = 1,
            lastConnectedAtMillis = 1_800_000_000_000L,
        )
        val store = MemoryProfileStore(listOf(profile))
        val repository = ServerProfileRepository(
            store,
            OrbitServerDiscoveryClient { DiscoveryCheck.Failed(ServerConnectionFailure.OFFLINE) },
        )
        compose.setContent {
            ServerProfilesPage(
                repository = repository,
                selectedProfileId = profile.profileId,
                onUseForLogin = {},
                onAbout = {},
            )
        }

        val menu = "server-menu-${profile.profileId}"
        waitForTag(menu)
        compose.onNodeWithTag(menu).performClick()
        compose.onNodeWithTag("server-edit-${profile.profileId}").performClick()
        waitForTag("server-name")
        compose.onNodeWithTag("server-name").performTextReplacement("Edited server")
        compose.onNodeWithTag("server-base-url").performTextReplacement("https://edited.example.invalid/new-prefix")
        compose.onNodeWithTag("server-save").performClick()
        compose.waitUntil(5_000) { store.currentProfiles.singleOrNull()?.displayName == "Edited server" }
        val edited = store.currentProfiles.single()
        assertEquals("https://edited.example.invalid/new-prefix", edited.baseUrl)
        assertNull(edited.instanceId)
        assertNull(edited.apiVersion)
        assertNull(edited.lastConnectedAtMillis)

        waitForTag(menu)
        compose.onNodeWithTag(menu).performClick()
        compose.onNodeWithTag("server-set-default-${profile.profileId}").performClick()
        compose.waitUntil(5_000) { store.currentProfiles.single().isDefault }
        compose.onNodeWithTag(menu).performClick()
        compose.onNodeWithTag("server-delete-${profile.profileId}").performClick()
        compose.onNodeWithTag("server-delete-confirm").performClick()
        compose.waitUntil(5_000) { store.currentProfiles.isEmpty() }
    }

    private fun openAddSheet() {
        waitForTag("server-open-selector")
        compose.onNodeWithTag("server-open-selector").performClick()
        waitForTag("server-base-url")
    }

    private fun waitForTag(tag: String) {
        compose.waitUntil(5_000) { compose.onAllNodesWithTag(tag).fetchSemanticsNodes().isNotEmpty() }
    }

    private fun waitForText(text: String, substring: Boolean = false) {
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText(text, substring = substring).fetchSemanticsNodes().isNotEmpty()
        }
    }

    private class MemoryProfileStore(initial: List<ServerProfile> = emptyList()) : ServerProfileStore {
        private val state = MutableStateFlow(initial)
        val currentProfiles: List<ServerProfile> get() = state.value
        override val profiles: Flow<List<ServerProfile>> = state

        override suspend fun upsert(profile: ServerProfile) {
            state.value = state.value.filterNot { it.profileId == profile.profileId } + profile
        }

        override suspend fun delete(profileId: String) {
            state.value = state.value.filterNot { it.profileId == profileId }
        }

        override suspend fun setDefault(profileId: String) {
            state.value = state.value.map { it.copy(isDefault = it.profileId == profileId) }
        }
    }

    private companion object {
        val SERVER_A = OrbitServerDiscovery(
            instanceId = "b4b22bc6-3f98-4e4d-929d-90973af99f3b",
            product = "orbit",
            apiVersions = listOf(1),
            apiBasePath = "/api/v1",
            serverVersion = "0.4.0-test",
            authModes = listOf("password"),
        )
        val SERVER_B = SERVER_A.copy(instanceId = "0b8f6bc6-6238-4ab6-8fe9-e880cb5ad17e")
    }
}
