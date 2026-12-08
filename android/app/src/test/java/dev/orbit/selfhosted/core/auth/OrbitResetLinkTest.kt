package dev.orbit.selfhosted.core.auth

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class OrbitResetLinkTest {
    private val instanceId = "c72afe01-00b0-4000-8000-000000000001"
    private val server = "https%3A%2F%2Forbit.example.invalid%2Forbit"

    @Test
    fun parsesTheConsoleResetLink() {
        val link = parseOrbitResetLink(
            "orbit://reset?server=$server&instance_id=$instanceId&code=ABCD-EFGH-JKMN-PQRS",
        )
        assertEquals(
            OrbitResetLink("https://orbit.example.invalid/orbit", instanceId, "ABCDEFGHJKMNPQRS"),
            link,
        )
    }

    @Test
    fun rejectsAnythingButTheExactShape() {
        val code = "ABCD-EFGH-JKMN-PQRS"
        listOf(
            null,
            "",
            "orbit://invite?server=$server&instance_id=$instanceId&code=$code",
            "https://reset?server=$server&instance_id=$instanceId&code=$code",
            "orbit://reset?server=$server&instance_id=$instanceId",
            "orbit://reset?server=$server&instance_id=$instanceId&code=$code&extra=1",
            "orbit://reset?server=$server&server=$server&instance_id=$instanceId&code=$code",
            "orbit://reset?server=http%3A%2F%2Forbit.example.invalid&instance_id=$instanceId&code=$code",
            "orbit://reset?server=https%3A%2F%2Fuser%40orbit.example.invalid&instance_id=$instanceId&code=$code",
            "orbit://reset?server=https%3A%2F%2Forbit.example.invalid%3Fx%3D1&instance_id=$instanceId&code=$code",
            "orbit://reset?server=$server&instance_id=C72AFE01-00B0-4000-8000-000000000001&code=$code",
            "orbit://reset?server=$server&instance_id=$instanceId&code=UUUU-UUUU-UUUU-UUUU",
            "orbit://reset?server=$server&instance_id=$instanceId&code=$code#fragment",
            "orbit://reset/path?server=$server&instance_id=$instanceId&code=$code",
            "orbit://reset?server=$server&instance_id=$instanceId&code=" + "A".repeat(2100),
        ).forEach { raw ->
            assertNull(raw, parseOrbitResetLink(raw))
        }
    }

    @Test
    fun deviceLinkRoundTripsAndRejectsOtherHosts() {
        val built = buildOrbitDeviceLink("https://orbit.example.invalid/orbit", instanceId, "abcd-efgh-jkmn-pqrs")
        assertEquals(
            "orbit://device-link?server=$server&instance_id=$instanceId&code=ABCDEFGHJKMNPQRS",
            built,
        )
        assertEquals(
            OrbitDeviceLink("https://orbit.example.invalid/orbit", instanceId, "ABCDEFGHJKMNPQRS"),
            parseOrbitDeviceLink(built),
        )
        val code = "ABCD-EFGH-JKMN-PQRS"
        listOf(
            "orbit://reset?server=$server&instance_id=$instanceId&code=$code",
            "orbit://device-link?server=$server&instance_id=$instanceId",
            "orbit://device-link?server=$server&instance_id=$instanceId&code=$code&claim_token=x",
            "orbit://device-link?server=http%3A%2F%2Forbit.example.invalid&instance_id=$instanceId&code=$code",
        ).forEach { raw -> assertNull(raw, parseOrbitDeviceLink(raw)) }
        // A reset link is never accepted as a device link and vice versa.
        assertNull(parseOrbitResetLink(built))
    }
}
