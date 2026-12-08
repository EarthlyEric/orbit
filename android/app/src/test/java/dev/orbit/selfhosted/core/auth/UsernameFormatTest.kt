package dev.orbit.selfhosted.core.auth

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class UsernameFormatTest {
    @Test
    fun acceptsServerUsernameFormatAfterTrimAndLowercase() {
        listOf("abc", " Alice.Wu ", "user_01", "a-b", "a".repeat(32)).forEach {
            assertTrue(it, isValidUsername(it))
        }
    }

    @Test
    fun rejectsEmailsUnicodeAndMalformedNames() {
        listOf(
            "", "ab", "a".repeat(33), "-abc", "abc-", "a..b", "a._b",
            "has space", "person@example.invalid", "ålice", "аlice",
        ).forEach {
            assertFalse(it, isValidUsername(it))
        }
    }
}
