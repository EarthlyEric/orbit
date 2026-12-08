package dev.orbit.selfhosted.feature.history

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.HistoryToggleOff
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Route
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Slider
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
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
import dev.orbit.selfhosted.core.location.LocationHistoryDataSource
import dev.orbit.selfhosted.core.location.LocationHistoryPoint
import dev.orbit.selfhosted.core.location.LocationHistoryPreferences
import dev.orbit.selfhosted.core.location.LocationHistoryRoutePage
import dev.orbit.selfhosted.core.location.LocationHistoryTrip
import dev.orbit.selfhosted.core.location.LocationTransientException
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.Locale
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private val historyRanges = listOf(
    0L to R.string.history_range_today,
    2L to R.string.history_range_3d,
    6L to R.string.history_range_7d,
)

@Composable
fun HistoryPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: LocationHistoryDataSource,
    onSessionExpired: () -> Unit,
    onBack: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val genericError = stringResource(R.string.history_error)
    val offlineError = stringResource(R.string.history_offline)
    val deniedError = stringResource(R.string.history_denied)
    val invalidRange = stringResource(R.string.history_invalid_range)
    val invalidPreferences = stringResource(R.string.history_invalid_preferences)
    val preferencesSavedNotice = stringResource(R.string.history_preferences_saved)
    val clearSuccessNotice = stringResource(R.string.history_clear_success)
    val historySwitchLabel = stringResource(R.string.history_enable)
    var preferences by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<LocationHistoryPreferences?>(null)
    }
    var retentionDraft by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("30") }
    var trips by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<LocationHistoryTrip>>(emptyList())
    }
    var nextTripCursor by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var selectedTrip by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<LocationHistoryTrip?>(null)
    }
    var routePoints by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<LocationHistoryPoint>>(emptyList())
    }
    var nextRouteCursor by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var rangeDays by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(6L) }
    var loading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var busy by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var tripsLoaded by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var routeLoading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var playing by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var playbackIndex by remember(server.instanceId, server.baseUrl, profile.id) { mutableIntStateOf(0) }
    var error by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var showEnableConfirmation by remember(server.instanceId, profile.id) { mutableStateOf(false) }
    var showClearConfirmation by remember(server.instanceId, profile.id) { mutableStateOf(false) }
    var menuOpen by remember { mutableStateOf(false) }

    fun notify(message: String) {
        scope.launch { snackbar.showSnackbar(message) }
    }

    fun handleFailure(cause: Exception) {
        when (cause) {
            is CancellationException -> throw cause
            is AuthUnauthorizedException -> {
                trips = emptyList()
                selectedTrip = null
                routePoints = emptyList()
                onSessionExpired()
            }
            is AuthForbiddenException -> {
                trips = emptyList()
                nextTripCursor = null
                selectedTrip = null
                routePoints = emptyList()
                nextRouteCursor = null
                playing = false
                error = deniedError
            }
            is LocationTransientException -> error = offlineError
            else -> error = genericError
        }
    }

    suspend fun loadPreferences() {
        loading = true
        error = null
        try {
            val loaded = repository.preferences(server, profile.id)
            preferences = loaded
            retentionDraft = loaded.retentionDays.toString()
            if (!loaded.enabled) {
                trips = emptyList()
                nextTripCursor = null
                selectedTrip = null
                routePoints = emptyList()
            }
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            loading = false
        }
    }

    suspend fun loadTrips(append: Boolean = false) {
        val prefs = preferences ?: return
        if (!prefs.enabled) {
            trips = emptyList()
            nextTripCursor = null
            return
        }
        val today = LocalDate.now(ZoneOffset.UTC)
        val range = parseHistoryRange(today.minusDays(rangeDays).toString(), today.toString())
        if (range == null) {
            error = invalidRange
            return
        }
        busy = true
        error = null
        try {
            val page = repository.trips(
                context = server,
                expectedUserId = profile.id,
                from = range.first,
                to = range.second,
                limit = 50,
                cursor = if (append) nextTripCursor else null,
            )
            trips = if (append) trips + page.items else page.items
            nextTripCursor = page.nextCursor
            tripsLoaded = true
            if (!page.historyEnabled) {
                preferences = prefs.copy(enabled = false)
                trips = emptyList()
                selectedTrip = null
                routePoints = emptyList()
            }
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            busy = false
        }
    }

    suspend fun loadRoute(trip: LocationHistoryTrip, append: Boolean = false) {
        if (!append) {
            selectedTrip = trip
            routePoints = emptyList()
            nextRouteCursor = null
            playbackIndex = 0
            playing = false
        }
        routeLoading = true
        error = null
        try {
            val page: LocationHistoryRoutePage = repository.route(
                context = server,
                expectedUserId = profile.id,
                tripId = trip.id,
                limit = 500,
                cursor = if (append) nextRouteCursor else null,
            )
            if (page.tripId != trip.id) {
                throw IllegalStateException("history route response mismatch")
            }
            routePoints = if (append) routePoints + page.points else page.points
            nextRouteCursor = page.nextCursor
            playbackIndex = routePoints.lastIndex.coerceAtLeast(0)
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            routeLoading = false
        }
    }

    suspend fun savePreferences(enabled: Boolean, retentionDays: String = retentionDraft) {
        val days = retentionDays.toIntOrNull()
        val maxDays = preferences?.maxRetentionDays ?: 30
        if (days == null || days !in 1..maxDays) {
            error = invalidPreferences
            return
        }
        busy = true
        error = null
        try {
            val updated = repository.updatePreferences(server, profile.id, enabled, days)
            preferences = updated
            retentionDraft = updated.retentionDays.toString()
            notify(preferencesSavedNotice)
            selectedTrip = null
            routePoints = emptyList()
            trips = emptyList()
            tripsLoaded = false
            nextTripCursor = null
            nextRouteCursor = null
            playing = false
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            busy = false
        }
        if (preferences?.enabled == true) loadTrips()
    }

    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) {
        loadPreferences()
        if (preferences?.enabled == true) loadTrips()
    }
    DisposableEffect(repository, server.instanceId, server.baseUrl, profile.id) {
        onDispose {
            repository.cancel(server)
        }
    }
    LaunchedEffect(playing, routePoints.size) {
        while (playing && routePoints.isNotEmpty() && playbackIndex < routePoints.lastIndex) {
            delay(500)
            playbackIndex = (playbackIndex + 1).coerceAtMost(routePoints.lastIndex)
        }
        if (playbackIndex >= routePoints.lastIndex) playing = false
    }

    val prefs = preferences
    Scaffold(
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets(0),
        topBar = {
            OrbitTopAppBar(
                title = stringResource(R.string.history_title),
                navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
                navigationContentDescription = stringResource(R.string.back),
                onNavigateBack = onBack,
                modifier = Modifier.testTag("history-back"),
                actions = {
                    if (prefs?.enabled == true) {
                        Box {
                            IconButton(onClick = { menuOpen = true }, modifier = Modifier.testTag("history-menu")) {
                                Icon(Icons.Rounded.MoreVert, contentDescription = stringResource(R.string.common_more))
                            }
                            DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            stringResource(R.string.history_clear),
                                            color = MaterialTheme.colorScheme.error,
                                        )
                                    },
                                    onClick = {
                                        menuOpen = false
                                        showClearConfirmation = true
                                    },
                                    enabled = !busy,
                                    modifier = Modifier.testTag("history-clear"),
                                )
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            if (prefs != null) {
                error?.let { OrbitInlineMessage(it, OrbitStatusTone.Error) }
            }
            if (loading) {
                OrbitLoadingState()
            } else if (prefs == null) {
                OrbitEmptyState(
                    title = stringResource(R.string.history_load_error_title),
                    description = error ?: genericError,
                    icon = Icons.Rounded.HistoryToggleOff,
                    modifier = Modifier.padding(top = OrbitSpacing.xxl),
                    action = {
                        OrbitButton(
                            text = stringResource(R.string.friends_retry),
                            style = OrbitButtonStyle.Secondary,
                            onClick = { scope.launch { loadPreferences() } },
                        )
                    },
                )
            } else {
                OrbitGroup {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = OrbitSpacing.xxl * 2)
                            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(stringResource(R.string.history_enable), style = MaterialTheme.typography.titleSmall)
                            Text(
                                if (prefs.enabled) {
                                    stringResource(R.string.history_enabled_supporting, prefs.retentionDays)
                                } else {
                                    stringResource(R.string.history_off_title)
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        Switch(
                            colors = orbitSwitchColors(),
                            checked = prefs.enabled,
                            enabled = !busy,
                            onCheckedChange = { enable ->
                                if (enable) {
                                    showEnableConfirmation = true
                                } else {
                                    scope.launch { savePreferences(enabled = false) }
                                }
                            },
                            modifier = Modifier
                                .testTag("history-enabled")
                                .semantics { contentDescription = historySwitchLabel },
                        )
                    }
                    if (prefs.enabled) {
                        OrbitGroupDivider()
                        Column(
                            modifier = Modifier.padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.md),
                            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
                        ) {
                            Text(
                                stringResource(R.string.history_retention_title),
                                style = MaterialTheme.typography.labelLarge,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            RetentionChips(
                                maxDays = prefs.maxRetentionDays,
                                selected = retentionDraft,
                                enabled = !busy,
                                onSelect = { days ->
                                    if (days.toString() != retentionDraft) {
                                        retentionDraft = days.toString()
                                        scope.launch { savePreferences(enabled = true, retentionDays = days.toString()) }
                                    }
                                },
                            )
                        }
                    }
                }

                if (prefs.enabled) {
                    OrbitSectionHeader(stringResource(R.string.history_route_description))
                    Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                        historyRanges.forEach { (days, label) ->
                            FilterChip(
                                selected = rangeDays == days,
                                onClick = {
                                    if (rangeDays != days) {
                                        rangeDays = days
                                        selectedTrip = null
                                        routePoints = emptyList()
                                        scope.launch { loadTrips() }
                                    }
                                },
                                enabled = !busy,
                                label = { Text(stringResource(label)) },
                                modifier = Modifier.testTag("history-range-${days + 1}"),
                            )
                        }
                    }
                    when {
                        busy && trips.isEmpty() -> OrbitLoadingState()
                        trips.isEmpty() && tripsLoaded && error == null -> Text(
                            stringResource(R.string.history_empty_title),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier
                                .padding(horizontal = OrbitSpacing.xs, vertical = OrbitSpacing.lg)
                                .testTag("history-empty"),
                        )
                        trips.isNotEmpty() -> OrbitGroup {
                            trips.forEachIndexed { index, trip ->
                                if (index > 0) OrbitGroupDivider()
                                val selected = selectedTrip?.id == trip.id
                                TripRow(
                                    trip = trip,
                                    selected = selected,
                                    onClick = {
                                        if (selected) {
                                            selectedTrip = null
                                            routePoints = emptyList()
                                            playing = false
                                        } else {
                                            scope.launch { loadRoute(trip) }
                                        }
                                    },
                                )
                                if (selected) {
                                    RoutePanel(
                                        trip = trip,
                                        points = routePoints,
                                        loading = routeLoading,
                                        playing = playing,
                                        playbackIndex = playbackIndex,
                                        hasMore = nextRouteCursor != null,
                                        onTogglePlay = {
                                            if (playbackIndex >= routePoints.lastIndex) playbackIndex = 0
                                            playing = !playing
                                        },
                                        onScrub = {
                                            playing = false
                                            playbackIndex = it
                                        },
                                        onLoadMore = { scope.launch { loadRoute(trip, append = true) } },
                                    )
                                }
                            }
                        }
                    }
                    if (nextTripCursor != null) {
                        OrbitButton(
                            text = stringResource(R.string.history_load_more),
                            onClick = { scope.launch { loadTrips(append = true) } },
                            enabled = !busy,
                            style = OrbitButtonStyle.Text,
                            modifier = Modifier.fillMaxWidth().testTag("history-load-more-trips"),
                        )
                    }
                }
            }
        }
    }

    if (showEnableConfirmation) {
        AlertDialog(
            onDismissRequest = { showEnableConfirmation = false },
            title = { Text(stringResource(R.string.history_enable_title)) },
            text = {
                Text(
                    stringResource(
                        R.string.history_enable_confirmation,
                        retentionDraft.toIntOrNull() ?: prefs?.retentionDays ?: 30,
                    ),
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        showEnableConfirmation = false
                        scope.launch { savePreferences(enabled = true) }
                    },
                    modifier = Modifier.testTag("history-enable-confirm"),
                ) { Text(stringResource(R.string.history_enable_short)) }
            },
            dismissButton = {
                TextButton(
                    onClick = { showEnableConfirmation = false },
                    modifier = Modifier.testTag("history-enable-dismiss"),
                ) { Text(stringResource(R.string.common_cancel)) }
            },
        )
    }
    if (showClearConfirmation) {
        AlertDialog(
            onDismissRequest = { showClearConfirmation = false },
            title = { Text(stringResource(R.string.history_clear_title)) },
            text = { Text(stringResource(R.string.history_clear_confirmation)) },
            confirmButton = {
                TextButton(
                    enabled = !busy,
                    onClick = {
                        showClearConfirmation = false
                        scope.launch {
                            busy = true
                            error = null
                            try {
                                repository.clear(server, profile.id)
                                trips = emptyList()
                                selectedTrip = null
                                routePoints = emptyList()
                                nextTripCursor = null
                                nextRouteCursor = null
                                playing = false
                                notify(clearSuccessNotice)
                            } catch (cause: Exception) {
                                handleFailure(cause)
                            } finally {
                                busy = false
                            }
                        }
                    },
                    modifier = Modifier.testTag("history-clear-confirm"),
                ) { Text(stringResource(R.string.history_clear_confirm), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { showClearConfirmation = false }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }
}

@Composable
private fun RetentionChips(
    maxDays: Int,
    selected: String,
    enabled: Boolean,
    onSelect: (Int) -> Unit,
) {
    Row(
        modifier = Modifier.testTag("history-retention-days"),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
    ) {
        listOf(7, 30, 90)
            .filter { it <= maxDays }
            .forEach { days ->
                FilterChip(
                    selected = selected == days.toString(),
                    onClick = { onSelect(days) },
                    enabled = enabled,
                    label = { Text(stringResource(R.string.history_retention_option, days)) },
                    modifier = Modifier.testTag("history-retention-$days"),
                )
            }
    }
}

@Composable
private fun TripRow(trip: LocationHistoryTrip, selected: Boolean, onClick: () -> Unit) {
    val details = buildList {
        add(stringResource(R.string.history_trip_distance, trip.estimatedDistanceMeters / 1000.0))
        add(stringResource(R.string.history_trip_samples, trip.sampleCount))
        if (trip.gapCount > 0) add(stringResource(R.string.history_trip_gaps, trip.gapCount))
    }.joinToString(" · ")
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .heightIn(min = OrbitSpacing.xxl * 2)
            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm)
            .testTag("history-trip-${trip.id}"),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xl + OrbitSpacing.md)
                .clip(CircleShape)
                .background(
                    if (selected) {
                        MaterialTheme.colorScheme.primaryContainer
                    } else {
                        MaterialTheme.colorScheme.surfaceContainerHigh
                    },
                ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                Icons.Rounded.Route,
                contentDescription = null,
                tint = if (selected) {
                    MaterialTheme.colorScheme.onPrimaryContainer
                } else {
                    MaterialTheme.colorScheme.onSurfaceVariant
                },
                modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
            )
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                formatTripTime(trip.startAt, trip.endAt),
                style = MaterialTheme.typography.titleSmall,
            )
            Text(
                details,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun RoutePanel(
    trip: LocationHistoryTrip,
    points: List<LocationHistoryPoint>,
    loading: Boolean,
    playing: Boolean,
    playbackIndex: Int,
    hasMore: Boolean,
    onTogglePlay: () -> Unit,
    onScrub: (Int) -> Unit,
    onLoadMore: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = OrbitSpacing.lg, end = OrbitSpacing.lg, bottom = OrbitSpacing.md),
        verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
    ) {
        when {
            loading && points.isEmpty() -> OrbitLoadingState()
            points.isEmpty() -> Text(
                stringResource(R.string.history_route_empty),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            else -> {
                HistoryRouteCanvas(
                    points = points,
                    playbackIndex = playbackIndex,
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(OrbitSpacing.xxl * 6)
                        .clip(MaterialTheme.shapes.medium)
                        .background(MaterialTheme.colorScheme.surfaceContainerHigh),
                )
                Row(
                    horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    FilledTonalIconButton(
                        onClick = onTogglePlay,
                        modifier = Modifier.testTag("history-playback"),
                    ) {
                        Icon(
                            if (playing) Icons.Rounded.Pause else Icons.Rounded.PlayArrow,
                            contentDescription = stringResource(
                                if (playing) R.string.history_pause else R.string.history_play,
                            ),
                        )
                    }
                    Slider(
                        value = playbackIndex.toFloat(),
                        onValueChange = { onScrub(it.roundToInt()) },
                        valueRange = 0f..points.lastIndex.coerceAtLeast(1).toFloat(),
                        enabled = points.size > 1,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        "${playbackIndex + 1}/${points.size}",
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (trip.gapCount > 0) {
                    Text(
                        stringResource(R.string.history_route_gap_notice),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (hasMore) {
                    TextButton(
                        onClick = onLoadMore,
                        enabled = !loading,
                        modifier = Modifier.testTag("history-load-more-route"),
                    ) { Text(stringResource(R.string.history_load_more)) }
                }
            }
        }
    }
}

@Composable
private fun HistoryRouteCanvas(
    points: List<LocationHistoryPoint>,
    playbackIndex: Int,
    modifier: Modifier = Modifier,
) {
    val description = stringResource(R.string.history_route_description)
    val routeColor = MaterialTheme.colorScheme.primary
    val upcomingColor = MaterialTheme.colorScheme.outlineVariant
    val currentPointColor = MaterialTheme.colorScheme.secondary
    Canvas(
        modifier = modifier
            .testTag("history-route-canvas")
            .semantics { contentDescription = description },
    ) {
        if (points.isEmpty()) return@Canvas
        val latitudes = points.map { it.latitude }
        val longitudes = points.map { it.longitude }
        val minLatitude = latitudes.minOrNull() ?: return@Canvas
        val maxLatitude = latitudes.maxOrNull() ?: return@Canvas
        val minLongitude = longitudes.minOrNull() ?: return@Canvas
        val maxLongitude = longitudes.maxOrNull() ?: return@Canvas
        val latitudeSpan = (maxLatitude - minLatitude).coerceAtLeast(0.00001)
        val longitudeSpan = (maxLongitude - minLongitude).coerceAtLeast(0.00001)
        val inset = OrbitSpacing.xl.toPx()
        val availableWidth = (size.width - inset * 2).coerceAtLeast(1f)
        val availableHeight = (size.height - inset * 2).coerceAtLeast(1f)
        fun pointAt(point: LocationHistoryPoint): Offset {
            val x = inset + ((point.longitude - minLongitude) / longitudeSpan).toFloat() * availableWidth
            val y = size.height - inset -
                ((point.latitude - minLatitude) / latitudeSpan).toFloat() * availableHeight
            return Offset(x, y)
        }

        fun drawSegments(segmentPoints: List<LocationHistoryPoint>, color: androidx.compose.ui.graphics.Color) {
            if (segmentPoints.size < 2) return
            splitHistoryRouteAtGaps(segmentPoints).forEach { segment ->
                if (segment.size < 2) return@forEach
                val path = Path()
                val start = pointAt(segment.first())
                path.moveTo(start.x, start.y)
                segment.drop(1).forEach { point ->
                    val position = pointAt(point)
                    path.lineTo(position.x, position.y)
                }
                drawPath(
                    path = path,
                    color = color,
                    style = Stroke(width = OrbitSpacing.xs.toPx(), cap = StrokeCap.Round),
                )
            }
        }

        val endIndex = playbackIndex.coerceIn(0, points.lastIndex)
        drawSegments(points, upcomingColor)
        drawSegments(points.take(endIndex + 1), routeColor)
        drawCircle(
            color = routeColor,
            radius = (OrbitSpacing.xs).toPx(),
            center = pointAt(points.first()),
        )
        drawCircle(
            color = currentPointColor,
            radius = (OrbitSpacing.sm).toPx(),
            center = pointAt(points[endIndex]),
        )
    }
}

internal fun splitHistoryRouteAtGaps(
    points: List<LocationHistoryPoint>,
): List<List<LocationHistoryPoint>> {
    if (points.isEmpty()) return emptyList()
    val segments = mutableListOf<MutableList<LocationHistoryPoint>>()
    var segment = mutableListOf(points.first())
    points.drop(1).forEach { point ->
        if (point.gapBefore) {
            segments += segment
            segment = mutableListOf()
        }
        segment += point
    }
    segments += segment
    return segments
}

internal fun parseHistoryRange(fromText: String, toText: String): Pair<Instant, Instant>? {
    val fromDate = runCatching { LocalDate.parse(fromText) }.getOrNull() ?: return null
    val toDate = runCatching { LocalDate.parse(toText) }.getOrNull() ?: return null
    if (fromDate.isAfter(toDate) || ChronoUnit.DAYS.between(fromDate, toDate) > 6) return null
    val now = Instant.now()
    val today = LocalDate.now(ZoneOffset.UTC)
    if (toDate.isAfter(today)) return null
    val from = fromDate.atStartOfDay(ZoneOffset.UTC).toInstant()
    if (from.isBefore(now.minus(90, ChronoUnit.DAYS))) return null
    val toExclusive = toDate.plusDays(1).atStartOfDay(ZoneOffset.UTC).toInstant()
    val to = if (toExclusive.isAfter(now)) now else toExclusive.minusNanos(1)
    return if (to.isAfter(from)) from to to else null
}

private val tripDateTimeFormatter = DateTimeFormatter.ofPattern("M/d HH:mm", Locale.TAIWAN)
private val tripTimeFormatter = DateTimeFormatter.ofPattern("HH:mm", Locale.TAIWAN)

@Composable
private fun formatTripTime(start: Instant, end: Instant): String {
    val zone = ZoneId.systemDefault()
    val startLocal = start.atZone(zone)
    val endLocal = end.atZone(zone)
    val endText = if (startLocal.toLocalDate() == endLocal.toLocalDate()) {
        tripTimeFormatter.format(endLocal)
    } else {
        tripDateTimeFormatter.format(endLocal)
    }
    return stringResource(R.string.history_trip_time, tripDateTimeFormatter.format(startLocal), endText)
}
