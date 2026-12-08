package dev.orbit.selfhosted.core.server

import dev.orbit.selfhosted.core.FakeHttpConnection
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** ADR 0028: release/nightly apps connect only to a server built from the identical commit. */
class BuildCompatibilityTest {
    private val nightly = OrbitClientBuild("nightly", COMMIT_A)
    private val release = OrbitClientBuild("release", COMMIT_A)
    private val debug = OrbitClientBuild("debug", "")

    private fun discoveryJson(extra: String = "") = """
        {"instance_id":"$INSTANCE","product":"orbit","api_versions":[1],
         "api_base_path":"/api/v1","server_version":"0.4.0-test","auth_modes":["password"]$extra}
    """.trimIndent()

    private fun check(client: OrbitClientBuild, body: String): DiscoveryCheck = runBlocking {
        HttpOrbitServerDiscoveryClient(client) { url -> FakeHttpConnection(url, 200, body) }
            .check("https://orbit.example.invalid")
    }

    @Test
    fun ruleRequiresSameChannelAndCommitUnlessDebug() {
        assertTrue(isBuildCompatible(nightly, "nightly", COMMIT_A))
        assertFalse(isBuildCompatible(nightly, "nightly", COMMIT_B))
        assertFalse(isBuildCompatible(nightly, "release", COMMIT_A))
        assertTrue(isBuildCompatible(release, "release", COMMIT_A))
        assertFalse(isBuildCompatible(release, "debug", null))
        assertFalse(isBuildCompatible(release, null, null))
        assertTrue(isBuildCompatible(debug, "nightly", COMMIT_B))
        assertTrue(isBuildCompatible(debug, null, null))
    }

    @Test
    fun nightlyAppConnectsToSameCommitServer() {
        val result = check(nightly, discoveryJson(""","build_channel":"nightly","build_commit":"$COMMIT_A""""))
        val server = (result as DiscoveryCheck.Compatible).server
        assertEquals("nightly", server.buildChannel)
        assertEquals(COMMIT_A, server.buildCommit)
    }

    @Test
    fun nightlyAppRejectsServerFromAnotherCommit() {
        assertEquals(
            DiscoveryCheck.Incompatible(DiscoveryIncompatibility.BUILD_MISMATCH),
            check(nightly, discoveryJson(""","build_channel":"nightly","build_commit":"$COMMIT_B"""")),
        )
    }

    @Test
    fun releaseAppRejectsNightlyDebugAndLegacyServers() {
        for (extra in listOf(
            ""","build_channel":"nightly","build_commit":"$COMMIT_A"""",
            ""","build_channel":"debug"""",
            "",
        )) {
            assertEquals(
                DiscoveryCheck.Incompatible(DiscoveryIncompatibility.BUILD_MISMATCH),
                check(release, discoveryJson(extra)),
            )
        }
    }

    @Test
    fun debugAppSkipsTheBuildCheck() {
        assertTrue(check(debug, discoveryJson(""","build_channel":"nightly","build_commit":"$COMMIT_B"""")) is DiscoveryCheck.Compatible)
        assertTrue(check(debug, discoveryJson()) is DiscoveryCheck.Compatible)
    }

    @Test
    fun malformedBuildFieldsAreInvalidDiscovery() {
        for (extra in listOf(
            ""","build_channel":"beta"""",
            ""","build_channel":"nightly","build_commit":"0123456"""",
            ""","build_channel":true""",
        )) {
            assertEquals(
                DiscoveryCheck.Failed(ServerConnectionFailure.INVALID_DISCOVERY),
                check(debug, discoveryJson(extra)),
            )
        }
    }

    @Test
    fun stampedBuildConfigIsWellFormed() {
        // Unit tests also run inside the nightly/release pipelines, so accept any valid stamp.
        val current = OrbitClientBuild.current()
        assertTrue(current.channel in BUILD_CHANNELS)
        if (current.channel == "debug") {
            assertEquals("", current.commit)
        } else {
            assertTrue(BUILD_COMMIT_PATTERN.matches(current.commit))
        }
    }

    private companion object {
        const val INSTANCE = "c72afe01-00b0-4000-8000-000000000001"
        const val COMMIT_A = "0123456789abcdef0123456789abcdef01234567"
        const val COMMIT_B = "89abcdef0123456789abcdef0123456789abcdef"
    }
}
