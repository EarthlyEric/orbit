package dev.orbit.selfhosted.core.server

import dev.orbit.selfhosted.core.auth.AuthServerContext
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.first

class ServerProfileRepository(
    private val store: ServerProfileStore,
    private val discoveryClient: OrbitServerDiscoveryClient,
    private val nowMillis: () -> Long = System::currentTimeMillis,
) {
    private val verifiedProfiles = ConcurrentHashMap<String, VerifiedIdentity>()
    private val pendingIdentityChanges = ConcurrentHashMap<String, PendingIdentityChange>()
    private val registrationModes = ConcurrentHashMap<String, String>()

    val snapshots: Flow<ServerProfilesSnapshot> = store.profiles
        .map<List<ServerProfile>, ServerProfilesSnapshot> { ServerProfilesSnapshot.Loaded(it) }
        .catch { emit(ServerProfilesSnapshot.Unavailable) }
        .flowOn(Dispatchers.IO)

    suspend fun saveProfile(
        profileId: String?,
        displayNameInput: String,
        baseUrlInput: String,
    ): ServerProfile {
        val displayName = displayNameInput.trim()
        require(displayName.isNotEmpty())
        require(displayName.codePointCount(0, displayName.length) <= MAX_NAME_LENGTH)
        require(displayName.none { Character.isISOControl(it) })
        val baseUrl = ServerUrl.canonicalize(baseUrlInput)
        val existingProfiles = store.profiles.first()
        val existing = if (profileId != null) {
            existingProfiles.firstOrNull { it.profileId == profileId }
                ?: throw IllegalArgumentException("profile not found")
        } else {
            existingProfiles.firstOrNull { it.baseUrl == baseUrl && it.instanceId == null }
        }

        val profile = if (existing == null) {
            ServerProfile(
                profileId = UUID.randomUUID().toString(),
                displayName = displayName,
                baseUrl = baseUrl,
            )
        } else {
            val changedUrl = existing.baseUrl != baseUrl
            if (changedUrl) {
                verifiedProfiles.remove(existing.profileId)
                pendingIdentityChanges.remove(existing.profileId)
            }
            existing.copy(
                displayName = displayName,
                baseUrl = baseUrl,
                instanceId = if (changedUrl) null else existing.instanceId,
                apiVersion = if (changedUrl) null else existing.apiVersion,
                mapStyleUrl = if (changedUrl) null else existing.mapStyleUrl,
                lastConnectedAtMillis = if (changedUrl) null else existing.lastConnectedAtMillis,
            )
        }
        store.upsert(profile)
        return profile
    }

    suspend fun deleteProfile(profileId: String) {
        verifiedProfiles.remove(profileId)
        pendingIdentityChanges.remove(profileId)
        store.delete(profileId)
    }

    suspend fun setDefault(profileId: String) {
        store.setDefault(profileId)
    }

    suspend fun testConnection(profileId: String): ServerProfileTestResult {
        val profile = store.profiles.first().firstOrNull { it.profileId == profileId }
            ?: return ServerProfileTestResult.ProfileNotFound
        verifiedProfiles.remove(profileId)
        pendingIdentityChanges.remove(profileId)
        return when (val result = discoveryClient.check(profile.baseUrl)) {
            is DiscoveryCheck.Compatible -> {
                if (profile.instanceId != null && profile.instanceId != result.server.instanceId) {
                    pendingIdentityChanges[profileId] = PendingIdentityChange(
                        baseUrl = profile.baseUrl,
                        instanceId = profile.instanceId,
                        discovery = result.server,
                    )
                    ServerProfileTestResult.IdentityChanged(profile, result.server)
                } else {
                    val verified = profile.copy(
                        instanceId = result.server.instanceId,
                        apiVersion = SUPPORTED_API_VERSION,
                        mapStyleUrl = result.server.mapStyleUrl,
                        lastConnectedAtMillis = nowMillis(),
                    )
                    try {
                        store.upsert(verified)
                    } catch (error: CancellationException) {
                        throw error
                    } catch (_: Exception) {
                        return ServerProfileTestResult.Failed(ServerConnectionFailure.PROFILE_STORAGE)
                    }
                    verifiedProfiles[profileId] = VerifiedIdentity(verified.baseUrl, verified.instanceId!!)
                    rememberRegistrationMode(profileId, result.server.registrationMode)
                    ServerProfileTestResult.Connected(verified)
                }
            }
            is DiscoveryCheck.Incompatible -> ServerProfileTestResult.Incompatible(result.reason)
            is DiscoveryCheck.Failed -> ServerProfileTestResult.Failed(result.reason)
        }
    }

    suspend fun confirmIdentityChange(
        profileId: String,
        expectedBaseUrl: String,
        discovered: OrbitServerDiscovery,
    ): ServerProfile? {
        val pending = pendingIdentityChanges.remove(profileId) ?: return null
        val existing = store.profiles.first().firstOrNull { it.profileId == profileId } ?: return null
        if (
            runCatching { ServerUrl.canonicalize(expectedBaseUrl) }.getOrNull() != existing.baseUrl ||
            pending.baseUrl != existing.baseUrl ||
            pending.instanceId != existing.instanceId ||
            pending.discovery != discovered
        ) return null
        if (existing.instanceId == discovered.instanceId) return null
        if (!isCompatible(discovered)) return null

        val profiles = store.profiles.first()
        val alreadyAdded = profiles.firstOrNull {
            it.profileId != existing.profileId &&
                it.baseUrl == existing.baseUrl &&
                it.instanceId == discovered.instanceId
        }
        val added = alreadyAdded ?: ServerProfile(
            profileId = UUID.randomUUID().toString(),
            displayName = changedIdentityName(existing.displayName),
            baseUrl = existing.baseUrl,
            instanceId = discovered.instanceId,
            apiVersion = SUPPORTED_API_VERSION,
            mapStyleUrl = discovered.mapStyleUrl,
            isDefault = false,
            lastConnectedAtMillis = nowMillis(),
        )
        store.upsert(added)
        verifiedProfiles[added.profileId] = VerifiedIdentity(added.baseUrl, added.instanceId!!)
        rememberRegistrationMode(added.profileId, discovered.registrationMode)
        return added
    }

    /**
     * Registration mode from the last successful discovery in this process. It is only a hint for
     * which buttons to show; the server enforces the real policy on every registration.
     */
    fun registrationMode(profile: ServerProfile): String? = registrationModes[profile.profileId]

    private fun rememberRegistrationMode(profileId: String, mode: String?) {
        if (mode == null) registrationModes.remove(profileId) else registrationModes[profileId] = mode
    }

    fun isVerifiedForLogin(profile: ServerProfile): Boolean {
        val instanceId = profile.instanceId ?: return false
        if (profile.apiVersion != SUPPORTED_API_VERSION) return false
        return verifiedProfiles[profile.profileId] == VerifiedIdentity(profile.baseUrl, instanceId)
    }

    fun authContext(profile: ServerProfile): AuthServerContext? {
        if (!isVerifiedForLogin(profile)) return null
        return AuthServerContext(
            instanceId = profile.instanceId!!,
            baseUrl = profile.baseUrl,
            apiBasePath = API_BASE_PATH,
        )
    }

    private fun isCompatible(server: OrbitServerDiscovery): Boolean =
        server.product == PRODUCT_ORBIT &&
            server.serverVersion.isNotBlank() &&
            server.apiVersions.isNotEmpty() &&
            server.apiVersions.contains(SUPPORTED_API_VERSION) &&
            server.apiBasePath == API_BASE_PATH &&
            "password" in server.authModes

    private fun changedIdentityName(name: String): String {
        val suffix = " (new instance)"
        val maxPrefix = MAX_NAME_LENGTH - suffix.length
        var end = 0
        var codePoints = 0
        while (end < name.length && codePoints < maxPrefix.coerceAtLeast(1)) {
            end += Character.charCount(name.codePointAt(end))
            codePoints++
        }
        return name.substring(0, end) + suffix
    }

    private data class VerifiedIdentity(val baseUrl: String, val instanceId: String)
    private data class PendingIdentityChange(
        val baseUrl: String,
        val instanceId: String,
        val discovery: OrbitServerDiscovery,
    )

    private companion object {
        const val SUPPORTED_API_VERSION = 1
        const val PRODUCT_ORBIT = "orbit"
        const val API_BASE_PATH = "/api/v1"
        const val MAX_NAME_LENGTH = 80
    }
}
