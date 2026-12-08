package dev.orbit.selfhosted.core.server

import java.net.URI
import java.util.Locale

object ServerUrl {
    fun canonicalize(input: String): String {
        require(input.length <= MAX_INPUT_LENGTH)
        val value = input.trim()
        require(value.isNotEmpty())
        val uri = try {
            URI(value)
        } catch (error: java.net.URISyntaxException) {
            throw IllegalArgumentException("invalid server URL", error)
        }
        require(uri.isAbsolute && uri.scheme.equals("https", ignoreCase = true))
        require(uri.host != null && uri.rawAuthority != null)
        require(uri.rawUserInfo == null && '@' !in uri.rawAuthority)
        require(uri.rawQuery == null && uri.rawFragment == null)

        val host = uri.host
        require(host.all { it.code in 0x21..0x7e } && '%' !in host)
        val canonicalHost = host.lowercase(Locale.ROOT).let {
            if (':' in it && !(it.startsWith("[") && it.endsWith("]"))) "[$it]" else it
        }
        val port = uri.port
        require(port == -1 || port in 1..65_535)
        val canonicalPort = if (port == -1 || port == DEFAULT_HTTPS_PORT) "" else ":$port"

        val rawPath = uri.rawPath.orEmpty()
        require('\\' !in rawPath)
        require("//" !in rawPath)
        require(!ENCODED_SEPARATOR_OR_DOT.containsMatchIn(rawPath))
        require(rawPath.split('/').none { it == "." || it == ".." })
        val path = rawPath.trimEnd('/')
        val canonical = "https://$canonicalHost$canonicalPort$path"
        try {
            URI(canonical)
        } catch (error: java.net.URISyntaxException) {
            throw IllegalArgumentException("invalid canonical server URL", error)
        }
        return canonical
    }

    fun discoveryUrl(canonicalBaseUrl: String): String =
        "${canonicalize(canonicalBaseUrl)}/.well-known/orbit"

    fun canonicalizeMapStyleUrl(input: String): String {
        require(input.length in 1..MAX_INPUT_LENGTH)
        val uri = try {
            URI(input)
        } catch (error: java.net.URISyntaxException) {
            throw IllegalArgumentException("invalid map style URL", error)
        }
        require(uri.isAbsolute && uri.scheme.equals("https", ignoreCase = true))
        require(uri.host != null && uri.rawAuthority != null)
        require(uri.rawUserInfo == null && '@' !in uri.rawAuthority)
        require(uri.rawQuery == null && uri.rawFragment == null)
        require(uri.rawAuthority.none { it.code <= 0x20 || it.code > 0x7e || it == '*' })
        val host = uri.host.lowercase(Locale.ROOT)
        val port = uri.port
        require(port == -1 || port in 1..65_535)
        val canonicalPort = if (port == -1 || port == DEFAULT_HTTPS_PORT) "" else ":$port"
        val path = uri.rawPath.orEmpty()
        require('\\' !in path && path.split('/').none { it == "." || it == ".." })
        val canonical = "https://$host$canonicalPort$path"
        try {
            URI(canonical)
        } catch (error: java.net.URISyntaxException) {
            throw IllegalArgumentException("invalid canonical map style URL", error)
        }
        return canonical
    }

    private const val MAX_INPUT_LENGTH = 2_048
    private const val DEFAULT_HTTPS_PORT = 443
    private val ENCODED_SEPARATOR_OR_DOT = Regex("(?i)%25|%2f|%5c|%2e")
}
