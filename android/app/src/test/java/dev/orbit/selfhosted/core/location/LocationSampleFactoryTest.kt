package dev.orbit.selfhosted.core.location

import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertNotNull
import org.junit.Test

class LocationSampleFactoryTest {
    @Test
    fun onlyReliablePlatformSpeedIsUploadedAndBatteryIsOptIn() {
        val sample = LocationSampleFactory.create(
            fix = validFix(speed = 3.2f, speedAccuracy = 2.0f, battery = 71, charging = true),
            deviceId = DEVICE_ID,
            nowMillis = NOW,
            batterySharingEnabled = false,
            eventId = EVENT_ID,
        )

        assertNotNull(sample)
        assertEquals(3.2, sample!!.speedMetersPerSecond!!, 0.0001)
        assertEquals(2.0, sample.speedAccuracyMetersPerSecond!!, 0.0001)
        assertNull(sample.batteryPercent)
        assertNull(sample.isCharging)
        assertEquals(Instant.ofEpochMilli(NOW - 10_000), sample.recordedAt)
    }

    @Test
    fun missingOrUntrustedSpeedIsUnknownRatherThanZero() {
        val noSpeed = LocationSampleFactory.create(
            validFix(speed = null, speedAccuracy = null),
            DEVICE_ID,
            NOW,
            batterySharingEnabled = true,
            eventId = EVENT_ID,
        )
        val inaccurate = LocationSampleFactory.create(
            validFix(speed = 0f, speedAccuracy = 5.1f),
            DEVICE_ID,
            NOW,
            batterySharingEnabled = true,
            eventId = EVENT_ID,
        )

        assertNull(noSpeed!!.speedMetersPerSecond)
        assertNull(noSpeed.speedAccuracyMetersPerSecond)
        assertNull(inaccurate!!.speedMetersPerSecond)
        assertNull(inaccurate.speedAccuracyMetersPerSecond)
    }

    @Test
    fun rejectsMockOldFutureAndInvalidCoordinatesWithoutDerivingSpeed() {
        val mock = validFix(isMock = true)
        val old = validFix(recordedAtMillis = NOW - LocationSampleFactory.MAX_QUEUE_SAMPLE_AGE_MILLIS - 1)
        val future = validFix(recordedAtMillis = NOW + LocationSampleFactory.MAX_FUTURE_CLOCK_SKEW_MILLIS + 1)
        val outside = validFix(latitude = 91.0)
        val noPlatformSpeed = validFix(speed = null, speedAccuracy = null)

        assertNull(create(mock))
        assertNull(create(old))
        assertNull(create(future))
        assertNull(create(outside))
        assertNull(create(noPlatformSpeed)!!.speedMetersPerSecond)
    }

    @Test
    fun includesBatteryOnlyWhenDeviceOptInIsEnabled() {
        val enabled = LocationSampleFactory.create(
            validFix(battery = 71, charging = false),
            DEVICE_ID,
            NOW,
            batterySharingEnabled = true,
            eventId = EVENT_ID,
        )
        val invalidBattery = LocationSampleFactory.create(
            validFix(battery = 101, charging = true),
            DEVICE_ID,
            NOW,
            batterySharingEnabled = true,
            eventId = EVENT_ID,
        )

        assertEquals(71, enabled!!.batteryPercent)
        assertEquals(false, enabled.isCharging)
        assertNull(invalidBattery!!.batteryPercent)
        assertEquals(true, invalidBattery.isCharging)
    }

    private fun create(fix: LocationFix): LocationSample? =
        LocationSampleFactory.create(
            fix = fix,
            deviceId = DEVICE_ID,
            nowMillis = NOW,
            batterySharingEnabled = true,
            eventId = EVENT_ID,
        )

    private fun validFix(
        recordedAtMillis: Long = NOW - 10_000,
        latitude: Double = 25.033,
        longitude: Double = 121.5654,
        accuracy: Float = 8f,
        speed: Float? = null,
        speedAccuracy: Float? = null,
        isMock: Boolean = false,
        battery: Int? = null,
        charging: Boolean? = null,
    ) = LocationFix(
        recordedAtMillis = recordedAtMillis,
        latitude = latitude,
        longitude = longitude,
        accuracyMeters = accuracy,
        speedMetersPerSecond = speed,
        speedAccuracyMetersPerSecond = speedAccuracy,
        isMock = isMock,
        batteryPercent = battery,
        isCharging = charging,
    )

    private companion object {
        const val DEVICE_ID = "123e4567-e89b-42d3-a456-426614174000"
        const val EVENT_ID = "223e4567-e89b-42d3-a456-426614174000"
        const val NOW = 1_800_000_000_000L
    }
}
