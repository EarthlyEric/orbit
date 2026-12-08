package dev.orbit.selfhosted.core.auth

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.DataInputStream
import java.io.DataOutputStream
import java.net.URI
import java.nio.charset.StandardCharsets
import java.security.KeyStore
import java.security.MessageDigest
import java.util.UUID
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class AndroidKeystoreTokenStore(context: Context) : AuthTokenStore {
    private val preferences = context.applicationContext.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    @Synchronized
    override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String? {
        val key = activeKey(instanceId, canonicalBaseUrl, deviceId)
        val encoded = preferences.getString(key, null) ?: return null
        return try {
            val userId = decrypt(key, encoded).toString(StandardCharsets.UTF_8)
            UUID.fromString(userId)
            userId
        } catch (error: Exception) {
            remove(key)
            throw AuthSecureStorageException(error)
        }
    }

    @Synchronized
    override fun read(scope: AuthScope): StoredAuthSession? {
        val key = sessionKey(scope)
        val encoded = preferences.getString(key, null) ?: return null
        return try {
            decodeSession(decrypt(key, encoded))
        } catch (error: Exception) {
            remove(key)
            throw AuthSecureStorageException(error)
        }
    }

    @Synchronized
    override fun save(scope: AuthScope, session: StoredAuthSession) {
        UUID.fromString(scope.instanceId)
        UUID.fromString(scope.userId)
        UUID.fromString(scope.deviceId)
        val base = URI(scope.canonicalBaseUrl)
        require(base.scheme.equals("https", ignoreCase = true))
        require(base.host != null && base.rawUserInfo == null && base.rawQuery == null && base.rawFragment == null)
        require(OPAQUE_TOKEN.matches(session.accessToken) && OPAQUE_TOKEN.matches(session.refreshToken))
        require(session.accessExpiresAtMillis > 0 && session.refreshExpiresAtMillis > session.accessExpiresAtMillis)
        val key = sessionKey(scope)
        putEncrypted(key, encodeSession(session))
    }

    @Synchronized
    override fun activate(scope: AuthScope) {
        val activeKey = activeKey(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
        val oldUserId = activeUserId(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
        putEncrypted(activeKey, scope.userId.toByteArray(StandardCharsets.UTF_8))
        if (oldUserId != null && oldUserId != scope.userId) {
            remove(sessionKey(scope.copy(userId = oldUserId)))
        }
    }

    @Synchronized
    override fun clear(scope: AuthScope) {
        remove(sessionKey(scope))
    }

    @Synchronized
    override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
        val key = activeKey(instanceId, canonicalBaseUrl, deviceId)
        val oldUserId = runCatching { activeUserId(instanceId, canonicalBaseUrl, deviceId) }.getOrNull()
        remove(key)
        if (oldUserId != null) {
            remove(sessionKey(AuthScope(instanceId, canonicalBaseUrl, oldUserId, deviceId)))
        }
    }

    private fun putEncrypted(key: String, plaintext: ByteArray) {
        try {
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey(key))
            cipher.updateAAD(key.toByteArray(StandardCharsets.UTF_8))
            val ciphertext = cipher.doFinal(plaintext)
            val combined = cipher.iv + ciphertext
            val encoded = Base64.encodeToString(combined, Base64.NO_WRAP)
            if (!preferences.edit().putString(key, encoded).commit()) {
                throw AuthSecureStorageException()
            }
        } catch (error: AuthSecureStorageException) {
            throw error
        } catch (error: Exception) {
            throw AuthSecureStorageException(error)
        }
    }

    private fun decrypt(key: String, encoded: String): ByteArray {
        val combined = Base64.decode(encoded, Base64.NO_WRAP)
        require(combined.size > IV_BYTES + TAG_BYTES)
        val iv = combined.copyOfRange(0, IV_BYTES)
        val ciphertext = combined.copyOfRange(IV_BYTES, combined.size)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(key), GCMParameterSpec(TAG_BITS, iv))
        cipher.updateAAD(key.toByteArray(StandardCharsets.UTF_8))
        return cipher.doFinal(ciphertext)
    }

    private fun getOrCreateKey(storageKey: String): SecretKey {
        synchronized(KEYSTORE_LOCK) {
            val alias = keyAlias(storageKey)
            val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            val existing = keyStore.getKey(alias, null) as? SecretKey
            if (existing != null) return existing
            val generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
            generator.init(
                KeyGenParameterSpec.Builder(
                    alias,
                    KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
                )
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setKeySize(KEY_SIZE_BITS)
                    .setRandomizedEncryptionRequired(true)
                    .setUserAuthenticationRequired(false)
                    .build(),
            )
            return generator.generateKey()
        }
    }

    private fun encodeSession(session: StoredAuthSession): ByteArray {
        val bytes = ByteArrayOutputStream()
        DataOutputStream(bytes).use { output ->
            output.writeInt(FORMAT_VERSION)
            output.writeUTF(session.accessToken)
            output.writeUTF(session.refreshToken)
            output.writeLong(session.accessExpiresAtMillis)
            output.writeLong(session.refreshExpiresAtMillis)
        }
        return bytes.toByteArray()
    }

    private fun decodeSession(bytes: ByteArray): StoredAuthSession {
        DataInputStream(ByteArrayInputStream(bytes)).use { input ->
            require(input.readInt() == FORMAT_VERSION)
            val session = StoredAuthSession(
                accessToken = input.readUTF(),
                refreshToken = input.readUTF(),
                accessExpiresAtMillis = input.readLong(),
                refreshExpiresAtMillis = input.readLong(),
            )
            require(input.available() == 0)
            require(OPAQUE_TOKEN.matches(session.accessToken) && OPAQUE_TOKEN.matches(session.refreshToken))
            require(session.accessExpiresAtMillis > 0)
            require(session.refreshExpiresAtMillis > session.accessExpiresAtMillis)
            return session
        }
    }

    private fun sessionKey(scope: AuthScope): String = storageKey(
        "session",
        scope.instanceId,
        scope.canonicalBaseUrl,
        scope.userId,
        scope.deviceId,
    )

    private fun activeKey(instanceId: String, canonicalBaseUrl: String, deviceId: String): String = storageKey(
        "active",
        instanceId,
        canonicalBaseUrl,
        deviceId,
    )

    private fun storageKey(vararg components: String): String =
        components.joinToString(separator = "\u0000").sha256Hex()

    private fun keyAlias(storageKey: String): String = KEY_ALIAS_PREFIX + storageKey.sha256Hex()

    private fun String.sha256Hex(): String = MessageDigest.getInstance("SHA-256")
        .digest(toByteArray(StandardCharsets.UTF_8))
        .joinToString("") { byte -> "%02x".format(byte.toInt() and 0xff) }

    private fun remove(key: String) {
        synchronized(KEYSTORE_LOCK) {
            val removed = preferences.edit().remove(key).commit()
            val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            keyStore.deleteEntry(keyAlias(key))
            if (!removed) throw AuthSecureStorageException()
        }
    }

    companion object {
        internal const val PREFERENCES = "orbit_auth_secure_v1"
        private val KEYSTORE_LOCK = Any()
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS_PREFIX = "orbit.auth."
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val FORMAT_VERSION = 1
        private const val KEY_SIZE_BITS = 256
        private const val TAG_BITS = 128
        private const val IV_BYTES = 12
        private const val TAG_BYTES = 16
        private val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
    }
}

class AndroidInstallationIdProvider(context: Context) : InstallationIdProvider {
    private val preferences = context.applicationContext.getSharedPreferences(PREFERENCES, Context.MODE_PRIVATE)

    @Synchronized
    override fun getOrCreate(): String {
        preferences.getString(ID_KEY, null)?.let { value ->
            UUID.fromString(value)
            return value
        }
        val generated = UUID.randomUUID().toString()
        if (!preferences.edit().putString(ID_KEY, generated).commit()) {
            throw AuthSecureStorageException()
        }
        return generated
    }

    private companion object {
        const val PREFERENCES = "orbit_installation_v1"
        const val ID_KEY = "device_id"
    }
}
