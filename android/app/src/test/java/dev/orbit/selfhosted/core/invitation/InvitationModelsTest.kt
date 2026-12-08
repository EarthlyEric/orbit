package dev.orbit.selfhosted.core.invitation

import dev.orbit.selfhosted.core.auth.AuthTransportException
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class InvitationModelsTest {
    @Test
    fun parsesMetadataAndDerivesStatus() {
        val invitation = parseRegistrationInvitation(JSONObject(metadata()))

        assertEquals(INVITATION_ID, invitation.id)
        assertEquals(0, invitation.useCount)
        assertNull(invitation.revokedAtMillis)
        assertEquals(InvitationStatus.ACTIVE, invitation.status(invitation.createdAtMillis))
        assertEquals(InvitationStatus.EXPIRED, invitation.status(invitation.expiresAtMillis))
        assertEquals(
            InvitationStatus.REVOKED,
            parseRegistrationInvitation(JSONObject(metadata(revokedAt = "\"2026-12-02T00:00:00Z\"")))
                .status(0),
        )
        assertEquals(
            InvitationStatus.USED,
            parseRegistrationInvitation(
                JSONObject(metadata(useCount = 1, consumedAt = "\"2026-12-02T00:00:00Z\"")),
            ).status(0),
        )
    }

    @Test
    fun listedMetadataMustNeverCarryCodeOrUnknownFields() {
        val withCode = JSONObject(metadata()).put("code", CODE)
        val extra = JSONObject(metadata()).put("email", "person@example.invalid")

        assertThrows(AuthTransportException::class.java) { parseRegistrationInvitation(withCode) }
        assertThrows(AuthTransportException::class.java) { parseRegistrationInvitation(extra) }
        assertThrows(AuthTransportException::class.java) {
            parseRegistrationInvitation(JSONObject(metadata()).put("max_uses", 5))
        }
        assertThrows(AuthTransportException::class.java) {
            parseRegistrationInvitation(JSONObject(metadata()).put("id", "NOT-A-UUID"))
        }
    }

    @Test
    fun createdInvitationRequiresOpaqueCode() {
        val created = parseCreatedRegistrationInvitation(JSONObject(metadata()).put("code", CODE))
        assertEquals(CODE, created.code)

        assertThrows(AuthTransportException::class.java) {
            parseCreatedRegistrationInvitation(JSONObject(metadata()))
        }
        assertThrows(AuthTransportException::class.java) {
            parseCreatedRegistrationInvitation(JSONObject(metadata()).put("code", "short"))
        }
    }

    @Test
    fun inviteLinkMatchesServerPagePayloadFormat() {
        val link = orbitInviteLink("https://orbit.example.invalid/orbit", INSTANCE_ID, CODE)

        assertEquals(
            "orbit://invite?server=https%3A%2F%2Forbit.example.invalid%2Forbit" +
                "&instance_id=$INSTANCE_ID&code=$CODE",
            link,
        )
        assertThrows(IllegalArgumentException::class.java) {
            orbitInviteLink("http://orbit.example.invalid", INSTANCE_ID, CODE)
        }
        assertThrows(IllegalArgumentException::class.java) {
            orbitInviteLink("https://orbit.example.invalid", INSTANCE_ID, "bad code&x=1")
        }
    }

    private fun metadata(
        useCount: Int = 0,
        revokedAt: String = "null",
        consumedAt: String = "null",
    ) = """
        {"id":"$INVITATION_ID","creator_id":"$CREATOR_ID",
         "created_at":"2026-12-01T00:00:00Z","expires_at":"2026-12-08T00:00:00Z",
         "max_uses":1,"use_count":$useCount,"revoked_at":$revokedAt,"consumed_at":$consumedAt}
    """.trimIndent()

    private companion object {
        const val INSTANCE_ID = "c72afe01-00b0-4000-8000-000000000001"
        const val INVITATION_ID = "00000000-0000-4000-8000-000000000031"
        const val CREATOR_ID = "00000000-0000-4000-8000-000000000001"
        const val CODE = "SyntheticInviteCode_Ab"
    }
}
