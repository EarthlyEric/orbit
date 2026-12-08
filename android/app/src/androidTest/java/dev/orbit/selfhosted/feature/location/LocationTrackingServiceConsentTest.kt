package dev.orbit.selfhosted.feature.location

import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import android.content.Context
import dev.orbit.selfhosted.core.auth.AuthServerContext
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LocationTrackingServiceConsentTest {
    @Test
    fun consentIsIsolatedByInstanceServerAndUserAndCanBeRevoked() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val serverA = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://a.example.invalid/orbit",
            apiBasePath = "/api/v1",
        )
        val serverB = serverA.copy(
            instanceId = "c72afe01-00b0-4000-8000-000000000002",
        )
        val otherUrl = serverA.copy(baseUrl = "https://b.example.invalid/orbit")

        LocationTrackingService.setLocationConsent(context, serverA, USER_A, false)
        LocationTrackingService.setLocationConsent(context, serverB, USER_A, false)
        LocationTrackingService.setLocationConsent(context, otherUrl, USER_A, false)
        LocationTrackingService.setLocationConsent(context, serverA, USER_B, false)

        LocationTrackingService.setLocationConsent(context, serverA, USER_A, true)
        assertTrue(LocationTrackingService.hasLocationConsent(context, serverA, USER_A))
        assertFalse(LocationTrackingService.hasLocationConsent(context, serverB, USER_A))
        assertFalse(LocationTrackingService.hasLocationConsent(context, otherUrl, USER_A))
        assertFalse(LocationTrackingService.hasLocationConsent(context, serverA, USER_B))

        LocationTrackingService.setLocationConsent(context, serverA, USER_A, false)
        assertFalse(LocationTrackingService.hasLocationConsent(context, serverA, USER_A))
    }

    private companion object {
        const val USER_A = "d9876a1c-18a0-4bca-85c2-123456789abc"
        const val USER_B = "e9876a1c-18a0-4bca-85c2-123456789abc"
    }
}
