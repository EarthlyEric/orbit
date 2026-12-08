package dev.orbit.selfhosted.core.device

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.net.URI
import java.security.MessageDigest
import java.util.Locale
import java.util.UUID

/**
 * Derives a stable server-side device locator without disclosing the local installation ID.
 *
 * The result is an identifier only; all authorization is based on the authenticated session.
 */
object ServerDeviceIdentity {
    fun derive(context: AuthServerContext, userId: String, installationId: String): String {
        val instance = UUID.fromString(context.instanceId).toString()
        val user = UUID.fromString(userId).toString()
        val installation = UUID.fromString(installationId).toString()
        val canonicalBaseUrl = canonicalBaseUrl(context.baseUrl)
        val material = listOf(
            DOMAIN,
            instance,
            canonicalBaseUrl,
            user,
            installation,
        ).joinToString(separator = "\u0000")
        val digest = MessageDigest.getInstance("SHA-256")
            .digest(material.toByteArray(Charsets.UTF_8))
            .copyOf(UUID_BYTES)
        digest[VERSION_INDEX] = ((digest[VERSION_INDEX].toInt() and VERSION_MASK) or VERSION_5).toByte()
        digest[VARIANT_INDEX] = ((digest[VARIANT_INDEX].toInt() and VARIANT_MASK) or RFC_4122_VARIANT).toByte()
        val hex = digest.joinToString("") { byte ->
            String.format(Locale.ROOT, "%02x", byte.toInt() and 0xff)
        }
        return "${hex.substring(0, 8)}-${hex.substring(8, 12)}-${hex.substring(12, 16)}-" +
            "${hex.substring(16, 20)}-${hex.substring(20, 32)}"
    }

    private fun canonicalBaseUrl(value: String): String {
        val uri = URI(value)
        require(uri.scheme.equals("https", ignoreCase = true))
        require(uri.host != null && uri.rawUserInfo == null)
        require(uri.rawQuery == null && uri.rawFragment == null)
        val rawPath = uri.rawPath.orEmpty()
        require('\\' !in rawPath && !rawPath.contains("//"))
        require(rawPath.split('/').none { it == "." || it == ".." })
        val scheme = uri.scheme.lowercase(Locale.ROOT)
        val host = uri.host.lowercase(Locale.ROOT)
        val port = if (uri.port == -1 || uri.port == 443) "" else ":${uri.port}"
        val path = rawPath.trimEnd('/')
        return "$scheme://$host$port$path"
    }

    private const val DOMAIN = "orbit-server-device-v1"
    private const val UUID_BYTES = 16
    private const val VERSION_INDEX = 6
    private const val VARIANT_INDEX = 8
    private const val VERSION_MASK = 0x0f
    private const val VERSION_5 = 0x50
    private const val VARIANT_MASK = 0x3f
    private const val RFC_4122_VARIANT = 0x80
}
