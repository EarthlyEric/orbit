package dev.orbit.selfhosted.core.location

import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRedirectRejectedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthTransportException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.notification.InboxItem
import dev.orbit.selfhosted.core.notification.NotificationRemote
import dev.orbit.selfhosted.core.notification.SosReceipt
import dev.orbit.selfhosted.core.notification.SosRecipient
import dev.orbit.selfhosted.core.place.GeofenceOption
import dev.orbit.selfhosted.core.place.GeofenceSubscription
import dev.orbit.selfhosted.core.place.OwnedPlace
import dev.orbit.selfhosted.core.place.PlaceInput
import dev.orbit.selfhosted.core.place.PlaceRemote
import dev.orbit.selfhosted.core.place.PlaceUpdate
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.net.URLEncoder
import java.nio.charset.StandardCharsets
import java.time.Instant
import java.util.Locale
import java.util.UUID
import java.util.concurrent.CancellationException
import org.json.JSONArray
import org.json.JSONObject
import org.json.JSONTokener

class HttpLocationRemote(
    private val connectionFactory: (URL) -> HttpURLConnection = { it.openConnection() as HttpURLConnection },
) : LocationRemote, LocationHistoryRemote, PlaceRemote, NotificationRemote {
    private val requestLock = Any()
    private val activeConnections = mutableMapOf<AuthServerContext, MutableSet<HttpURLConnection>>()
    private val requestGenerations = mutableMapOf<AuthServerContext, Long>()

    override fun beginOperation(context: AuthServerContext): LocationRemoteOperation =
        synchronized(requestLock) {
            LocationRemoteOperation(context, requestGenerations[context] ?: 0L)
        }

    override fun cancel(context: AuthServerContext) {
        val connections = synchronized(requestLock) {
            requestGenerations[context] = (requestGenerations[context] ?: 0L) + 1L
            activeConnections[context]?.toList().orEmpty()
        }
        connections.forEach { connection -> runCatching { connection.disconnect() } }
    }

    override fun ingest(
        operation: LocationRemoteOperation,
        accessToken: String,
        sample: LocationSample,
    ): LocationIngestReceipt {
        require(OPAQUE_TOKEN.matches(accessToken))
        requireUuid(sample.clientEventId)
        requireUuid(sample.deviceId)
        val body = JSONObject()
            .put("client_event_id", sample.clientEventId)
            .put("device_id", sample.deviceId)
            .put("recorded_at", sample.recordedAt.toString())
            .put("lat", sample.latitude)
            .put("lon", sample.longitude)
            .put("accuracy_m", sample.accuracyMeters)
        sample.speedMetersPerSecond?.let { body.put("speed_mps", it) }
        sample.speedAccuracyMetersPerSecond?.let { body.put("speed_accuracy_mps", it) }
        sample.batteryPercent?.let { body.put("battery_pct", it) }
        sample.isCharging?.let { body.put("is_charging", it) }
        return parseReceipt(request(operation, "/locations", "POST", accessToken, body))
    }

    override fun ownLatest(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): VisibleLocation? {
        val response = request(operation, "/locations/me/latest", "GET", accessToken)
        return if (response === JSON_NULL) null else parseVisibleLocation(response as JSONObject)
    }

    override fun friendsLatest(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): List<VisibleLocation> {
        val response = request(operation, "/locations/friends/latest", "GET", accessToken) as? JSONObject
            ?: throw AuthTransportException()
        val items = response.optJSONArray("items") ?: throw AuthTransportException()
        return buildList {
            for (index in 0 until items.length()) {
                add(parseVisibleLocation(items.optJSONObject(index) ?: throw AuthTransportException()))
            }
        }
    }

    override fun beginHistoryOperation(context: AuthServerContext): LocationRemoteOperation =
        beginOperation(context)

    override fun cancelHistory(context: AuthServerContext) = cancel(context)

    override fun historyPreferences(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): LocationHistoryPreferences =
        parseHistoryPreferences(request(operation, "/me/location-history/preferences", "GET", accessToken))

    override fun updateHistoryPreferences(
        operation: LocationRemoteOperation,
        accessToken: String,
        enabled: Boolean,
        retentionDays: Int,
    ): LocationHistoryPreferences {
        val body = JSONObject()
            .put("enabled", enabled)
            .put("retention_days", retentionDays)
        return parseHistoryPreferences(
            request(operation, "/me/location-history/preferences", "PUT", accessToken, body),
        )
    }

    override fun historyTrips(
        operation: LocationRemoteOperation,
        accessToken: String,
        from: Instant,
        to: Instant,
        limit: Int,
        cursor: String?,
    ): LocationHistoryTripPage {
        val query = buildList {
            add("from" to from.toString())
            add("to" to to.toString())
            add("limit" to limit.toString())
            cursor?.let { add("cursor" to it) }
        }
        return parseHistoryTripPage(
            request(operation, "/me/location-history", "GET", accessToken, queryParameters = query),
        )
    }

    override fun historyRoute(
        operation: LocationRemoteOperation,
        accessToken: String,
        tripId: String,
        limit: Int,
        cursor: String?,
    ): LocationHistoryRoutePage {
        requireUuid(tripId)
        val query = buildList {
            add("limit" to limit.toString())
            cursor?.let { add("cursor" to it) }
        }
        return parseHistoryRoutePage(
            request(
                operation,
                "/me/location-history/$tripId/route",
                "GET",
                accessToken,
                queryParameters = query,
            ),
        )
    }

    override fun clearHistory(operation: LocationRemoteOperation, accessToken: String) {
        val result = request(operation, "/me/location-history", "DELETE", accessToken)
        if (result !== JSON_NULL) throw AuthTransportException()
    }

    override fun beginPlaceOperation(context: AuthServerContext): LocationRemoteOperation =
        beginOperation(context)

    override fun cancelPlace(context: AuthServerContext) = cancel(context)

    override fun listOwnedPlaces(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): List<OwnedPlace> = parseItems(request(operation, "/places", "GET", accessToken), 100, ::parseOwnedPlace)

    override fun createPlace(
        operation: LocationRemoteOperation,
        accessToken: String,
        input: PlaceInput,
    ): OwnedPlace {
        val body = JSONObject()
            .put("name", input.name)
            .put("icon_key", input.iconKey)
            .put("lat", input.latitude)
            .put("lon", input.longitude)
            .put("radius_m", input.radiusMeters)
            .put("priority", input.priority)
            .put("enabled", input.enabled)
        return parseOwnedPlace(request(operation, "/places", "POST", accessToken, body))
    }

    override fun updatePlace(
        operation: LocationRemoteOperation,
        accessToken: String,
        placeId: String,
        update: PlaceUpdate,
    ): OwnedPlace {
        requireUuid(placeId)
        if ((update.latitude == null) != (update.longitude == null)) throw AuthTransportException()
        val body = JSONObject()
        update.name?.let { body.put("name", it) }
        update.iconKey?.let { body.put("icon_key", it) }
        update.latitude?.let { body.put("lat", it) }
        update.longitude?.let { body.put("lon", it) }
        update.radiusMeters?.let { body.put("radius_m", it) }
        update.priority?.let { body.put("priority", it) }
        update.enabled?.let { body.put("enabled", it) }
        if (body.length() == 0) throw AuthTransportException()
        return parseOwnedPlace(request(operation, "/places/$placeId", "PATCH", accessToken, body))
    }

    override fun deletePlace(
        operation: LocationRemoteOperation,
        accessToken: String,
        placeId: String,
    ) {
        requireUuid(placeId)
        if (request(operation, "/places/$placeId", "DELETE", accessToken) !== JSON_NULL) {
            throw AuthTransportException()
        }
    }

    override fun geofenceOptions(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
    ): List<GeofenceOption> {
        requireUuid(ownerId)
        return parseItems(
            request(operation, "/users/$ownerId/geofence-options", "GET", accessToken),
            100,
        ) { json ->
            requireExactKeys(json, setOf("place_id"))
            val placeId = json.optString("place_id")
            requireResponseUuid(placeId)
            GeofenceOption(placeId)
        }
    }

    override fun geofenceSubscriptions(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
    ): List<GeofenceSubscription> {
        requireUuid(ownerId)
        return parseItems(
            request(operation, "/users/$ownerId/geofence-subscriptions", "GET", accessToken),
            100,
            ::parseGeofenceSubscription,
        )
    }

    override fun setGeofenceSubscription(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
        placeId: String,
        alias: String,
        enabled: Boolean,
    ): GeofenceSubscription {
        requireUuid(ownerId)
        requireUuid(placeId)
        val body = JSONObject().put("alias", alias).put("enabled", enabled)
        return parseGeofenceSubscription(
            request(
                operation,
                "/users/$ownerId/geofence-subscriptions/$placeId",
                "PUT",
                accessToken,
                body,
            ),
        )
    }

    override fun deleteGeofenceSubscription(
        operation: LocationRemoteOperation,
        accessToken: String,
        ownerId: String,
        placeId: String,
    ) {
        requireUuid(ownerId)
        requireUuid(placeId)
        if (request(operation, "/users/$ownerId/geofence-subscriptions/$placeId", "DELETE", accessToken) !== JSON_NULL) {
            throw AuthTransportException()
        }
    }

    override fun beginNotificationOperation(context: AuthServerContext): LocationRemoteOperation =
        beginOperation(context)

    override fun cancelNotifications(context: AuthServerContext) = cancel(context)

    override fun inbox(
        operation: LocationRemoteOperation,
        accessToken: String,
    ): List<InboxItem> = parseItems(
        request(
            operation,
            "/notifications",
            "GET",
            accessToken,
            queryParameters = listOf("limit" to "50"),
        ),
        50,
        ::parseInboxItem,
    )

    override fun markRead(
        operation: LocationRemoteOperation,
        accessToken: String,
        notificationId: String,
    ): InboxItem {
        requireUuid(notificationId)
        return parseInboxItem(
            request(operation, "/notifications/$notificationId/read", "POST", accessToken),
        )
    }

    override fun acknowledge(
        operation: LocationRemoteOperation,
        accessToken: String,
        notificationId: String,
    ) {
        requireUuid(notificationId)
        if (request(operation, "/notifications/$notificationId/ack", "POST", accessToken) !== JSON_NULL) {
            throw AuthTransportException()
        }
    }

    override fun sendSos(
        operation: LocationRemoteOperation,
        accessToken: String,
        recipientIds: List<String>,
        messageKey: String,
        confirmed: Boolean,
    ): SosReceipt {
        if (recipientIds.isEmpty() || recipientIds.size > 10 || !confirmed ||
            messageKey !in setOf("need_help", "please_call")
        ) {
            throw AuthTransportException()
        }
        val uniqueIds = recipientIds.map { id ->
            requireUuid(id)
            id
        }
        if (uniqueIds.toSet().size != uniqueIds.size) throw AuthTransportException()
        val body = JSONObject()
            .put("recipient_ids", JSONArray(uniqueIds))
            .put("message_key", messageKey)
            .put("confirmed", true)
        return parseSosReceipt(request(operation, "/sos", "POST", accessToken, body))
    }

    override fun sosStatus(
        operation: LocationRemoteOperation,
        accessToken: String,
        sosId: String,
    ): SosReceipt {
        requireUuid(sosId)
        return parseSosReceipt(request(operation, "/sos/$sosId", "GET", accessToken))
    }

    override fun sendQuickMessage(
        operation: LocationRemoteOperation,
        accessToken: String,
        recipientId: String,
        messageKey: String,
        confirmed: Boolean,
    ): InboxItem {
        requireUuid(recipientId)
        if (!confirmed || messageKey !in setOf("need_help", "please_call", "on_my_way", "are_you_ok")) {
            throw AuthTransportException()
        }
        val body = JSONObject().put("message_key", messageKey).put("confirmed", true)
        return parseInboxItem(
            request(operation, "/friends/$recipientId/quick-messages", "POST", accessToken, body),
        )
    }

    private fun request(
        operation: LocationRemoteOperation,
        path: String,
        method: String,
        accessToken: String,
        body: JSONObject? = null,
        queryParameters: List<Pair<String, String>> = emptyList(),
    ): Any {
        require(OPAQUE_TOKEN.matches(accessToken))
        val context = operation.context
        ensureCurrent(operation)
        val connection = connectionFactory(buildUrl(context, path, queryParameters))
        val registered = synchronized(requestLock) {
            if ((requestGenerations[context] ?: 0L) != operation.requestGeneration) {
                false
            } else {
                activeConnections.getOrPut(context) { mutableSetOf() }.add(connection)
                true
            }
        }
        if (!registered) {
            runCatching { connection.disconnect() }
            throw CancellationException("Server context changed")
        }

        try {
            ensureCurrent(operation, connection)
            connection.requestMethod = method
            connection.instanceFollowRedirects = false
            connection.connectTimeout = TIMEOUT_MILLIS
            connection.readTimeout = TIMEOUT_MILLIS
            connection.useCaches = false
            connection.setRequestProperty("Accept", "application/json")
            connection.setRequestProperty("Cache-Control", "no-store")
            connection.setRequestProperty("Authorization", "Bearer $accessToken")
            if (body != null) {
                val bytes = body.toString().toByteArray(Charsets.UTF_8)
                if (bytes.size > MAX_REQUEST_BYTES) throw AuthTransportException()
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/json; charset=utf-8")
                connection.outputStream.use { output -> output.write(bytes) }
            }
            val status = connection.responseCode
            ensureCurrent(operation, connection)
            if (status in 300..399) throw AuthRedirectRejectedException()
            requireNoStore(connection)
            when (status) {
                HttpURLConnection.HTTP_UNAUTHORIZED -> throw AuthUnauthorizedException()
                HttpURLConnection.HTTP_FORBIDDEN -> throw AuthForbiddenException()
                HTTP_TOO_MANY_REQUESTS -> throw AuthRateLimitedException()
                HTTP_REQUEST_TIMEOUT, HTTP_TOO_EARLY -> throw LocationTransientException()
            }
            if (status in 500..599) throw LocationTransientException()
            if (status !in 200..299) throw AuthTransportException()
            if (status == HttpURLConnection.HTTP_NO_CONTENT) return JSON_NULL
            val bytes = connection.inputStream.use(::readBounded)
            ensureCurrent(operation, connection)
            val parsed = JSONTokener(bytes.toString(Charsets.UTF_8)).nextValue()
            return when (parsed) {
                JSONObject.NULL -> JSON_NULL
                is JSONObject -> parsed
                else -> throw AuthTransportException()
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthUnauthorizedException) {
            throw error
        } catch (error: AuthForbiddenException) {
            throw error
        } catch (error: AuthRateLimitedException) {
            throw error
        } catch (error: AuthRedirectRejectedException) {
            throw error
        } catch (error: AuthTransportException) {
            throw error
        } catch (error: LocationTransientException) {
            throw error
        } catch (error: IOException) {
            if (!isCurrent(operation)) {
                throw CancellationException("Server context changed").also { it.initCause(error) }
            }
            throw LocationTransientException(error)
        } catch (error: Exception) {
            if (!isCurrent(operation)) {
                throw CancellationException("Server context changed").also { it.initCause(error) }
            }
            throw AuthTransportException()
        } finally {
            try {
                connection.disconnect()
            } finally {
                synchronized(requestLock) {
                    activeConnections[context]?.let { connections ->
                        connections.remove(connection)
                        if (connections.isEmpty()) activeConnections.remove(context)
                    }
                }
            }
        }
    }

    private fun parseReceipt(response: Any): LocationIngestReceipt {
        val json = response as? JSONObject ?: throw AuthTransportException()
        val eventId = json.getString("event_id")
        val receivedAt = parseInstant(json.getString("received_at"))
        requireResponseUuid(eventId)
        return LocationIngestReceipt(eventId, receivedAt)
    }

    private fun parseVisibleLocation(json: JSONObject): VisibleLocation {
        val ownerId = json.getString("owner_id")
        requireResponseUuid(ownerId)
        val latitude = requiredDouble(json, "lat")
        val longitude = requiredDouble(json, "lon")
        if (latitude !in -90.0..90.0 || longitude !in -180.0..180.0) {
            throw AuthTransportException()
        }
        val accuracy = requiredDouble(json, "accuracy_m")
        if (accuracy <= 0.0 || accuracy > LocationSampleFactory.MAX_ACCURACY_METERS) {
            throw AuthTransportException()
        }
        val freshness = when (json.getString("freshness")) {
            "fresh" -> LocationFreshness.FRESH
            "delayed" -> LocationFreshness.DELAYED
            "offline" -> LocationFreshness.OFFLINE
            else -> throw AuthTransportException()
        }
        val motion = when (json.getString("motion_state")) {
            "moving" -> LocationMotionState.MOVING
            "stationary" -> LocationMotionState.STATIONARY
            "unknown" -> LocationMotionState.UNKNOWN
            else -> throw AuthTransportException()
        }
        val speed = nullableDouble(json, "speed_kph")
        if (speed != null && speed !in 0.0..432.0) throw AuthTransportException()
        val batteryPercent = nullableInt(json, "battery_pct")
        if (batteryPercent != null && batteryPercent !in 0..100) throw AuthTransportException()
        val charging = nullableBoolean(json, "is_charging")
        val currentPlace = if (json.isNull("current_place")) {
            null
        } else {
            parseCurrentPlace(json.optJSONObject("current_place") ?: throw AuthTransportException())
                .takeIf { freshness == LocationFreshness.FRESH }
        }
        return VisibleLocation(
            ownerId = ownerId,
            latitude = latitude,
            longitude = longitude,
            accuracyMeters = accuracy,
            recordedAt = parseInstant(json.getString("recorded_at")),
            freshness = freshness,
            motionState = motion,
            lastReportedAt = parseInstant(json.getString("last_reported_at")),
            speedKph = speed,
            batteryPercent = batteryPercent,
            isCharging = charging,
            currentPlace = currentPlace,
        )
    }

    private fun parseCurrentPlace(json: JSONObject): PlaceSummary {
        requireExactKeys(json, setOf("id", "name", "icon_key"))
        val id = json.optString("id")
        requireResponseUuid(id)
        val name = json.optString("name")
        if (name.isBlank() || name.length > 80 || name.any { it.isISOControl() }) {
            throw AuthTransportException()
        }
        val iconKey = json.optString("icon_key")
        if (iconKey !in setOf("home", "work", "school", "custom")) {
            throw AuthTransportException()
        }
        return PlaceSummary(id = id, name = name, iconKey = iconKey)
    }

    private fun parseOwnedPlace(response: Any): OwnedPlace {
        val json = response as? JSONObject ?: throw AuthTransportException()
        requireExactKeys(
            json,
            setOf("id", "name", "icon_key", "lat", "lon", "radius_m", "priority", "enabled", "created_at", "updated_at"),
        )
        val id = json.optString("id")
        requireResponseUuid(id)
        val name = json.optString("name")
        if (name.isBlank() || name.length > 80 || name.any { it.isISOControl() }) {
            throw AuthTransportException()
        }
        val iconKey = json.optString("icon_key")
        if (iconKey !in setOf("home", "work", "school", "custom")) throw AuthTransportException()
        val latitude = requiredDouble(json, "lat")
        val longitude = requiredDouble(json, "lon")
        if (latitude !in -90.0..90.0 || longitude !in -180.0..180.0) {
            throw AuthTransportException()
        }
        val radius = json.optInt("radius_m", Int.MIN_VALUE)
        val priority = json.optInt("priority", Int.MIN_VALUE)
        if (radius !in 50..5000 || priority !in -100..100) throw AuthTransportException()
        val enabled = json.opt("enabled") as? Boolean ?: throw AuthTransportException()
        return OwnedPlace(
            id = id,
            name = name,
            iconKey = iconKey,
            latitude = latitude,
            longitude = longitude,
            radiusMeters = radius,
            priority = priority,
            enabled = enabled,
            createdAt = parseInstant(json.optString("created_at")),
            updatedAt = parseInstant(json.optString("updated_at")),
        )
    }

    private fun parseGeofenceSubscription(response: Any): GeofenceSubscription {
        val json = response as? JSONObject ?: throw AuthTransportException()
        requireExactKeys(json, setOf("place_id", "alias", "enabled", "updated_at"))
        val placeId = json.optString("place_id")
        requireResponseUuid(placeId)
        val alias = json.optString("alias")
        if (alias.isBlank() || alias.length > 80 || alias.any { it.isISOControl() }) {
            throw AuthTransportException()
        }
        val enabled = json.opt("enabled") as? Boolean ?: throw AuthTransportException()
        return GeofenceSubscription(placeId, alias, enabled, parseInstant(json.optString("updated_at")))
    }

    private fun parseInboxItem(response: Any): InboxItem {
        val json = response as? JSONObject ?: throw AuthTransportException()
        val allowedKeys = setOf("id", "kind", "place_alias", "message_key", "created_at", "read_at", "subject_user_id")
        if (!json.keys().asSequence().all { it in allowedKeys }) throw AuthTransportException()
        val id = json.optString("id")
        requireResponseUuid(id)
        val kind = json.optString("kind")
        if (kind !in setOf(
                "geofence_entered", "geofence_exited", "quick_message", "sos",
                "password_reset", "viewer_password_reset", "viewer_password_reset_paused",
            )
        ) {
            throw AuthTransportException()
        }
        val subjectUserId = optionalString(json, "subject_user_id")?.also(::requireResponseUuid)
        val placeAlias = optionalString(json, "place_alias")
        val messageKey = optionalString(json, "message_key")
        if (placeAlias != null && (placeAlias.isBlank() || placeAlias.length > 80 || placeAlias.any { it.isISOControl() })) {
            throw AuthTransportException()
        }
        if (messageKey != null && messageKey !in setOf("need_help", "please_call", "on_my_way", "are_you_ok")) {
            throw AuthTransportException()
        }
        when (kind) {
            "geofence_entered", "geofence_exited" ->
                if (placeAlias == null || messageKey != null) throw AuthTransportException()
            "quick_message", "sos" ->
                if (messageKey == null || placeAlias != null) throw AuthTransportException()
            "password_reset" ->
                if (messageKey != null || placeAlias != null) throw AuthTransportException()
            "viewer_password_reset", "viewer_password_reset_paused" ->
                if (messageKey != null || placeAlias != null || subjectUserId == null) {
                    throw AuthTransportException()
                }
        }
        if (subjectUserId != null && kind != "viewer_password_reset" && kind != "viewer_password_reset_paused") {
            throw AuthTransportException()
        }
        return InboxItem(
            id = id,
            kind = kind,
            placeAlias = placeAlias,
            messageKey = messageKey,
            createdAt = parseInstant(json.optString("created_at")),
            readAt = optionalString(json, "read_at")?.let(::parseInstant),
            subjectUserId = subjectUserId,
        )
    }

    private fun parseSosReceipt(response: Any): SosReceipt {
        val json = response as? JSONObject ?: throw AuthTransportException()
        requireExactKeys(json, setOf("id", "status", "recipients"))
        val id = json.optString("id")
        requireResponseUuid(id)
        val status = json.optString("status")
        if (status != "server_received") throw AuthTransportException()
        val recipients = json.optJSONArray("recipients") ?: throw AuthTransportException()
        if (recipients.length() > 10) throw AuthTransportException()
        val parsedRecipients = buildList {
            for (index in 0 until recipients.length()) {
                val item = recipients.optJSONObject(index) ?: throw AuthTransportException()
                requireExactKeys(item, setOf("user_id", "status"))
                val userId = item.optString("user_id")
                requireResponseUuid(userId)
                val recipientStatus = item.optString("status")
                if (recipientStatus !in setOf("server_received", "recipient_viewed")) {
                    throw AuthTransportException()
                }
                add(SosRecipient(userId, recipientStatus))
            }
        }
        return SosReceipt(id, status, parsedRecipients)
    }

    private fun <T> parseItems(response: Any, maxItems: Int, parseItem: (JSONObject) -> T): List<T> {
        val json = response as? JSONObject ?: throw AuthTransportException()
        requireExactKeys(json, setOf("items"))
        val values = json.optJSONArray("items") ?: throw AuthTransportException()
        if (values.length() > maxItems) throw AuthTransportException()
        return buildList {
            for (index in 0 until values.length()) {
                add(parseItem(values.optJSONObject(index) ?: throw AuthTransportException()))
            }
        }
    }

    private fun optionalString(json: JSONObject, key: String): String? {
        if (!json.has(key) || json.isNull(key)) return null
        return json.optString(key).takeIf { it.isNotEmpty() } ?: throw AuthTransportException()
    }

    private fun requireExactKeys(json: JSONObject, expected: Set<String>) {
        if (json.keys().asSequence().toSet() != expected) throw AuthTransportException()
    }

    private fun parseHistoryPreferences(response: Any): LocationHistoryPreferences {
        val json = response as? JSONObject ?: throw AuthTransportException()
        val enabled = json.opt("enabled") as? Boolean ?: throw AuthTransportException()
        val retentionDays = json.optInt("retention_days", Int.MIN_VALUE)
        val maxRetentionDays = json.optInt("max_retention_days", Int.MIN_VALUE)
        if (retentionDays !in 1..90 || maxRetentionDays !in 1..90 || retentionDays > maxRetentionDays) {
            throw AuthTransportException()
        }
        return LocationHistoryPreferences(enabled, retentionDays, maxRetentionDays)
    }

    private fun parseHistoryTripPage(response: Any): LocationHistoryTripPage {
        val json = response as? JSONObject ?: throw AuthTransportException()
        val values = json.optJSONArray("items") ?: throw AuthTransportException()
        if (values.length() > 50) throw AuthTransportException()
        val trips = buildList {
            for (index in 0 until values.length()) {
                val item = values.optJSONObject(index) ?: throw AuthTransportException()
                val id = item.optString("id")
                requireResponseUuid(id)
                val distance = requiredDouble(item, "estimated_distance_m")
                val sampleCount = item.optInt("sample_count", Int.MIN_VALUE)
                val gapCount = item.optInt("gap_count", Int.MIN_VALUE)
                if (distance < 0.0 || sampleCount < 2 || gapCount < 0) throw AuthTransportException()
                val startAt = parseInstant(item.getString("start_at"))
                val endAt = parseInstant(item.getString("end_at"))
                if (endAt.isBefore(startAt)) throw AuthTransportException()
                add(LocationHistoryTrip(id, startAt, endAt, distance, sampleCount, gapCount))
            }
        }
        val nextCursor = optionalHistoryCursor(json)
        val historyEnabled = json.opt("history_enabled") as? Boolean ?: throw AuthTransportException()
        return LocationHistoryTripPage(trips, nextCursor, historyEnabled)
    }

    private fun parseHistoryRoutePage(response: Any): LocationHistoryRoutePage {
        val json = response as? JSONObject ?: throw AuthTransportException()
        val tripId = json.optString("trip_id")
        requireResponseUuid(tripId)
        val values = json.optJSONArray("points") ?: throw AuthTransportException()
        if (values.length() > 500) throw AuthTransportException()
        val points = buildList {
            for (index in 0 until values.length()) {
                val item = values.optJSONObject(index) ?: throw AuthTransportException()
                val latitude = requiredDouble(item, "lat")
                val longitude = requiredDouble(item, "lon")
                val accuracy = requiredDouble(item, "accuracy_m")
                val gapBefore = item.opt("gap_before") as? Boolean ?: throw AuthTransportException()
                if (latitude !in -90.0..90.0 || longitude !in -180.0..180.0 ||
                    accuracy <= 0.0 || accuracy > LocationSampleFactory.MAX_ACCURACY_METERS ||
                    item.has("place") || item.has("current_place")
                ) {
                    throw AuthTransportException()
                }
                add(
                    LocationHistoryPoint(
                        parseInstant(item.getString("recorded_at")),
                        latitude,
                        longitude,
                        accuracy,
                        gapBefore,
                    ),
                )
            }
        }
        return LocationHistoryRoutePage(tripId, points, optionalHistoryCursor(json))
    }

    private fun optionalHistoryCursor(json: JSONObject): String? {
        if (!json.has("next_cursor") || json.isNull("next_cursor")) return null
        return json.optString("next_cursor").takeIf { it.length in 1..256 } ?: throw AuthTransportException()
    }

    private fun parseInstant(value: String): Instant =
        runCatching { Instant.parse(value) }.getOrElse { throw AuthTransportException() }

    private fun requiredDouble(json: JSONObject, key: String): Double {
        val value = json.optDouble(key, Double.NaN)
        if (!value.isFinite()) throw AuthTransportException()
        return value
    }

    private fun nullableDouble(json: JSONObject, key: String): Double? {
        if (!json.has(key) || json.isNull(key)) return null
        return requiredDouble(json, key)
    }

    private fun nullableInt(json: JSONObject, key: String): Int? {
        if (!json.has(key) || json.isNull(key)) return null
        val value = json.optInt(key, Int.MIN_VALUE)
        if (value == Int.MIN_VALUE) throw AuthTransportException()
        return value
    }

    private fun nullableBoolean(json: JSONObject, key: String): Boolean? {
        if (!json.has(key) || json.isNull(key)) return null
        val value = json.opt(key)
        return value as? Boolean ?: throw AuthTransportException()
    }

    private fun requireNoStore(connection: HttpURLConnection) {
        val directives = connection.getHeaderField("Cache-Control")
            ?.split(",")
            ?.map { it.trim().lowercase(Locale.ROOT) }
            .orEmpty()
        if ("no-store" !in directives) throw AuthTransportException()
    }

    private fun ensureCurrent(
        operation: LocationRemoteOperation,
        connection: HttpURLConnection? = null,
    ) {
        if (!isCurrent(operation)) {
            connection?.let { runCatching { it.disconnect() } }
            throw CancellationException("Server context changed")
        }
    }

    private fun isCurrent(operation: LocationRemoteOperation): Boolean =
        synchronized(requestLock) {
            (requestGenerations[operation.context] ?: 0L) == operation.requestGeneration
        }

    private fun readBounded(input: InputStream): ByteArray {
        val output = ByteArrayOutputStream()
        val buffer = ByteArray(4_096)
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            if (output.size() + read > MAX_RESPONSE_BYTES) throw AuthTransportException()
            output.write(buffer, 0, read)
        }
        return output.toByteArray()
    }

    internal fun buildUrl(
        context: AuthServerContext,
        path: String,
        queryParameters: List<Pair<String, String>> = emptyList(),
    ): URL {
        UUID.fromString(context.instanceId)
        require(context.apiBasePath == API_BASE_PATH)
        require(isAllowedPath(path))
        require(queryParameters.all { (name, value) -> isAllowedQueryParameter(path, name, value) })
        val base = URI(context.baseUrl)
        require(base.scheme.equals("https", ignoreCase = true))
        require(base.host != null && base.rawUserInfo == null)
        require(base.rawQuery == null && base.rawFragment == null)
        val basePath = base.rawPath.orEmpty()
        require('\\' !in basePath && !basePath.contains("//"))
        require(basePath.split('/').none { it == "." || it == ".." })
        require(!context.baseUrl.endsWith('/') || basePath == "/")
        val prefix = basePath.trimEnd('/')
        val authority = base.rawAuthority ?: throw AuthTransportException()
        val query = queryParameters.takeIf { it.isNotEmpty() }?.joinToString("&") { (name, value) ->
            "${name}=${URLEncoder.encode(value, StandardCharsets.UTF_8.name()).replace("+", "%20")}"
        }?.let { "?$it" }.orEmpty()
        return URI.create("${base.scheme}://$authority$prefix$API_BASE_PATH$path$query").toURL()
    }

    private fun isAllowedPath(path: String): Boolean {
        if (path in ALLOWED_PATHS) return true
        if (
            PLACE_PATH.matches(path) ||
            GEOFENCE_OPTIONS_PATH.matches(path) ||
            GEOFENCE_SUBSCRIPTIONS_PATH.matches(path) ||
            GEOFENCE_SUBSCRIPTION_PATH.matches(path) ||
            NOTIFICATION_READ_PATH.matches(path) ||
            SOS_STATUS_PATH.matches(path) ||
            QUICK_MESSAGE_PATH.matches(path)
        ) {
            return true
        }
        val prefix = "/me/location-history/"
        val suffix = "/route"
        if (!path.startsWith(prefix) || !path.endsWith(suffix)) return false
        val tripId = path.removePrefix(prefix).removeSuffix(suffix)
        return tripId.isNotEmpty() && runCatching { requireUuid(tripId) }.isSuccess
    }

    private fun isAllowedQueryParameter(path: String, name: String, value: String): Boolean {
        val tripQuery = path == "/me/location-history"
        val routeQuery = path.startsWith("/me/location-history/") && path.endsWith("/route")
        val notificationQuery = path == "/notifications"
        val allowed = when {
            tripQuery -> setOf("from", "to", "limit", "cursor")
            routeQuery -> setOf("limit", "cursor")
            notificationQuery -> setOf("limit")
            else -> emptySet()
        }
        if (name !in allowed) return false
        if (notificationQuery && name == "limit") {
            return value.toIntOrNull()?.let { it in 1..50 } == true
        }
        return value.length <= 256 && value.none { it.isISOControl() }
    }

    private fun requireUuid(value: String) {
        require(LOWERCASE_UUID.matches(value) && runCatching { UUID.fromString(value) }.isSuccess)
    }

    private fun requireResponseUuid(value: String) {
        if (!LOWERCASE_UUID.matches(value) || runCatching { UUID.fromString(value) }.isFailure) {
            throw AuthTransportException()
        }
    }

    private companion object {
        const val API_BASE_PATH = "/api/v1"
        const val TIMEOUT_MILLIS = 8_000
        const val MAX_REQUEST_BYTES = 8 * 1024
        const val MAX_RESPONSE_BYTES = 256 * 1024
        const val HTTP_TOO_MANY_REQUESTS = 429
        const val HTTP_REQUEST_TIMEOUT = 408
        const val HTTP_TOO_EARLY = 425
        const val UUID_PATH_SEGMENT = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val LOWERCASE_UUID = Regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
        val PLACE_PATH = Regex("^/places/$UUID_PATH_SEGMENT$")
        val GEOFENCE_OPTIONS_PATH = Regex("^/users/$UUID_PATH_SEGMENT/geofence-options$")
        val GEOFENCE_SUBSCRIPTIONS_PATH = Regex("^/users/$UUID_PATH_SEGMENT/geofence-subscriptions$")
        val GEOFENCE_SUBSCRIPTION_PATH = Regex("^/users/$UUID_PATH_SEGMENT/geofence-subscriptions/$UUID_PATH_SEGMENT$")
        val NOTIFICATION_READ_PATH = Regex("^/notifications/$UUID_PATH_SEGMENT/read$")
        val SOS_STATUS_PATH = Regex("^/sos/$UUID_PATH_SEGMENT$")
        val QUICK_MESSAGE_PATH = Regex("^/friends/$UUID_PATH_SEGMENT/quick-messages$")
        val ALLOWED_PATHS = setOf(
            "/locations",
            "/locations/me/latest",
            "/locations/friends/latest",
            "/me/location-history/preferences",
            "/me/location-history",
            "/places",
            "/notifications",
            "/sos",
        )
        val JSON_NULL = Any()
    }
}
