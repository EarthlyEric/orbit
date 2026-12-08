package dev.orbit.selfhosted.core.server

import dev.orbit.selfhosted.BuildConfig

/** Build identity stamped by Gradle from CI (ADR 0028); unstamped local builds are `debug`. */
data class OrbitClientBuild(
    val channel: String,
    val commit: String,
) {
    companion object {
        fun current(): OrbitClientBuild =
            OrbitClientBuild(BuildConfig.ORBIT_BUILD_CHANNEL, BuildConfig.ORBIT_BUILD_COMMIT)
    }
}

internal val BUILD_CHANNELS = setOf("release", "nightly", "debug")
internal val BUILD_COMMIT_PATTERN = Regex("^[0-9a-f]{40}$")

/**
 * Release and nightly apps connect only to a server built from the same channel and commit;
 * local debug builds skip the check. A compatibility gate, not an authorization control.
 */
fun isBuildCompatible(client: OrbitClientBuild, serverChannel: String?, serverCommit: String?): Boolean =
    client.channel == "debug" || (serverChannel == client.channel && serverCommit == client.commit)
