package dev.orbit.selfhosted.core.server

import kotlinx.coroutines.flow.Flow

data class ServerProfile(
    val profileId: String,
    val displayName: String,
    val baseUrl: String,
    val instanceId: String? = null,
    val apiVersion: Int? = null,
    val mapStyleUrl: String? = null,
    val isDefault: Boolean = false,
    val lastConnectedAtMillis: Long? = null,
)

data class OrbitServerDiscovery(
    val instanceId: String,
    val product: String,
    val apiVersions: List<Int>,
    val apiBasePath: String,
    val serverVersion: String,
    val authModes: List<String>,
    val mapStyleUrl: String? = null,
    /** UI hint only (`invite_only`, `open`, `disabled`); the server decides on every registration. */
    val registrationMode: String? = null,
    /** `release`, `nightly` or `debug`; absent on servers older than ADR 0028. */
    val buildChannel: String? = null,
    /** Full commit SHA; advertised by release and nightly servers only. */
    val buildCommit: String? = null,
)

enum class DiscoveryIncompatibility {
    WRONG_PRODUCT,
    UNSUPPORTED_API_VERSION,
    INVALID_API_BASE_PATH,
    PASSWORD_AUTH_UNAVAILABLE,
    /** Release/nightly app and server were not built from the same channel and commit (ADR 0028). */
    BUILD_MISMATCH,
}

enum class ServerConnectionFailure {
    INVALID_URL,
    REDIRECT_REJECTED,
    TLS_ERROR,
    TIMEOUT,
    OFFLINE,
    INVALID_DISCOVERY,
    PROFILE_STORAGE,
}

sealed interface DiscoveryCheck {
    data class Compatible(val server: OrbitServerDiscovery) : DiscoveryCheck
    data class Incompatible(val reason: DiscoveryIncompatibility) : DiscoveryCheck
    data class Failed(val reason: ServerConnectionFailure) : DiscoveryCheck
}

sealed interface ServerProfileTestResult {
    data class Connected(val profile: ServerProfile) : ServerProfileTestResult
    data class IdentityChanged(
        val existing: ServerProfile,
        val discovered: OrbitServerDiscovery,
    ) : ServerProfileTestResult
    data class Incompatible(val reason: DiscoveryIncompatibility) : ServerProfileTestResult
    data class Failed(val reason: ServerConnectionFailure) : ServerProfileTestResult
    data object ProfileNotFound : ServerProfileTestResult
}

sealed interface ServerProfilesSnapshot {
    data object Loading : ServerProfilesSnapshot
    data class Loaded(val profiles: List<ServerProfile>) : ServerProfilesSnapshot
    data object Unavailable : ServerProfilesSnapshot
}

interface ServerProfileStore {
    val profiles: Flow<List<ServerProfile>>
    suspend fun upsert(profile: ServerProfile)
    suspend fun delete(profileId: String)
    suspend fun setDefault(profileId: String)
}

fun interface OrbitServerDiscoveryClient {
    suspend fun check(baseUrl: String): DiscoveryCheck
}
