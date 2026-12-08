package dev.orbit.selfhosted.core.auth

import android.content.Context
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class AndroidKeystoreTokenStoreTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val store = AndroidKeystoreTokenStore(context)

    @Test
    fun ciphertextIsScopedAndLogoutRemovesTheRecord() {
        val scope = AuthScope(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            canonicalBaseUrl = "https://orbit.example.invalid/orbit",
            userId = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
            deviceId = UUID.randomUUID().toString(),
        )
        val session = StoredAuthSession(
            accessToken = "A".repeat(43),
            refreshToken = "B".repeat(43),
            accessExpiresAtMillis = 2_000_000_000_000,
            refreshExpiresAtMillis = 2_002_592_000_000,
        )
        try {
            store.save(scope, session)
            store.activate(scope)

            assertEquals(scope.userId, store.activeUserId(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId))
            assertEquals(session, store.read(scope))
            assertNull(store.read(scope.copy(instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2")))
            val persisted = context.getSharedPreferences(
                AndroidKeystoreTokenStore.PREFERENCES,
                Context.MODE_PRIVATE,
            ).all.values.joinToString("|")
            assertFalse(persisted.contains(session.accessToken))
            assertFalse(persisted.contains(session.refreshToken))

            store.clear(scope)
            store.clearActive(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
            assertNull(store.read(scope))
            assertNull(store.activeUserId(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId))
        } finally {
            runCatching { store.clear(scope) }
            runCatching { store.clearActive(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId) }
        }
    }

    @Test
    fun activationReplacesOnlyTheSameInstanceAccount() {
        val first = AuthScope(
            "c72afe01-00b0-4000-8000-000000000001",
            "https://orbit.example.invalid",
            "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
            UUID.randomUUID().toString(),
        )
        val secondInstance = first.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            canonicalBaseUrl = "https://other.example.invalid",
        )
        val session = StoredAuthSession("A".repeat(43), "B".repeat(43), 2_000_000_000_000, 2_002_592_000_000)
        try {
            store.save(first, session)
            store.activate(first)
            store.save(secondInstance, session.copy(accessToken = "C".repeat(43), refreshToken = "D".repeat(43)))
            store.activate(secondInstance)

            assertEquals(first.userId, store.activeUserId(first.instanceId, first.canonicalBaseUrl, first.deviceId))
            assertEquals(
                secondInstance.userId,
                store.activeUserId(secondInstance.instanceId, secondInstance.canonicalBaseUrl, secondInstance.deviceId),
            )
            assertTrue(store.read(first) != null)
            assertTrue(store.read(secondInstance) != null)
        } finally {
            runCatching { store.clear(first) }
            runCatching { store.clearActive(first.instanceId, first.canonicalBaseUrl, first.deviceId) }
            runCatching { store.clear(secondInstance) }
            runCatching {
                store.clearActive(
                    secondInstance.instanceId,
                    secondInstance.canonicalBaseUrl,
                    secondInstance.deviceId,
                )
            }
        }
    }
}
