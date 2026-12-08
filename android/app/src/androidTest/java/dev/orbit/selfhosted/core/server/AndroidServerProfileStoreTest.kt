package dev.orbit.selfhosted.core.server

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.test.core.app.ApplicationProvider
import android.content.Context
import java.io.File
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.fail
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import androidx.test.ext.junit.runners.AndroidJUnit4

@RunWith(AndroidJUnit4::class)
class AndroidServerProfileStoreTest {
    @Test
    fun profileCrudPersistsOnlyProfileFieldsAcrossDataStoreReopen() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val file = File(context.cacheDir, "server-profiles-${UUID.randomUUID()}.preferences_pb")
        val firstScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val secondScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val firstStore = AndroidServerProfileStore(
                PreferenceDataStoreFactory.create(
                    scope = firstScope,
                    produceFile = { file },
                ),
            )
            val offline = ServerProfile(
                profileId = "c72afe01-00b0-4000-8000-000000000001",
                displayName = "Offline test",
                baseUrl = "https://offline.example.invalid/orbit",
            )
            val connected = offline.copy(
                profileId = "b4b22bc6-3f98-4e4d-929d-90973af99f3b",
                displayName = "Connected test",
                baseUrl = "https://connected.example.invalid/prefix",
                instanceId = "0b8f6bc6-6238-4ab6-8fe9-e880cb5ad17e",
                apiVersion = 1,
                mapStyleUrl = "https://tiles.example.invalid/style.json",
                lastConnectedAtMillis = 1_800_000_000_000L,
            )
            firstStore.upsert(offline)
            firstStore.upsert(connected)
            firstStore.setDefault(connected.profileId)
            assertEquals(connected.profileId, firstStore.profiles.first().single { it.isDefault }.profileId)
            firstStore.delete(offline.profileId)
            firstScope.coroutineContext[kotlinx.coroutines.Job]?.cancelAndJoin()

            val reopened = AndroidServerProfileStore(
                PreferenceDataStoreFactory.create(
                    scope = secondScope,
                    produceFile = { file },
                ),
            )
            val persisted = reopened.profiles.first().single()
            assertEquals(connected.copy(isDefault = true), persisted)
            assertTrue(file.exists())
            val serialized = file.readBytes().toString(Charsets.ISO_8859_1)
            assertTrue(serialized.contains("connected.example.invalid"))
            assertFalse(serialized.contains("access_token"))
            assertFalse(serialized.contains("refresh_token"))
            reopened.delete(connected.profileId)
            assertTrue(reopened.profiles.first().isEmpty())
        } finally {
            firstScope.coroutineContext[kotlinx.coroutines.Job]?.cancelAndJoin()
            secondScope.coroutineContext[kotlinx.coroutines.Job]?.cancelAndJoin()
            file.delete()
            File(file.parentFile, "${file.name}.tmp").delete()
        }
    }

    @Test
    fun legacyProfileSchemaLoadsWithNoMapStyle() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val file = File(context.cacheDir, "server-profiles-v1-${UUID.randomUUID()}.preferences_pb")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val dataStore = PreferenceDataStoreFactory.create(
                scope = scope,
                produceFile = { file },
            )
            dataStore.edit { preferences ->
                preferences[stringPreferencesKey("profiles_json_v1")] =
                    """{"schema_version":1,"profiles":[{"profile_id":"c72afe01-00b0-4000-8000-000000000001","display_name":"Legacy","base_url":"https://legacy.example.invalid","instance_id":null,"api_version":null,"is_default":false,"last_connected_at":null}]}"""
            }
            val profile = AndroidServerProfileStore(dataStore).profiles.first().single()
            assertEquals(null, profile.mapStyleUrl)
        } finally {
            scope.coroutineContext[kotlinx.coroutines.Job]?.cancelAndJoin()
            file.delete()
            File(file.parentFile, "${file.name}.tmp").delete()
        }
    }

    @Test
    fun unknownCredentialFieldsFailClosedInsteadOfBeingLoadedAsProfileData() = runBlocking {
        val context = ApplicationProvider.getApplicationContext<Context>()
        val file = File(context.cacheDir, "server-profiles-invalid-${UUID.randomUUID()}.preferences_pb")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val dataStore = PreferenceDataStoreFactory.create(
                scope = scope,
                produceFile = { file },
            )
            dataStore.edit { preferences ->
                preferences[stringPreferencesKey("profiles_json_v1")] =
                    """{"schema_version":1,"profiles":[],"access_token":"synthetic-secret"}"""
            }
            try {
                AndroidServerProfileStore(dataStore).profiles.first()
                fail("unknown credential fields must be rejected")
            } catch (_: IllegalArgumentException) {
                assertFalse(file.readBytes().isEmpty())
            }
        } finally {
            scope.coroutineContext[kotlinx.coroutines.Job]?.cancelAndJoin()
            file.delete()
            File(file.parentFile, "${file.name}.tmp").delete()
        }
    }
}
