package dev.orbit.selfhosted.core

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL

/** Minimal in-memory HttpURLConnection for transport tests; never touches the network. */
class FakeHttpConnection(
    url: URL,
    private val status: Int,
    private val body: String = "",
    private val headers: Map<String, String> = mapOf(
        "Cache-Control" to "no-store",
        "Content-Type" to "application/json",
    ),
) : HttpURLConnection(url) {
    val sentBody = ByteArrayOutputStream()
    val sentHeaders = mutableMapOf<String, String>()

    override fun connect() = Unit
    override fun disconnect() = Unit
    override fun usingProxy(): Boolean = false
    override fun getResponseCode(): Int = status
    override fun getHeaderField(name: String?): String? =
        headers.entries.firstOrNull { it.key.equals(name, ignoreCase = true) }?.value
    override fun setRequestProperty(key: String, value: String) {
        sentHeaders[key] = value
    }
    override fun getOutputStream(): OutputStream = sentBody
    override fun getInputStream(): InputStream =
        if (status in 200..299) ByteArrayInputStream(body.toByteArray()) else throw java.io.IOException("HTTP $status")
    override fun getErrorStream(): InputStream? =
        if (status >= 400) ByteArrayInputStream(body.toByteArray()) else null
}
