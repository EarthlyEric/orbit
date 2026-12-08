package dev.orbit.selfhosted.core.location

import android.content.Context
import androidx.test.platform.app.InstrumentationRegistry
import java.security.MessageDigest
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Test

class EncryptedLocationQueueStoreTest {
    private val context: Context
        get() = InstrumentationRegistry.getInstrumentation().targetContext

    @Test
    fun queueCiphertextDoesNotExposeCoordinatesAndIsScopedAcrossInstances() {
        val store = EncryptedLocationQueueStore(context)
        val scope = newScope()
        val otherInstance = scope.copy(instanceId = UUID.randomUUID().toString())
        val now = System.currentTimeMillis()
        store.clear(scope)
        try {
            val sample = sample(scope.deviceId, now)
            store.enqueue(scope, sample, now)

            val preferences = context.getSharedPreferences("orbit_location_queue_v1", Context.MODE_PRIVATE)
            val ciphertext = preferences.getString(scopeKey(scope), null)
            assertFalse(ciphertext.isNullOrBlank())
            assertFalse(ciphertext!!.contains(sample.latitude.toString()))
            assertFalse(ciphertext.contains(sample.longitude.toString()))
            assertEquals(listOf(sample), store.read(scope, now))
            assertEquals(emptyList<LocationSample>(), store.read(otherInstance, now))
        } finally {
            store.clear(scope)
            store.clear(otherInstance)
        }
    }

    @Test
    fun queueCiphertextCannotBeMovedToAnotherScope() {
        val store = EncryptedLocationQueueStore(context)
        val original = newScope()
        val other = original.copy(userId = UUID.randomUUID().toString())
        val now = System.currentTimeMillis()
        val preferences = context.getSharedPreferences("orbit_location_queue_v1", Context.MODE_PRIVATE)
        store.clear(original)
        store.clear(other)
        try {
            store.enqueue(original, sample(original.deviceId, now), now)
            val ciphertext = preferences.getString(scopeKey(original), null)
            preferences.edit().putString(scopeKey(other), ciphertext).commit()

            assertThrows(LocationQueueException::class.java) {
                store.read(other, now)
            }
        } finally {
            store.clear(original)
            store.clear(other)
        }
    }

    @Test
    fun oldSamplesAreDiscardedAndQueueIsBounded() {
        val store = EncryptedLocationQueueStore(context)
        val scope = newScope()
        val now = System.currentTimeMillis()
        store.clear(scope)
        try {
            repeat(61) { index ->
                val eventId = UUID.randomUUID().toString()
                val fix = LocationFix(
                    recordedAtMillis = now - (60 - index) * 1_000L,
                    latitude = 25.0 + index / 10_000.0,
                    longitude = 121.0,
                    accuracyMeters = 5f,
                    speedMetersPerSecond = null,
                    speedAccuracyMetersPerSecond = null,
                    isMock = false,
                )
                val sample = LocationSampleFactory.create(
                    fix = fix,
                    deviceId = scope.deviceId,
                    nowMillis = now,
                    batterySharingEnabled = false,
                    eventId = eventId,
                )!!
                store.enqueue(scope, sample, now)
            }
            val bounded = store.read(scope, now)
            assertEquals(60, bounded.size)
            assertEquals(now, bounded.last().recordedAt.toEpochMilli())
            assertEquals(emptyList<LocationSample>(), store.read(scope, now + 15 * 60 * 1000L + 1))
        } finally {
            store.clear(scope)
        }
    }

    private fun newScope() = LocationQueueScope(
        instanceId = UUID.randomUUID().toString(),
        baseUrl = "https://orbit.example.invalid/server",
        userId = UUID.randomUUID().toString(),
        deviceId = UUID.randomUUID().toString(),
    )

    private fun sample(deviceId: String, now: Long): LocationSample =
        LocationSampleFactory.create(
            fix = LocationFix(
                recordedAtMillis = now - 1_000,
                latitude = 25.033,
                longitude = 121.5654,
                accuracyMeters = 8f,
                speedMetersPerSecond = null,
                speedAccuracyMetersPerSecond = null,
                isMock = false,
            ),
            deviceId = deviceId,
            nowMillis = now,
            batterySharingEnabled = false,
        )!!

    private fun scopeKey(scope: LocationQueueScope): String =
        MessageDigest.getInstance("SHA-256")
            .digest(scope.canonicalValue().toByteArray(Charsets.UTF_8))
            .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }
}
