package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.time.Instant
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class HttpLocationRemoteProtocolTest {
    @Test
    fun ingestSendsOnlyLocationSampleWithScopedBearerAndNoStore() {
        val sample = LocationSampleFactory.create(
            fix = LocationFix(
                recordedAtMillis = NOW - 5_000,
                latitude = 25.033,
                longitude = 121.5654,
                accuracyMeters = 7f,
                speedMetersPerSecond = 3.2f,
                speedAccuracyMetersPerSecond = 2f,
                isMock = false,
            ),
            deviceId = DEVICE_ID,
            nowMillis = NOW,
            batterySharingEnabled = false,
            eventId = EVENT_ID,
        )!!
        lateinit var connection: RecordingConnection
        val remote = HttpLocationRemote { url ->
            RecordingConnection(
                url = url,
                status = 202,
                headers = noStoreHeaders,
                body = """{"event_id":"$EVENT_ID","received_at":"2026-11-24T00:00:00Z"}""",
            ).also { connection = it }
        }

        val receipt = remote.ingest(
            remote.beginOperation(SERVER),
            ACCESS_TOKEN,
            sample,
        )

        assertEquals(EVENT_ID, receipt.eventId)
        assertEquals(Instant.parse("2026-11-24T00:00:00Z"), receipt.receivedAt)
        assertEquals("https://orbit.example.invalid/prefix/api/v1/locations", connection.url.toString())
        assertEquals("POST", connection.requestMethod)
        assertFalse(connection.instanceFollowRedirects)
        assertEquals("Bearer $ACCESS_TOKEN", connection.getRequestProperty("Authorization"))
        assertEquals("no-store", connection.getRequestProperty("Cache-Control"))
        val json = JSONObject(connection.requestBytes().toString(Charsets.UTF_8))
        assertEquals(EVENT_ID, json.getString("client_event_id"))
        assertEquals(DEVICE_ID, json.getString("device_id"))
        assertFalse(json.has("owner_id"))
        assertFalse(json.has("user_id"))
        assertFalse(json.has("installation_id"))
        assertEquals(3.2, json.getDouble("speed_mps"), 0.0001)
        assertTrue(connection.disconnected)
    }

    @Test
    fun ownLatestAcceptsNullAndFriendsLatestParsesSafeMotionFields() {
        val responses = ArrayDeque(
            listOf(
                "null",
                """{"items":[{"owner_id":"$OWNER_ID","lat":25.033,"lon":121.5654,"accuracy_m":8.0,"recorded_at":"2026-11-24T00:00:00Z","freshness":"fresh","motion_state":"moving","last_reported_at":"2026-11-24T00:00:02Z","speed_kph":14.5,"battery_pct":71,"is_charging":true,"current_place":{"id":"$PLACE_ID","name":"Synthetic Home","icon_key":"home"}}]}""",
            ),
        )
        val remote = HttpLocationRemote { url ->
            RecordingConnection(url, 200, noStoreHeaders, responses.removeFirst())
        }

        assertNull(remote.ownLatest(remote.beginOperation(SERVER), ACCESS_TOKEN))
        val friend = remote.friendsLatest(remote.beginOperation(SERVER), ACCESS_TOKEN).single()
        assertEquals(OWNER_ID, friend.ownerId)
        assertEquals(LocationFreshness.FRESH, friend.freshness)
        assertEquals(LocationMotionState.MOVING, friend.motionState)
        assertEquals(14.5, friend.speedKph!!, 0.0001)
        assertEquals(71, friend.batteryPercent)
        assertEquals(true, friend.isCharging)
        assertEquals(
            PlaceSummary(PLACE_ID, "Synthetic Home", "home"),
            friend.currentPlace,
        )
    }

    @Test
    fun suppressesStalePlaceAndRejectsMalformedPlaceOrLocations() {
        fun remote(body: String) = HttpLocationRemote { url ->
            RecordingConnection(url, 200, noStoreHeaders, body)
        }
        val withPlace =
            """{"owner_id":"$OWNER_ID","lat":25.033,"lon":121.5654,"accuracy_m":8.0,"recorded_at":"2026-11-24T00:00:00Z","freshness":"fresh","motion_state":"unknown","last_reported_at":"2026-11-24T00:00:02Z","speed_kph":null,"current_place":{"id":"$EVENT_ID","name":"Private","icon_key":"home"}}"""
        val placeRemote = remote("""{"items":[$withPlace]}""")
        assertEquals(
            PlaceSummary(EVENT_ID, "Private", "home"),
            placeRemote.friendsLatest(placeRemote.beginOperation(SERVER), ACCESS_TOKEN).single().currentPlace,
        )

        val stalePlace = withPlace.replace("\"fresh\"", "\"delayed\"")
        val staleRemote = remote("""{"items":[$stalePlace]}""")
        assertNull(staleRemote.friendsLatest(staleRemote.beginOperation(SERVER), ACCESS_TOKEN).single().currentPlace)

        val placeWithExtraGeometry = withPlace.replace(
            "\"icon_key\":\"home\"}",
            "\"icon_key\":\"home\",\"radius_m\":100}",
        )
        val malformedPlaceRemote = remote("""{"items":[$placeWithExtraGeometry]}""")
        assertThrows(AuthTransportException::class.java) {
            malformedPlaceRemote.friendsLatest(malformedPlaceRemote.beginOperation(SERVER), ACCESS_TOKEN)
        }

        val invalidCoordinate =
            """{"owner_id":"$OWNER_ID","lat":91,"lon":121.5654,"accuracy_m":8.0,"recorded_at":"2026-11-24T00:00:00Z","freshness":"fresh","motion_state":"unknown","last_reported_at":"2026-11-24T00:00:02Z","speed_kph":null,"current_place":null}"""
        val invalidRemote = remote("""{"items":[$invalidCoordinate]}""")
        assertThrows(AuthTransportException::class.java) {
            invalidRemote.friendsLatest(invalidRemote.beginOperation(SERVER), ACCESS_TOKEN)
        }
        assertThrows(IllegalArgumentException::class.java) {
            HttpLocationRemote().buildUrl(SERVER.copy(baseUrl = "http://orbit.example.invalid"), "/locations")
        }
        assertThrows(IllegalArgumentException::class.java) {
            HttpLocationRemote().buildUrl(SERVER, "/locations?owner_id=$OWNER_ID")
        }
    }

    @Test
    fun mapsUnauthorizedRateLimitRedirectAndMissingNoStore() {
        fun remote(status: Int, headers: Map<String, String>) = HttpLocationRemote { url ->
            RecordingConnection(url, status, headers, "{}")
        }
        assertThrows(AuthUnauthorizedException::class.java) {
            remote(401, noStoreHeaders).ownLatest(remote(401, noStoreHeaders).beginOperation(SERVER), ACCESS_TOKEN)
        }
        assertThrows(AuthRateLimitedException::class.java) {
            val limited = remote(429, noStoreHeaders)
            limited.ownLatest(limited.beginOperation(SERVER), ACCESS_TOKEN)
        }
        assertThrows(AuthRedirectRejectedException::class.java) {
            val redirect = remote(302, noStoreHeaders)
            redirect.ownLatest(redirect.beginOperation(SERVER), ACCESS_TOKEN)
        }
        assertThrows(AuthTransportException::class.java) {
            val noStore = remote(200, emptyMap())
            noStore.ownLatest(noStore.beginOperation(SERVER), ACCESS_TOKEN)
        }
    }

    @Test
    fun m5RoutesAreExplicitlyAllowedAndInboxQueryIsBounded() {
        val remote = HttpLocationRemote()
        val paths = listOf(
            "/places",
            "/places/$PLACE_ID",
            "/users/$OWNER_ID/geofence-options",
            "/users/$OWNER_ID/geofence-subscriptions",
            "/users/$OWNER_ID/geofence-subscriptions/$PLACE_ID",
            "/notifications",
            "/notifications/$EVENT_ID/read",
            "/sos",
            "/sos/$EVENT_ID",
            "/friends/$OWNER_ID/quick-messages",
        )
        paths.forEach { path ->
            assertEquals(
                "https://orbit.example.invalid/prefix/api/v1$path",
                remote.buildUrl(SERVER, path).toString(),
            )
        }
        assertEquals(
            "limit=50",
            remote.buildUrl(SERVER, "/notifications", listOf("limit" to "50")).query,
        )
        assertThrows(IllegalArgumentException::class.java) {
            remote.buildUrl(SERVER, "/notifications", listOf("limit" to "51"))
        }
        assertThrows(IllegalArgumentException::class.java) {
            remote.buildUrl(SERVER, "/notifications", listOf("owner_id" to OWNER_ID))
        }
        assertThrows(IllegalArgumentException::class.java) {
            remote.buildUrl(SERVER, "/places/../notifications")
        }
        assertThrows(IllegalArgumentException::class.java) {
            remote.buildUrl(SERVER, "/places/${PLACE_ID.uppercase()}")
        }

        lateinit var connection: RecordingConnection
        val inboxRemote = HttpLocationRemote { url ->
            RecordingConnection(url, 200, noStoreHeaders, """{"items":[]}""").also { connection = it }
        }
        assertTrue(inboxRemote.inbox(inboxRemote.beginNotificationOperation(SERVER), ACCESS_TOKEN).isEmpty())
        assertEquals("https://orbit.example.invalid/prefix/api/v1/notifications?limit=50", connection.url.toString())
        assertEquals("Bearer $ACCESS_TOKEN", connection.getRequestProperty("Authorization"))
        assertEquals("no-store", connection.getRequestProperty("Cache-Control"))
    }

    private class RecordingConnection(
        url: URL,
        private val status: Int,
        private val headers: Map<String, String>,
        private val body: String,
    ) : HttpURLConnection(url) {
        private val output = ByteArrayOutputStream()
        var disconnected = false
            private set

        override fun connect() {
            connected = true
        }

        override fun disconnect() {
            disconnected = true
        }

        override fun usingProxy(): Boolean = false
        override fun getResponseCode(): Int = status
        override fun getHeaderField(name: String): String? =
            headers.entries.firstOrNull { it.key.equals(name, ignoreCase = true) }?.value

        override fun getInputStream(): InputStream = ByteArrayInputStream(body.toByteArray(Charsets.UTF_8))
        override fun getOutputStream(): OutputStream = output

        fun requestBytes(): ByteArray = output.toByteArray()
    }

    private companion object {
        val SERVER = AuthServerContext(
            instanceId = "c72afe01-00b0-4000-8000-000000000001",
            baseUrl = "https://orbit.example.invalid/prefix",
            apiBasePath = "/api/v1",
        )
        val noStoreHeaders = mapOf("Cache-Control" to "private, no-store")
        val ACCESS_TOKEN = "A".repeat(43)
        const val DEVICE_ID = "123e4567-e89b-42d3-a456-426614174000"
        const val EVENT_ID = "223e4567-e89b-42d3-a456-426614174000"
        const val OWNER_ID = "323e4567-e89b-42d3-a456-426614174000"
        const val PLACE_ID = "423e4567-e89b-42d3-a456-426614174001"
        const val NOW = 1_800_000_000_000L
    }
}
