package dev.orbit.selfhosted.core.realtime

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class RealtimeClientProtocolTest {
    @Test
    fun websocketUrlUsesSelectedHttpsBaseAndHasNoCredentialOrTicketParameters() {
        val url = RealtimeProtocol.webSocketUrl(server)

        assertEquals("wss", url.scheme)
        assertEquals("orbit.example.invalid", url.host)
        assertEquals("/selfhosted/api/v1/ws", url.path)
        assertEquals(null, url.query)
        assertEquals(null, url.userInfo)
        assertEquals(null, url.fragment)
        assertFalse(url.toString().contains(TICKET))
    }

    @Test
    fun sendsTicketInFirstAuthFrameAndSubscribesOnlyToFriendsLatest() {
        assertEquals(
            """{"v":1,"type":"auth","ticket":"$TICKET"}""",
            RealtimeProtocol.authFrame(TICKET),
        )
        assertEquals(
            """{"v":1,"type":"subscribe","channel":"friends.latest"}""",
            RealtimeProtocol.subscriptionFrame(),
        )
        assertThrows(RealtimeProtocolException::class.java) {
            RealtimeProtocol.authFrame("short")
        }
    }

    @Test
    fun ticketExpiryValidationToleratesSmallClockSkewButKeepsServerTtlBounded() {
        val now = Instant.parse("2026-11-24T07:15:00Z")

        assertTrue(
            RealtimeProtocol.isTicketExpiryAcceptable(
                now.plusSeconds(30).plusMillis(462),
                now,
            ),
        )
        assertTrue(RealtimeProtocol.isTicketExpiryAcceptable(now.plusSeconds(35), now))
        assertFalse(RealtimeProtocol.isTicketExpiryAcceptable(now.plusSeconds(35).plusMillis(1), now))
        assertFalse(RealtimeProtocol.isTicketExpiryAcceptable(now, now))
        assertFalse(RealtimeProtocol.isTicketExpiryAcceptable(now.minusMillis(1), now))
    }

    @Test
    fun rejectsInsecureOrTraversingRealtimeContext() {
        assertThrows(RealtimeProtocolException::class.java) {
            RealtimeProtocol.webSocketUrl(server.copy(baseUrl = "http://orbit.example.invalid"))
        }
        assertThrows(RealtimeProtocolException::class.java) {
            RealtimeProtocol.webSocketUrl(server.copy(baseUrl = "https://orbit.example.invalid/prefix/../escape"))
        }
        assertThrows(RealtimeProtocolException::class.java) {
            RealtimeProtocol.webSocketUrl(server.copy(baseUrl = "https://user@orbit.example.invalid"))
        }
    }

    @Test
    fun reconnectBackoffCapsAndOnlyResetsAfterStableConnection() {
        assertEquals(2_000L, RealtimeProtocol.nextBackoffMillis(1_000L, 0L))
        assertEquals(2_000L, RealtimeProtocol.nextBackoffMillis(1_000L, 59_999L))
        assertEquals(30_000L, RealtimeProtocol.nextBackoffMillis(30_000L, 0L))
        assertEquals(1_000L, RealtimeProtocol.nextBackoffMillis(30_000L, 60_000L))
    }

    @Test
    fun notificationCreatedRequiresOnlyCanonicalOpaqueNotificationId() {
        val fields = setOf("notification_id")
        val notificationId = "c72afe01-00b0-4000-8000-000000000002"

        assertTrue(RealtimeProtocol.isValidNotificationCreatedPayload(fields, notificationId))
        assertFalse(RealtimeProtocol.isValidNotificationCreatedPayload(fields, "not-a-uuid"))
        assertFalse(
            RealtimeProtocol.isValidNotificationCreatedPayload(
                fields + "kind",
                notificationId,
            ),
        )
    }

    @Test
    fun ownerRemovalEventsRequireCanonicalOwnerIdAndExactPayloads() {
        val ownerId = "c72afe01-00b0-4000-8000-000000000002"

        assertTrue(RealtimeProtocol.isValidLocationRemovedPayload(setOf("owner_id"), ownerId))
        assertFalse(RealtimeProtocol.isValidLocationRemovedPayload(setOf("owner_id", "name"), ownerId))
        assertFalse(RealtimeProtocol.isValidLocationRemovedPayload(setOf("owner_id"), ownerId.uppercase()))

        val sharingFields = setOf("owner_id", "grant_revision")
        assertTrue(RealtimeProtocol.isValidSharingRevokedPayload(sharingFields, ownerId, 3))
        assertFalse(RealtimeProtocol.isValidSharingRevokedPayload(sharingFields, ownerId, -1))
        assertFalse(RealtimeProtocol.isValidSharingRevokedPayload(sharingFields, ownerId, 3.0))
        assertFalse(
            RealtimeProtocol.isValidSharingRevokedPayload(
                sharingFields + "latitude",
                ownerId,
                3,
            ),
        )
    }

    private companion object {
        val TICKET = "A".repeat(43)
        val server = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/selfhosted",
            apiBasePath = "/api/v1",
        )
    }
}
