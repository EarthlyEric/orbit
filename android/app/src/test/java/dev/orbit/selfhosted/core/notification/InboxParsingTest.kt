package dev.orbit.selfhosted.core.notification

import dev.orbit.selfhosted.core.FakeHttpConnection
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.location.HttpLocationRemote
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class InboxParsingTest {
    private val server = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid",
        apiBasePath = "/api/v1",
    )
    private val token = "A".repeat(43)

    private fun inbox(item: String): List<InboxItem> {
        val remote = HttpLocationRemote { url -> FakeHttpConnection(url, 200, """{"items":[$item]}""") }
        return remote.inbox(remote.beginNotificationOperation(server), token)
    }

    private fun item(kind: String, extra: String = "") =
        """{"id":"$ID","kind":"$kind","created_at":"2026-12-08T10:00:00Z"$extra}"""

    @Test
    fun parsesPasswordResetNoticesWithTheirSubject() {
        val own = inbox(item("password_reset")).single()
        assertEquals(KIND_PASSWORD_RESET, own.kind)
        assertNull(own.subjectUserId)

        for (kind in listOf(KIND_VIEWER_PASSWORD_RESET, KIND_VIEWER_PASSWORD_RESET_PAUSED)) {
            val sharer = inbox(item(kind, ""","subject_user_id":"$SUBJECT"""")).single()
            assertEquals(kind, sharer.kind)
            assertEquals(SUBJECT, sharer.subjectUserId)
        }
    }

    @Test
    fun rejectsMalformedPasswordResetNotices() {
        listOf(
            item(KIND_VIEWER_PASSWORD_RESET),
            item(KIND_VIEWER_PASSWORD_RESET_PAUSED, ""","subject_user_id":"not-a-uuid""""),
            item(KIND_PASSWORD_RESET, ""","subject_user_id":"$SUBJECT""""),
            item(KIND_PASSWORD_RESET, ""","place_alias":"Home""""),
            item("quick_message", ""","message_key":"need_help","subject_user_id":"$SUBJECT""""),
            item("unknown_kind"),
        ).forEach { body ->
            assertThrows(AuthTransportException::class.java) { inbox(body) }
        }
    }

    private companion object {
        const val ID = "0f6e2b3a-1c4d-4e5f-8a9b-0c1d2e3f4a5b"
        const val SUBJECT = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b"
    }
}
