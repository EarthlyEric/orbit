package dev.orbit.selfhosted.feature.places

import android.os.Bundle
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.AddLocationAlt
import androidx.compose.material.icons.rounded.BusinessCenter
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.ExpandLess
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.Place
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.School
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.android.gms.maps.CameraUpdateFactory
import com.google.android.gms.maps.GoogleMap
import com.google.android.gms.maps.MapView
import com.google.android.gms.maps.model.BitmapDescriptorFactory
import com.google.android.gms.maps.model.Circle
import com.google.android.gms.maps.model.CircleOptions
import com.google.android.gms.maps.model.LatLng
import com.google.android.gms.maps.model.MapStyleOptions
import com.google.android.gms.maps.model.Marker
import com.google.android.gms.maps.model.MarkerOptions
import dev.orbit.selfhosted.BuildConfig
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitEmptyState
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitSectionHeader
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.orbitSwitchColors
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.location.LocationTransientException
import dev.orbit.selfhosted.core.place.GeofenceOption
import dev.orbit.selfhosted.core.place.GeofenceSubscription
import dev.orbit.selfhosted.core.place.OwnedPlace
import dev.orbit.selfhosted.core.place.PlaceDataSource
import dev.orbit.selfhosted.core.place.PlaceInput
import dev.orbit.selfhosted.core.place.PlaceUpdate
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SocialRepository
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private data class PlaceFriend(val id: String, val name: String)

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun PlacesPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: PlaceDataSource,
    socialRepository: SocialRepository,
    onSessionExpired: () -> Unit,
    onBack: () -> Unit,
    mapsApiKeyConfigured: Boolean = BuildConfig.MAPS_API_KEY_CONFIGURED,
) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val snackbar = remember { SnackbarHostState() }
    val genericError = stringResource(R.string.m5_places_error)
    val deniedError = stringResource(R.string.m5_places_denied)
    val invalidError = stringResource(R.string.m5_places_invalid)
    val invalidAliasError = stringResource(R.string.m5_places_alias_invalid)
    var places by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<OwnedPlace>?>(null) }
    var friends by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<PlaceFriend>>(emptyList()) }
    var selectedOwnerId by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var options by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<GeofenceOption>?>(null) }
    var subscriptions by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<GeofenceSubscription>>(emptyList())
    }
    var aliases by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<Map<String, String>>(emptyMap()) }
    var loading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var busy by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var error by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var formError by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var showEditor by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var editingId by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var name by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("") }
    var iconKey by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("home") }
    var latitude by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("") }
    var longitude by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("") }
    var radius by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("150") }
    var priority by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("0") }
    var enabled by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var deleteTarget by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<OwnedPlace?>(null) }
    var showAdvanced by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var mapDisclosureAccepted by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }

    fun notify(message: Int) {
        scope.launch { snackbar.showSnackbar(context.getString(message)) }
    }

    fun handleFailure(cause: Exception) {
        if (cause is CancellationException) throw cause
        places = null
        options = null
        subscriptions = emptyList()
        friends = emptyList()
        selectedOwnerId = null
        when (cause) {
            is AuthUnauthorizedException -> onSessionExpired()
            is AuthForbiddenException -> error = deniedError
            is LocationTransientException -> {
                aliases = emptyMap()
                error = genericError
            }
            else -> {
                aliases = emptyMap()
                error = genericError
            }
        }
    }

    suspend fun loadFriendOptions(ownerId: String) {
        selectedOwnerId = ownerId
        options = null
        subscriptions = emptyList()
        aliases = emptyMap()
        error = null
        try {
            val nextOptions = repository.options(server, profile.id, ownerId)
            val nextSubscriptions = repository.subscriptions(server, profile.id, ownerId)
            options = nextOptions
            subscriptions = nextSubscriptions
            aliases = nextSubscriptions.associate { it.placeId to it.alias }
        } catch (cause: Exception) {
            handleFailure(cause)
        }
    }

    suspend fun load() {
        loading = true
        error = null
        places = null
        try {
            places = repository.listOwned(server, profile.id)
            val social = socialRepository.load(server, profile.id)
            friends = social.friendships
                .asSequence()
                .filter { it.status == "accepted" }
                .mapNotNull { friendship -> friendship.toPlaceFriend(profile.id) }
                .distinctBy { it.id }
                .sortedBy { it.name.lowercase(Locale.ROOT) }
                .toList()
            if (selectedOwnerId != null && friends.none { it.id == selectedOwnerId }) {
                selectedOwnerId = null
                options = null
                subscriptions = emptyList()
            }
            selectedOwnerId?.let { loadFriendOptions(it) }
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            loading = false
        }
    }

    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) { load() }
    DisposableEffect(server.instanceId, server.baseUrl, profile.id) {
        onDispose {
            repository.cancel(server)
            socialRepository.cancel(server)
        }
    }

    fun openEditor(place: OwnedPlace?) {
        formError = null
        showAdvanced = false
        editingId = place?.id
        name = place?.name.orEmpty()
        iconKey = place?.iconKey ?: "home"
        latitude = place?.latitude?.toString().orEmpty()
        longitude = place?.longitude?.toString().orEmpty()
        radius = (place?.radiusMeters ?: 150).toString()
        priority = (place?.priority ?: 0).toString()
        enabled = place?.enabled ?: true
        showEditor = true
    }

    fun savePlace() {
        val lat = latitude.toDoubleOrNull()
        val lon = longitude.toDoubleOrNull()
        val radiusMeters = radius.toIntOrNull()
        val priorityValue = priority.toIntOrNull()
        if (name.isBlank() || lat == null || lat !in -90.0..90.0 || lon == null || lon !in -180.0..180.0 ||
            radiusMeters == null || radiusMeters !in 50..5000 || priorityValue == null || priorityValue !in -100..100
        ) {
            formError = invalidError
            return
        }
        scope.launch {
            busy = true
            formError = null
            try {
                val id = editingId
                if (id == null) {
                    repository.create(
                        server,
                        profile.id,
                        PlaceInput(name.trim(), iconKey, lat, lon, radiusMeters, priorityValue, enabled),
                    )
                } else {
                    repository.update(
                        server,
                        profile.id,
                        id,
                        PlaceUpdate(
                            name = name.trim(),
                            iconKey = iconKey,
                            latitude = lat,
                            longitude = lon,
                            radiusMeters = radiusMeters,
                            priority = priorityValue,
                            enabled = enabled,
                        ),
                    )
                }
                showEditor = false
                editingId = null
                notify(R.string.m5_places_saved)
                load()
            } catch (cause: Exception) {
                showEditor = false
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun saveSubscription(option: GeofenceOption) {
        val alias = aliases[option.placeId].orEmpty().trim()
        if (alias.isBlank() || alias.length > 80 || alias.any { it.isISOControl() }) {
            formError = invalidAliasError
            return
        }
        val ownerId = selectedOwnerId ?: return
        scope.launch {
            busy = true
            formError = null
            try {
                repository.setSubscription(server, profile.id, ownerId, option.placeId, alias, true)
                loadFriendOptions(ownerId)
                notify(R.string.m5_places_saved)
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun removeSubscription(option: GeofenceOption) {
        val ownerId = selectedOwnerId ?: return
        scope.launch {
            busy = true
            formError = null
            try {
                repository.deleteSubscription(server, profile.id, ownerId, option.placeId)
                loadFriendOptions(ownerId)
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    val ownedPlaces = places.orEmpty()
    Scaffold(
        snackbarHost = { SnackbarHost(snackbar, modifier = Modifier.testTag("places-notice")) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets(0),
        topBar = {
            OrbitTopAppBar(
                title = stringResource(R.string.m5_places_title),
                actions = {
                    IconButton(onClick = { scope.launch { load() } }, enabled = !busy && !loading) {
                        Icon(Icons.Rounded.Refresh, contentDescription = stringResource(R.string.location_refresh))
                    }
                },
            )
        },
        floatingActionButton = {
            if (ownedPlaces.isNotEmpty()) {
                ExtendedFloatingActionButton(
                    onClick = { openEditor(null) },
                    icon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                    text = { Text(stringResource(R.string.m5_places_add)) },
                    modifier = Modifier.testTag("places-add"),
                )
            }
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xxl * 3),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            error?.let {
                OrbitInlineMessage(
                    text = it,
                    tone = OrbitStatusTone.Error,
                    modifier = Modifier.testTag("places-error"),
                    action = {
                        TextButton(onClick = { scope.launch { load() } }) {
                            Text(stringResource(R.string.friends_retry))
                        }
                    },
                )
            }
            if (loading && places == null) {
                OrbitLoadingState()
            } else if (ownedPlaces.isEmpty() && error == null) {
                OrbitEmptyState(
                    title = stringResource(R.string.m5_places_empty_title),
                    description = stringResource(R.string.m5_places_empty),
                    icon = Icons.Rounded.AddLocationAlt,
                    modifier = Modifier.padding(vertical = OrbitSpacing.xl),
                    action = {
                        OrbitButton(
                            text = stringResource(R.string.m5_places_add),
                            onClick = { openEditor(null) },
                            leadingIcon = { Icon(Icons.Rounded.Add, contentDescription = null) },
                            modifier = Modifier.testTag("places-add"),
                        )
                    },
                )
            } else if (ownedPlaces.isNotEmpty()) {
                OrbitSectionHeader(stringResource(R.string.places_section_mine))
                OrbitGroup {
                    ownedPlaces.forEachIndexed { index, place ->
                        if (index > 0) OrbitGroupDivider()
                        PlaceRow(place = place, enabled = !busy, onClick = { openEditor(place) })
                    }
                }
            }

            if (places != null) {
                OrbitSectionHeader(stringResource(R.string.m5_places_friends))
                if (friends.isEmpty()) {
                    Text(
                        stringResource(R.string.m5_places_no_friends),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = OrbitSpacing.xs),
                    )
                } else {
                    OrbitGroup {
                        friends.forEachIndexed { index, friend ->
                            if (index > 0) OrbitGroupDivider()
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(enabled = !busy) {
                                        formError = null
                                        scope.launch { loadFriendOptions(friend.id) }
                                    }
                                    .heightIn(min = OrbitSpacing.xxl * 2)
                                    .padding(horizontal = OrbitSpacing.lg)
                                    .testTag("places-friend-${friend.id}"),
                                horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                OrbitAvatar(name = friend.name, seed = friend.id)
                                Text(
                                    friend.name,
                                    style = MaterialTheme.typography.titleSmall,
                                    modifier = Modifier.weight(1f),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Icon(
                                    Icons.Rounded.ChevronRight,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    if (showEditor) {
        PlaceEditorSheet(
            editing = editingId != null,
            name = name,
            onNameChange = { name = it },
            iconKey = iconKey,
            onIconChange = { iconKey = it },
            latitude = latitude,
            longitude = longitude,
            onLatitudeChange = { latitude = it },
            onLongitudeChange = { longitude = it },
            radius = radius,
            onRadiusChange = { radius = it },
            priority = priority,
            onPriorityChange = { priority = it },
            enabled = enabled,
            onEnabledChange = { enabled = it },
            showAdvanced = showAdvanced,
            onToggleAdvanced = { showAdvanced = !showAdvanced },
            mapsApiKeyConfigured = mapsApiKeyConfigured,
            mapDisclosureAccepted = mapDisclosureAccepted,
            onAcceptMap = { mapDisclosureAccepted = true },
            busy = busy,
            error = formError,
            onSave = ::savePlace,
            onDelete = {
                deleteTarget = places.orEmpty().firstOrNull { it.id == editingId }
            },
            onDismiss = { showEditor = false },
        )
    }

    val selectedFriend = friends.firstOrNull { it.id == selectedOwnerId }
    if (selectedFriend != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = {
                selectedOwnerId = null
                options = null
                subscriptions = emptyList()
                aliases = emptyMap()
            },
            sheetState = sheetState,
            containerColor = MaterialTheme.colorScheme.surfaceContainer,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = OrbitSpacing.xl)
                    .padding(bottom = OrbitSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            ) {
                Text(
                    stringResource(R.string.places_friend_places, selectedFriend.name),
                    style = MaterialTheme.typography.headlineSmall,
                )
                formError?.let { OrbitInlineMessage(it, OrbitStatusTone.Error) }
                val available = options
                when {
                    available == null && loading -> OrbitLoadingState()
                    available == null -> OrbitInlineMessage(deniedError, OrbitStatusTone.Error)
                    available.isEmpty() -> Text(
                        stringResource(R.string.m5_places_options_empty),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    else -> available.forEachIndexed { index, option ->
                        val subscription = subscriptions.firstOrNull {
                            it.placeId == option.placeId && it.enabled
                        }
                        GeofenceOptionRow(
                            index = index,
                            alias = aliases[option.placeId].orEmpty(),
                            onAliasChange = { value -> aliases = aliases + (option.placeId to value) },
                            subscribed = subscription != null,
                            busy = busy,
                            onSubscribe = { saveSubscription(option) },
                            onUnsubscribe = { removeSubscription(option) },
                        )
                    }
                }
            }
        }
    }

    deleteTarget?.let { place ->
        AlertDialog(
            onDismissRequest = { deleteTarget = null },
            title = { Text(stringResource(R.string.m5_places_delete_title)) },
            text = { Text(stringResource(R.string.m5_places_delete_confirmation)) },
            confirmButton = {
                TextButton(
                    onClick = {
                        deleteTarget = null
                        showEditor = false
                        scope.launch {
                            busy = true
                            error = null
                            try {
                                repository.delete(server, profile.id, place.id)
                                editingId = null
                                notify(R.string.m5_places_deleted)
                                load()
                            } catch (cause: Exception) {
                                handleFailure(cause)
                            } finally {
                                busy = false
                            }
                        }
                    },
                ) { Text(stringResource(R.string.m5_places_delete), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { deleteTarget = null }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }
}

@Composable
private fun PlaceRow(place: OwnedPlace, enabled: Boolean, onClick: () -> Unit) {
    val supporting = buildString {
        append(placeIconLabel(place.iconKey))
        append(" · ")
        append(stringResource(R.string.m5_places_radius_value, place.radiusMeters))
        if (!place.enabled) {
            append(" · ")
            append(stringResource(R.string.m5_places_disabled_state))
        }
    }
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled, onClick = onClick)
            .heightIn(min = OrbitSpacing.xxl * 2)
            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm)
            .alpha(if (place.enabled) 1f else 0.6f)
            .testTag("place-row-${place.id}"),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xl + OrbitSpacing.md)
                .clip(CircleShape)
                .background(MaterialTheme.colorScheme.primaryContainer),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                placeIcon(place.iconKey),
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onPrimaryContainer,
                modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
            )
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(place.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                supporting,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Icon(
            Icons.Rounded.ChevronRight,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
private fun PlaceEditorSheet(
    editing: Boolean,
    name: String,
    onNameChange: (String) -> Unit,
    iconKey: String,
    onIconChange: (String) -> Unit,
    latitude: String,
    longitude: String,
    onLatitudeChange: (String) -> Unit,
    onLongitudeChange: (String) -> Unit,
    radius: String,
    onRadiusChange: (String) -> Unit,
    priority: String,
    onPriorityChange: (String) -> Unit,
    enabled: Boolean,
    onEnabledChange: (Boolean) -> Unit,
    showAdvanced: Boolean,
    onToggleAdvanced: () -> Unit,
    mapsApiKeyConfigured: Boolean,
    mapDisclosureAccepted: Boolean,
    onAcceptMap: () -> Unit,
    busy: Boolean,
    error: String?,
    onSave: () -> Unit,
    onDelete: () -> Unit,
    onDismiss: () -> Unit,
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.xl)
                .padding(bottom = OrbitSpacing.lg),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Text(
                stringResource(if (editing) R.string.m5_places_edit else R.string.m5_places_add),
                style = MaterialTheme.typography.headlineSmall,
            )
            error?.let { OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("places-error")) }
            OutlinedTextField(
                value = name,
                onValueChange = onNameChange,
                label = { Text(stringResource(R.string.m5_places_name)) },
                modifier = Modifier.fillMaxWidth().testTag("place-name"),
                singleLine = true,
                enabled = !busy,
            )
            FlowRow(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                listOf("home", "work", "school", "custom").forEach { key ->
                    val selected = iconKey == key
                    FilterChip(
                        selected = selected,
                        onClick = { onIconChange(key) },
                        enabled = !busy,
                        label = { Text(placeIconLabel(key)) },
                        leadingIcon = {
                            Icon(placeIcon(key), contentDescription = null, modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.unit / 2))
                        },
                        modifier = Modifier.testTag("place-icon-$key").semantics { this.selected = selected },
                    )
                }
            }

            if (mapsApiKeyConfigured && mapDisclosureAccepted) {
                PlacePickerMap(
                    latitude = latitude.toDoubleOrNull(),
                    longitude = longitude.toDoubleOrNull(),
                    radiusMeters = radius.toDoubleOrNull() ?: 150.0,
                    onLocationSelected = { lat, lon ->
                        onLatitudeChange(String.format(Locale.ROOT, "%.6f", lat))
                        onLongitudeChange(String.format(Locale.ROOT, "%.6f", lon))
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .aspectRatio(1.4f)
                        .clip(MaterialTheme.shapes.large),
                )
            } else if (mapsApiKeyConfigured) {
                OrbitGroup {
                    Row(
                        modifier = Modifier.padding(start = OrbitSpacing.lg, end = OrbitSpacing.sm, top = OrbitSpacing.sm, bottom = OrbitSpacing.sm),
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Icons.Rounded.Map, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                stringResource(
                                    if (latitude.isNotBlank() && longitude.isNotBlank()) {
                                        R.string.places_location_set
                                    } else {
                                        R.string.places_location_unset
                                    },
                                ),
                                style = MaterialTheme.typography.titleSmall,
                            )
                            Text(
                                stringResource(R.string.m5_places_map_privacy),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        TextButton(onClick = onAcceptMap, modifier = Modifier.testTag("place-map-open")) {
                            Text(stringResource(R.string.m5_places_map_open))
                        }
                    }
                }
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs)) {
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            Icons.Rounded.Place,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(OrbitSpacing.lg),
                        )
                        Text(
                            stringResource(R.string.m5_places_map_unavailable),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    CoordinateFields(latitude, longitude, onLatitudeChange, onLongitudeChange, !busy)
                }
            }

            Column {
                Text(
                    stringResource(R.string.m5_places_radius_value, radius.toIntOrNull() ?: 150),
                    style = MaterialTheme.typography.titleSmall,
                )
                Slider(
                    value = (radius.toFloatOrNull() ?: 150f).coerceIn(50f, 5000f),
                    onValueChange = { onRadiusChange((it / 10f).roundToInt().times(10).toString()) },
                    valueRange = 50f..5000f,
                    enabled = !busy,
                    modifier = Modifier.fillMaxWidth().testTag("place-radius-slider"),
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    stringResource(R.string.m5_places_enabled),
                    style = MaterialTheme.typography.titleSmall,
                    modifier = Modifier.weight(1f),
                )
                Switch(
                    colors = orbitSwitchColors(),
                    checked = enabled,
                    onCheckedChange = onEnabledChange,
                    enabled = !busy,
                    modifier = Modifier.testTag("place-enabled"),
                )
            }

            Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(MaterialTheme.shapes.small)
                        .clickable(onClick = onToggleAdvanced)
                        .heightIn(min = OrbitSpacing.minTouchTarget),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        stringResource(R.string.m5_places_advanced),
                        style = MaterialTheme.typography.titleSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(
                        if (showAdvanced) Icons.Rounded.ExpandLess else Icons.Rounded.ExpandMore,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (showAdvanced) {
                    if (mapsApiKeyConfigured) {
                        CoordinateFields(latitude, longitude, onLatitudeChange, onLongitudeChange, !busy)
                    }
                    OutlinedTextField(
                        value = priority,
                        onValueChange = onPriorityChange,
                        label = { Text(stringResource(R.string.m5_places_priority)) },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        enabled = !busy,
                    )
                }
            }

            Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs)) {
                OrbitButton(
                    text = stringResource(R.string.m5_places_save),
                    onClick = onSave,
                    enabled = !busy,
                    modifier = Modifier.fillMaxWidth().testTag("place-save"),
                )
                if (editing) {
                    OrbitButton(
                        text = stringResource(R.string.m5_places_delete),
                        onClick = onDelete,
                        enabled = !busy,
                        style = OrbitButtonStyle.Text,
                        modifier = Modifier.fillMaxWidth().testTag("place-delete"),
                    )
                }
            }
        }
    }
}

@Composable
private fun CoordinateFields(
    latitude: String,
    longitude: String,
    onLatitudeChange: (String) -> Unit,
    onLongitudeChange: (String) -> Unit,
    enabled: Boolean,
) {
    Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
        OutlinedTextField(
            value = latitude,
            onValueChange = onLatitudeChange,
            label = { Text(stringResource(R.string.m5_places_latitude)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            modifier = Modifier.weight(1f).testTag("place-latitude"),
            singleLine = true,
            enabled = enabled,
        )
        OutlinedTextField(
            value = longitude,
            onValueChange = onLongitudeChange,
            label = { Text(stringResource(R.string.m5_places_longitude)) },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            modifier = Modifier.weight(1f).testTag("place-longitude"),
            singleLine = true,
            enabled = enabled,
        )
    }
}

@Composable
private fun GeofenceOptionRow(
    index: Int,
    alias: String,
    onAliasChange: (String) -> Unit,
    subscribed: Boolean,
    busy: Boolean,
    onSubscribe: () -> Unit,
    onUnsubscribe: () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
        OutlinedTextField(
            value = alias,
            onValueChange = onAliasChange,
            label = { Text(stringResource(R.string.m5_places_option_label, index + 1)) },
            placeholder = { Text(stringResource(R.string.m5_places_alias)) },
            modifier = Modifier.fillMaxWidth().testTag("geofence-alias-${index + 1}"),
            singleLine = true,
            enabled = !busy,
        )
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm, Alignment.End),
        ) {
            if (subscribed) {
                TextButton(
                    onClick = onUnsubscribe,
                    enabled = !busy,
                    modifier = Modifier.testTag("unsubscribe-place-${index + 1}"),
                ) { Text(stringResource(R.string.m5_places_unsubscribe), color = MaterialTheme.colorScheme.error) }
            }
            FilledTonalButton(
                onClick = onSubscribe,
                enabled = !busy,
                modifier = Modifier.testTag("subscribe-place-${index + 1}"),
            ) {
                Text(
                    stringResource(
                        if (subscribed) R.string.m5_places_update_subscription else R.string.m5_places_subscribe,
                    ),
                )
            }
        }
    }
}

@Composable
private fun PlacePickerMap(
    latitude: Double?,
    longitude: Double?,
    radiusMeters: Double,
    onLocationSelected: (Double, Double) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val primary = MaterialTheme.colorScheme.primary
    val mapView = remember {
        MapView(context).apply { onCreate(Bundle()) }
    }
    var map by remember { mutableStateOf<GoogleMap?>(null) }
    var marker by remember { mutableStateOf<Marker?>(null) }
    var circle by remember { mutableStateOf<Circle?>(null) }
    var cameraInitialized by remember { mutableStateOf(false) }

    AndroidView(
        factory = {
            mapView.apply {
                getMapAsync { googleMap ->
                    googleMap.uiSettings.isMapToolbarEnabled = false
                    googleMap.setMapStyle(
                        MapStyleOptions.loadRawResourceStyle(context, R.raw.map_style_dark),
                    )
                    googleMap.setOnMapClickListener { position ->
                        onLocationSelected(position.latitude, position.longitude)
                    }
                    googleMap.setOnMarkerDragListener(
                        object : GoogleMap.OnMarkerDragListener {
                            override fun onMarkerDragStart(value: Marker) = Unit
                            override fun onMarkerDrag(value: Marker) = Unit
                            override fun onMarkerDragEnd(value: Marker) {
                                onLocationSelected(value.position.latitude, value.position.longitude)
                            }
                        },
                    )
                    map = googleMap
                }
            }
        },
        modifier = modifier.testTag("place-map-picker"),
    )

    LaunchedEffect(map, latitude, longitude, radiusMeters, primary) {
        val currentMap = map ?: return@LaunchedEffect
        val position = if (latitude != null && longitude != null) LatLng(latitude, longitude) else null
        if (position == null) {
            marker?.remove()
            marker = null
            circle?.remove()
            circle = null
            if (!cameraInitialized) {
                currentMap.moveCamera(CameraUpdateFactory.newLatLngZoom(LatLng(0.0, 0.0), 2f))
                cameraInitialized = true
            }
        } else {
            val currentMarker = marker ?: currentMap.addMarker(
                MarkerOptions()
                    .position(position)
                    .draggable(true)
                    .icon(BitmapDescriptorFactory.defaultMarker(BitmapDescriptorFactory.HUE_VIOLET)),
            )?.also { marker = it }
            currentMarker?.position = position
            val currentCircle = circle ?: currentMap.addCircle(
                CircleOptions()
                    .center(position)
                    .radius(radiusMeters)
                    .strokeColor(primary.toArgb())
                    .fillColor(primary.copy(alpha = 0.16f).toArgb()),
            ).also { circle = it }
            currentCircle.center = position
            currentCircle.radius = radiusMeters
            if (!cameraInitialized) {
                currentMap.moveCamera(CameraUpdateFactory.newLatLngZoom(position, 15f))
                cameraInitialized = true
            }
        }
    }

    DisposableEffect(lifecycle, mapView) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> mapView.onStart()
                Lifecycle.Event.ON_RESUME -> mapView.onResume()
                Lifecycle.Event.ON_PAUSE -> mapView.onPause()
                Lifecycle.Event.ON_STOP -> mapView.onStop()
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            lifecycle.removeObserver(observer)
            marker?.remove()
            circle?.remove()
            mapView.onDestroy()
        }
    }
}

private fun placeIcon(key: String) = when (key) {
    "home" -> Icons.Rounded.Home
    "work" -> Icons.Rounded.BusinessCenter
    "school" -> Icons.Rounded.School
    else -> Icons.Rounded.AddLocationAlt
}

@Composable
private fun placeIconLabel(key: String): String = stringResource(
    when (key) {
        "home" -> R.string.m5_place_icon_home
        "work" -> R.string.m5_place_icon_work
        "school" -> R.string.m5_place_icon_school
        else -> R.string.m5_place_icon_custom
    },
)

private fun Friendship.toPlaceFriend(userId: String): PlaceFriend? = when (userId) {
    requesterId -> PlaceFriend(addresseeId, displayName)
    addresseeId -> PlaceFriend(requesterId, displayName)
    else -> null
}
