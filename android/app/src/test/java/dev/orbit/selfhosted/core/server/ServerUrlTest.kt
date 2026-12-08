package dev.orbit.selfhosted.core.server

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class ServerUrlTest {
    @Test
    fun canonicalizationPreservesPrefixAndNormalizesOnlyAuthorityAndTrailingSlash() {
        assertEquals(
            "https://orbit.example.invalid/orbit/team",
            ServerUrl.canonicalize(" HTTPS://Orbit.Example.Invalid:443/orbit/team/ "),
        )
        assertEquals(
            "https://orbit.example.invalid",
            ServerUrl.canonicalize("https://ORBIT.EXAMPLE.INVALID:443/"),
        )
        assertEquals(
            "https://orbit.example.invalid/orbit/team/.well-known/orbit",
            ServerUrl.discoveryUrl("https://ORBIT.EXAMPLE.INVALID/orbit/team/"),
        )
    }

    @Test
    fun rejectsUnsafeOrAmbiguousServerUrls() {
        listOf(
            "http://orbit.example.invalid",
            "https://user@orbit.example.invalid",
            "https://orbit.example.invalid?next=/elsewhere",
            "https://orbit.example.invalid#fragment",
            "https://orbit.example.invalid/a/../b",
            "https://orbit.example.invalid/a/%2e%2e/b",
            "https://orbit.example.invalid/a/%252e%252e/b",
            "https://orbit.example.invalid/a%2fb",
            "https://orbit.example.invalid/a%252fb",
            "https://orbit.example.invalid/a%5Cb",
            "https://orbit.example.invalid//orbit",
            "https://orbit.example.invalid/a\\b",
            "https://orbit.example.invalid:70000",
        ).forEach { value ->
            assertThrows(value, IllegalArgumentException::class.java) {
                ServerUrl.canonicalize(value)
            }
        }
    }

    @Test
    fun mapStyleUrlRequiresCredentialFreeHttpsWithoutQueryOrTraversal() {
        assertEquals(
            "https://tiles.example.invalid:8443/styles/orbit.json",
            ServerUrl.canonicalizeMapStyleUrl("HTTPS://Tiles.Example.Invalid:8443/styles/orbit.json"),
        )
        listOf(
            "http://tiles.example.invalid/style.json",
            "https://user@tiles.example.invalid/style.json",
            "https://tiles.example.invalid/style.json?token=secret",
            "https://tiles.example.invalid/style.json#fragment",
            "https://tiles.example.invalid/styles/../private.json",
        ).forEach { value ->
            assertThrows(value, IllegalArgumentException::class.java) {
                ServerUrl.canonicalizeMapStyleUrl(value)
            }
        }
    }
}
