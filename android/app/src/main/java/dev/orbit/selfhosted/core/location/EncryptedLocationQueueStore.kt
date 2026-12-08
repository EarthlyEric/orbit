package dev.orbit.selfhosted.core.location

import android.content.Context
import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import java.security.MessageDigest
import java.time.Instant
import java.util.Locale
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONArray
import org.json.JSONObject

class EncryptedLocationQueueStore(context: Context) : LocationQueueStore {
    private val preferences: SharedPreferences =
        context.applicationContext.getSharedPreferences(PREFERENCES_NAME, Context.MODE_PRIVATE)
    private val keyLock = Any()

    override fun read(scope: LocationQueueScope, nowMillis: Long): List<LocationSample> =
        synchronized(keyLock) {
            val scopeKey = scopeKey(scope)
            val encoded = preferences.getString(scopeKey, null) ?: return@synchronized emptyList()
            val samples = decrypt(scope, encoded)
            val valid = samples.filter { sample ->
                val recordedAge = nowMillis - sample.recordedAt.toEpochMilli()
                sample.deviceId == scope.deviceId &&
                    sample.recordedAt.toEpochMilli() <= nowMillis + MAX_FUTURE_AGE_MILLIS &&
                    recordedAge in -MAX_FUTURE_AGE_MILLIS..MAX_QUEUE_AGE_MILLIS &&
                    nowMillis - sample.enqueuedAtMillis in 0..MAX_QUEUE_AGE_MILLIS
            }.takeLast(MAX_QUEUE_ENTRIES)
            if (valid != samples) {
                write(scope, valid)
            }
            valid
        }

    override fun enqueue(scope: LocationQueueScope, sample: LocationSample, nowMillis: Long) {
        synchronized(keyLock) {
            val recordedAge = nowMillis - sample.recordedAt.toEpochMilli()
            if (sample.deviceId != scope.deviceId ||
                !isUuid(sample.clientEventId) ||
                !isUuid(sample.deviceId) ||
                sample.recordedAt.toEpochMilli() > nowMillis + MAX_FUTURE_AGE_MILLIS ||
                recordedAge !in -MAX_FUTURE_AGE_MILLIS..MAX_QUEUE_AGE_MILLIS
            ) {
                throw LocationQueueException()
            }
            val current = read(scope, nowMillis).filterNot { it.clientEventId == sample.clientEventId }
            write(scope, (current + sample.copy(enqueuedAtMillis = nowMillis)).takeLast(MAX_QUEUE_ENTRIES))
        }
    }

    override fun remove(scope: LocationQueueScope, clientEventId: String, nowMillis: Long) {
        synchronized(keyLock) {
            if (!isUuid(clientEventId)) throw LocationQueueException()
            val current = read(scope, nowMillis)
            write(scope, current.filterNot { it.clientEventId == clientEventId })
        }
    }

    override fun clear(scope: LocationQueueScope) {
        synchronized(keyLock) {
            val key = scopeKey(scope)
            val removed = preferences.edit().remove(key).commit()
            if (!removed) throw LocationQueueException()
            runCatching {
                val store = androidKeyStore()
                if (store.containsAlias(keyAlias(key))) store.deleteEntry(keyAlias(key))
            }.getOrElse { throw LocationQueueException() }
        }
    }

