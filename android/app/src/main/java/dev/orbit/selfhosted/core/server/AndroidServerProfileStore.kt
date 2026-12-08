package dev.orbit.selfhosted.core.server

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import org.json.JSONArray
import org.json.JSONObject

class AndroidServerProfileStore(
    private val dataStore: DataStore<Preferences>,
) : ServerProfileStore {
    constructor(context: Context) : this(context.applicationContext.serverProfilesDataStore)

    override val profiles: Flow<List<ServerProfile>> =
        dataStore.data.map { preferences -> decodeProfiles(preferences[PROFILES_KEY]) }

    override suspend fun upsert(profile: ServerProfile) {
        profile.validate()
        dataStore.edit { preferences ->
            val current = decodeProfiles(preferences[PROFILES_KEY])
                .filterNot { it.profileId == profile.profileId }
            val withoutOtherDefaults = if (profile.isDefault) {
                current.map { it.copy(isDefault = false) }
            } else {
                current
            }
            preferences[PROFILES_KEY] = encodeProfiles(withoutOtherDefaults + profile)
        }
    }

    override suspend fun delete(profileId: String) {
        dataStore.edit { preferences ->
            val updated = decodeProfiles(preferences[PROFILES_KEY])
                .filterNot { it.profileId == profileId }
            preferences[PROFILES_KEY] = encodeProfiles(updated)
        }
    }

    override suspend fun setDefault(profileId: String) {
        dataStore.edit { preferences ->
            val current = decodeProfiles(preferences[PROFILES_KEY])
            require(current.any { it.profileId == profileId })
            preferences[PROFILES_KEY] = encodeProfiles(
                current.map { it.copy(isDefault = it.profileId == profileId) },
            )
        }
    }

    private fun encodeProfiles(profiles: List<ServerProfile>): String {
        require(profiles.count { it.isDefault } <= 1)
        val items = JSONArray()
        profiles.forEach { profile ->
            profile.validate()
            items.put(
                JSONObject()
                    .put("profile_id", profile.profileId)
                    .put("display_name", profile.displayName)
                    .put("base_url", profile.baseUrl)
                    .put("instance_id", profile.instanceId ?: JSONObject.NULL)
                    .put("api_version", profile.apiVersion ?: JSONObject.NULL)
                    .put("map_style_url", profile.mapStyleUrl ?: JSONObject.NULL)
                    .put("is_default", profile.isDefault)
                    .put("last_connected_at", profile.lastConnectedAtMillis ?: JSONObject.NULL),
            )
        }
        return JSONObject()
            .put("schema_version", SCHEMA_VERSION)
            .put("profiles", items)
            .toString()
    }

    private fun decodeProfiles(serialized: String?): List<ServerProfile> {
        if (serialized == null) return emptyList()
        val root = JSONObject(serialized)
        require(root.keys().asSequence().toSet() == ROOT_FIELDS)
        val version = root.opt("schema_version") as? Number ?: error("invalid schema version")
        val schemaVersion = version.toString().toIntOrNull() ?: error("invalid schema version")
        require(schemaVersion in SUPPORTED_SCHEMA_VERSIONS)
        val items = root.opt("profiles") as? JSONArray ?: error("invalid profiles")
        val profiles = (0 until items.length()).map { index ->
            val item = items.getJSONObject(index)
            val fields = item.keys().asSequence().toSet()
            require(fields == if (schemaVersion == LEGACY_SCHEMA_VERSION) LEGACY_PROFILE_FIELDS else PROFILE_FIELDS)
            ServerProfile(
                profileId = item.requiredString("profile_id"),
                displayName = item.requiredString("display_name"),
                baseUrl = item.requiredString("base_url"),
                instanceId = item.nullableString("instance_id"),
                apiVersion = item.nullableInt("api_version"),
                mapStyleUrl = if (schemaVersion == LEGACY_SCHEMA_VERSION) null else item.nullableString("map_style_url"),
                isDefault = item.opt("is_default") as? Boolean ?: error("invalid default field"),
                lastConnectedAtMillis = item.nullableLong("last_connected_at"),
            ).also { profile -> profile.validate() }
        }
        require(profiles.map { it.profileId }.distinct().size == profiles.size)
        require(profiles.count { it.isDefault } <= 1)
        return profiles.sortedWith(
            compareByDescending<ServerProfile> { it.lastConnectedAtMillis ?: Long.MIN_VALUE }
                .thenBy { it.displayName.lowercase() },
        )
    }

    private fun ServerProfile.validate() {
        require(java.util.UUID.fromString(profileId).toString() == profileId)
        require(displayName.isNotBlank() && displayName.codePointCount(0, displayName.length) <= MAX_NAME_LENGTH)
        require(displayName == displayName.trim())
        require(displayName.none { Character.isISOControl(it) })
        require(ServerUrl.canonicalize(baseUrl) == baseUrl)
        if (instanceId != null) require(java.util.UUID.fromString(instanceId).toString() == instanceId)
        require((instanceId == null) == (apiVersion == null))
        require(mapStyleUrl == null || ServerUrl.canonicalizeMapStyleUrl(mapStyleUrl) == mapStyleUrl)
        require(apiVersion == null || apiVersion > 0)
        require(lastConnectedAtMillis == null || lastConnectedAtMillis >= 0)
    }

    private fun JSONObject.nullableString(key: String): String? {
        val value = opt(key)
        if (value == null || value == JSONObject.NULL) return null
        return value as? String ?: error("invalid profile field")
    }

    private fun JSONObject.requiredString(key: String): String =
        opt(key) as? String ?: error("invalid profile field")

    private fun JSONObject.nullableInt(key: String): Int? {
        val value = opt(key)
        if (value == null || value == JSONObject.NULL) return null
        val number = value as? Number ?: error("invalid profile field")
        return number.toString().toIntOrNull() ?: error("invalid profile field")
    }

    private fun JSONObject.nullableLong(key: String): Long? {
        val value = opt(key)
        if (value == null || value == JSONObject.NULL) return null
        val number = value as? Number ?: error("invalid profile field")
        return number.toString().toLongOrNull() ?: error("invalid profile field")
    }

    private companion object {
        const val SCHEMA_VERSION = 2
        const val LEGACY_SCHEMA_VERSION = 1
        const val MAX_NAME_LENGTH = 80
        val SUPPORTED_SCHEMA_VERSIONS = setOf(LEGACY_SCHEMA_VERSION, SCHEMA_VERSION)
        val ROOT_FIELDS = setOf("schema_version", "profiles")
        val LEGACY_PROFILE_FIELDS = setOf(
            "profile_id",
            "display_name",
            "base_url",
            "instance_id",
            "api_version",
            "is_default",
            "last_connected_at",
        )
        val PROFILE_FIELDS = LEGACY_PROFILE_FIELDS + "map_style_url"
        val PROFILES_KEY = stringPreferencesKey("profiles_json_v1")
    }
}

private val Context.serverProfilesDataStore by preferencesDataStore(name = "orbit_server_profiles_v1")
