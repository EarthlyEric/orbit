package dev.orbit.selfhosted.feature.server

import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class ServerInviteQrTest {
    @Test
    fun acceptsOnlyCanonicalOrbitInvitePayload() {
        val payload = parseOrbitInviteQr(
            "orbit://server?server=https%3A%2F%2Forbit.example.invalid%2Forbit" +
                "&instance_id=11111111-1111-4111-8111-111111111111",
        )

        requireNotNull(payload)
        assertEquals("https://orbit.example.invalid/orbit", payload.server)
        assertEquals("11111111-1111-4111-8111-111111111111", payload.instanceId)
        assertEquals(OrbitQrKind.PUBLIC_SERVER, payload.kind)
        assertNull(payload.code)
    }

    @Test
    fun acceptsPrivateInvitePayloadWithOpaqueCode() {
        val payload = parseOrbitInviteQr(
            "orbit://invite?server=https%3A%2F%2Forbit.example.invalid" +
                "&instance_id=11111111-1111-4111-8111-111111111111" +
                "&code=abcdefghijklmnopqrstuvwxyz",
        )

        requireNotNull(payload)
        assertEquals(OrbitQrKind.PRIVATE_INVITE, payload.kind)
        assertEquals("abcdefghijklmnopqrstuvwxyz", payload.code)
    }

    @Test
    fun rejectsExtraFieldsUnsafeServerAndMalformedCode() {
        assertNull(
            parseOrbitInviteQr(
                "orbit://server?server=http%3A%2F%2Forbit.example.invalid" +
                    "&instance_id=11111111-1111-4111-8111-111111111111"
            ),
        )
        assertNull(
            parseOrbitInviteQr(
                "orbit://invite?server=https%3A%2F%2Forbit.example.invalid" +
                    "&instance_id=11111111-1111-4111-8111-111111111111" +
                    "&code=short&extra=reject",
            ),
        )
        assertNull(
            parseOrbitInviteQr(
                "orbit://server?server=https%3A%2F%2Forbit.example.invalid" +
                    "&instance_id=11111111-1111-4111-8111-111111111111" +
                    "&code=abcdefghijklmnopqrstuvwxyz",
            ),
        )
    }
}