    private fun write(scope: LocationQueueScope, samples: List<LocationSample>) {
        val key = scopeKey(scope)
        if (samples.isEmpty()) {
            if (!preferences.edit().remove(key).commit()) throw LocationQueueException()
            return
        }
        val plaintext = JSONArray().apply {
            samples.forEach { put(it.toJson()) }
        }.toString().toByteArray(Charsets.UTF_8)
        if (plaintext.size > MAX_PLAINTEXT_BYTES) throw LocationQueueException()
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, secretKey(key))
        cipher.updateAAD(scope.canonicalValue().toByteArray(Charsets.UTF_8))
        val ciphertext = cipher.doFinal(plaintext)
        val stored = Base64.encodeToString(cipher.iv + ciphertext, Base64.NO_WRAP)
        if (!preferences.edit().putString(key, stored).commit()) throw LocationQueueException()
    }

    private fun decrypt(scope: LocationQueueScope, encoded: String): List<LocationSample> {
        try {
            if (encoded.length > MAX_ENCODED_BYTES) throw LocationQueueException()
            val bytes = Base64.decode(encoded, Base64.NO_WRAP)
            if (bytes.size <= GCM_NONCE_BYTES + GCM_TAG_BYTES) throw LocationQueueException()
            val nonce = bytes.copyOfRange(0, GCM_NONCE_BYTES)
            val ciphertext = bytes.copyOfRange(GCM_NONCE_BYTES, bytes.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, secretKey(scopeKey(scope)), GCMParameterSpec(GCM_TAG_BITS, nonce))
            cipher.updateAAD(scope.canonicalValue().toByteArray(Charsets.UTF_8))
            val plaintext = cipher.doFinal(ciphertext)
            if (plaintext.size > MAX_PLAINTEXT_BYTES) throw LocationQueueException()
            val array = JSONArray(plaintext.toString(Charsets.UTF_8))
            if (array.length() > MAX_QUEUE_ENTRIES) throw LocationQueueException()
            return buildList {
                for (index in 0 until array.length()) {
                    val json = array.optJSONObject(index) ?: throw LocationQueueException()
                    add(json.toSample())
                }
            }
        } catch (error: LocationQueueException) {
            throw error
        } catch (_: Exception) {
            throw LocationQueueException()
        }
    }

    private fun secretKey(scopeHash: String): SecretKey =
        synchronized(keyLock) {
            val store = androidKeyStore()
            val alias = keyAlias(scopeHash)
            (store.getKey(alias, null) as? SecretKey) ?: KeyGenerator.getInstance(
                KeyProperties.KEY_ALGORITHM_AES,
                ANDROID_KEYSTORE,
            ).run {
                init(
                    KeyGenParameterSpec.Builder(
                        alias,
                        KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
                    )
                        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                        .setRandomizedEncryptionRequired(true)
                        .build(),
                )
                generateKey()
            }
        }

    private fun androidKeyStore(): KeyStore =
        KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }

    private fun scopeKey(scope: LocationQueueScope): String =
        MessageDigest.getInstance("SHA-256")
            .digest(scope.canonicalValue().toByteArray(Charsets.UTF_8))
            .joinToString("") { byte -> "%02x".format(Locale.ROOT, byte.toInt() and 0xff) }

    private fun keyAlias(scopeHash: String): String = "$KEY_ALIAS_PREFIX$scopeHash"

    private fun LocationSample.toJson(): JSONObject =
        JSONObject()
            .put("client_event_id", clientEventId)
            .put("device_id", deviceId)
            .put("recorded_at", recordedAt.toString())
            .put("lat", latitude)
            .put("lon", longitude)
            .put("accuracy_m", accuracyMeters)
            .put("speed_mps", speedMetersPerSecond ?: JSONObject.NULL)
            .put("speed_accuracy_mps", speedAccuracyMetersPerSecond ?: JSONObject.NULL)
            .put("battery_pct", batteryPercent ?: JSONObject.NULL)
            .put("is_charging", isCharging ?: JSONObject.NULL)
            .put("enqueued_at_ms", enqueuedAtMillis)

    private fun JSONObject.toSample(): LocationSample {
        val eventId = getString("client_event_id")
        val deviceId = getString("device_id")
        if (!isUuid(eventId) || !isUuid(deviceId)) throw LocationQueueException()
        return LocationSample(
            clientEventId = eventId,
            deviceId = deviceId,
            recordedAt = Instant.parse(getString("recorded_at")),
            latitude = getDouble("lat").also { if (!it.isFinite() || it !in -90.0..90.0) throw LocationQueueException() },
            longitude = getDouble("lon").also { if (!it.isFinite() || it !in -180.0..180.0) throw LocationQueueException() },
            accuracyMeters = getDouble("accuracy_m").also {
                if (!it.isFinite() || it <= 0.0 || it > LocationSampleFactory.MAX_ACCURACY_METERS) {
                    throw LocationQueueException()
                }
            },
            speedMetersPerSecond = nullableDouble("speed_mps"),
            speedAccuracyMetersPerSecond = nullableDouble("speed_accuracy_mps"),
            batteryPercent = nullableInt("battery_pct"),
            isCharging = nullableBoolean("is_charging"),
            enqueuedAtMillis = getLong("enqueued_at_ms"),
        )
    }

    private fun JSONObject.nullableDouble(key: String): Double? =
        if (isNull(key)) null else getDouble(key).also { if (!it.isFinite()) throw LocationQueueException() }

    private fun JSONObject.nullableInt(key: String): Int? =
        if (isNull(key)) null else getInt(key).also { if (it !in 0..100) throw LocationQueueException() }

    private fun JSONObject.nullableBoolean(key: String): Boolean? {
        if (isNull(key)) return null
        return opt(key) as? Boolean ?: throw LocationQueueException()
    }

    private fun isUuid(value: String): Boolean =
        runCatching { UUID.fromString(value).toString() == value }.getOrDefault(false)

    private companion object {
        const val PREFERENCES_NAME = "orbit_location_queue_v1"
        const val ANDROID_KEYSTORE = "AndroidKeyStore"
        const val KEY_ALIAS_PREFIX = "orbit_location_queue_v1_"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val GCM_NONCE_BYTES = 12
        const val GCM_TAG_BITS = 128
        const val GCM_TAG_BYTES = GCM_TAG_BITS / 8
        const val MAX_QUEUE_ENTRIES = 60
        const val MAX_QUEUE_AGE_MILLIS = 15 * 60 * 1000L
        const val MAX_FUTURE_AGE_MILLIS = 2 * 60 * 1000L
        const val MAX_PLAINTEXT_BYTES = 64 * 1024
        const val MAX_ENCODED_BYTES = 96 * 1024
    }
}
