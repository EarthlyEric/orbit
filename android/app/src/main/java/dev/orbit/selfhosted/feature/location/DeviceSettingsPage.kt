package dev.orbit.selfhosted.feature.location

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitEmptyState
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.orbitSwitchColors
import dev.orbit.selfhosted.core.design.OrbitStatusPill
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.device.DevicePreferencesUpdate
import dev.orbit.selfhosted.core.device.DeviceRepository
import dev.orbit.selfhosted.core.device.RegisteredDeviceInfo
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private val deviceLastSeenFormatter = DateTimeFormatter
    .ofPattern("M/d HH:mm", Locale.TAIWAN)
    .withZone(ZoneId.systemDefault())

@Composable
fun DeviceSettingsPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: DeviceRepository,
    onCurrentDeviceChanged: (RegisteredDeviceInfo) -> Unit,
    onBack: () -> Unit,
) {
    val currentDeviceId = remember(server, profile.id) {
        repository.currentDeviceId(server, profile.id)
    }
    val scope = rememberCoroutineScope()
    val genericError = stringResource(R.string.location_device_error)
    var devices by remember(server, profile.id) { mutableStateOf<List<RegisteredDeviceInfo>?>(null) }
    var busyDeviceId by remember(server, profile.id) { mutableStateOf<String?>(null) }
    var error by remember(server, profile.id) { mutableStateOf<String?>(null) }
    var pendingRevoke by remember(server, profile.id) { mutableStateOf<RegisteredDeviceInfo?>(null) }
    BackHandler {
        scope.launch {
            repository.cancel(server)
            onBack()
        }
    }

    suspend fun refresh() {
        error = null
        try {
            devices = repository.list(server, profile.id)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: AuthForbiddenException) {
            error = genericError
        } catch (_: Exception) {
            error = genericError
        }
    }

    LaunchedEffect(server, profile.id) { refresh() }
    DisposableEffect(server, profile.id) {
        onDispose { repository.cancel(server) }
    }

    suspend fun updateDevice(device: RegisteredDeviceInfo, update: DevicePreferencesUpdate) {
        busyDeviceId = device.id
        error = null
        try {
            val updated = repository.updatePreferences(server, profile.id, device.id, update)
            val refreshed = repository.list(server, profile.id)
            devices = refreshed
            val current = refreshed.firstOrNull {
                it.id == currentDeviceId && it.status == "active"
            }
            if (current == null) {
                error = genericError
            } else if (
                update.isPrimary != null ||
                (device.id == currentDeviceId && update.batteryShared != null)
            ) {
                onCurrentDeviceChanged(if (device.id == currentDeviceId) updated else current)
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            error = genericError
        } finally {
            busyDeviceId = null
        }
    }

    suspend fun revokeDevice(device: RegisteredDeviceInfo) {
        busyDeviceId = device.id
        error = null
        try {
            repository.revoke(server, profile.id, device.id)
            refresh()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            error = genericError
        } finally {
            busyDeviceId = null
            pendingRevoke = null
        }
    }

    val active = devices.orEmpty()
        .filter { it.status == "active" }
        .sortedWith(compareByDescending<RegisteredDeviceInfo> { it.id == currentDeviceId }.thenByDescending { it.isPrimary })

    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.location_device_title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = {
                scope.launch {
                    repository.cancel(server)
                    onBack()
                }
            },
        )
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            error?.let { message ->
                OrbitInlineMessage(
                    text = message,
                    tone = OrbitStatusTone.Error,
                    action = {
                        TextButton(onClick = { scope.launch { refresh() } }) {
                            Text(stringResource(R.string.friends_retry))
                        }
                    },
                )
            }
            when {
                devices == null && error == null -> OrbitLoadingState()
                devices != null && active.isEmpty() -> OrbitEmptyState(
                    title = stringResource(R.string.location_device_empty_title),
                    description = stringResource(R.string.location_device_empty_body),
                    icon = Icons.Rounded.Devices,
                    modifier = Modifier.padding(top = OrbitSpacing.xxl),
                )
                active.isNotEmpty() -> {
                    OrbitGroup {
                        active.forEachIndexed { index, device ->
                            if (index > 0) OrbitGroupDivider()
                            DeviceItem(
                                device = device,
                                isCurrent = device.id == currentDeviceId,
                                enabled = busyDeviceId == null,
                                onSetPrimary = {
                                    scope.launch { updateDevice(device, DevicePreferencesUpdate(isPrimary = true)) }
                                },
                                onBatteryShared = { shared ->
                                    scope.launch { updateDevice(device, DevicePreferencesUpdate(batteryShared = shared)) }
                                },
                                onRevoke = { pendingRevoke = device },
                            )
                        }
                    }
                    Text(
                        stringResource(R.string.location_device_help),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.xs),
                    )
                }
            }
        }
    }

    pendingRevoke?.let { device ->
        AlertDialog(
            onDismissRequest = { if (busyDeviceId == null) pendingRevoke = null },
            title = { Text(stringResource(R.string.location_device_revoke) + "？") },
            text = { Text(stringResource(R.string.location_device_revoke_confirmation, device.name)) },
            confirmButton = {
                TextButton(
                    enabled = busyDeviceId == null,
                    onClick = { scope.launch { revokeDevice(device) } },
                    modifier = Modifier.testTag("revoke-confirm-${device.id}"),
                ) { Text(stringResource(R.string.location_device_revoke), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(
                    enabled = busyDeviceId == null,
                    onClick = { pendingRevoke = null },
                ) { Text(stringResource(R.string.common_cancel)) }
            },
        )
    }
}

@Composable
private fun DeviceItem(
    device: RegisteredDeviceInfo,
    isCurrent: Boolean,
    enabled: Boolean,
    onSetPrimary: () -> Unit,
    onBatteryShared: (Boolean) -> Unit,
    onRevoke: () -> Unit,
) {
    var menuOpen by remember { mutableStateOf(false) }
    val supporting = listOfNotNull(
        if (isCurrent) stringResource(R.string.location_current_device) else null,
        device.appVersion?.let { "v$it" },
        if (!isCurrent) {
            device.lastSeenAt?.let {
                stringResource(R.string.location_device_last_seen, deviceLastSeenFormatter.format(it))
            }
        } else {
            null
        },
        if (device.batteryShared) device.batteryPercent?.let { stringResource(R.string.location_device_battery, it) } else null,
    ).joinToString(" · ")
    Column(modifier = Modifier.testTag("device-${device.id}")) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = OrbitSpacing.xxl * 2)
                .padding(start = OrbitSpacing.lg, end = OrbitSpacing.xs, top = OrbitSpacing.sm, bottom = OrbitSpacing.sm),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(OrbitSpacing.xl + OrbitSpacing.md)
                    .clip(CircleShape)
                    .background(
                        if (device.isPrimary) {
                            MaterialTheme.colorScheme.primaryContainer
                        } else {
                            MaterialTheme.colorScheme.surfaceContainerHigh
                        },
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    Icons.Rounded.PhoneAndroid,
                    contentDescription = null,
                    tint = if (device.isPrimary) {
                        MaterialTheme.colorScheme.onPrimaryContainer
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                    modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        device.name,
                        style = MaterialTheme.typography.titleSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (device.isPrimary) {
                        OrbitStatusPill(
                            text = stringResource(R.string.location_device_primary_badge),
                            tone = OrbitStatusTone.Info,
                        )
                    }
                }
                if (supporting.isNotBlank()) {
                    Text(
                        supporting,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            if (!device.isPrimary || !isCurrent) {
                Box {
                    IconButton(onClick = { menuOpen = true }, enabled = enabled) {
                        Icon(Icons.Rounded.MoreVert, contentDescription = stringResource(R.string.common_more))
                    }
                    DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                        if (!device.isPrimary) {
                            DropdownMenuItem(
                                text = { Text(stringResource(R.string.location_device_primary)) },
                                onClick = {
                                    menuOpen = false
                                    onSetPrimary()
                                },
                                modifier = Modifier.testTag("primary-${device.id}"),
                            )
                        }
                        if (!isCurrent) {
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        stringResource(R.string.location_device_revoke),
                                        color = MaterialTheme.colorScheme.error,
                                    )
                                },
                                onClick = {
                                    menuOpen = false
                                    onRevoke()
                                },
                                modifier = Modifier.testTag("revoke-${device.id}"),
                            )
                        }
                    }
                }
            }
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(
                    start = OrbitSpacing.lg + OrbitSpacing.xl + OrbitSpacing.md + OrbitSpacing.md,
                    end = OrbitSpacing.lg,
                    bottom = OrbitSpacing.sm,
                ),
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(stringResource(R.string.location_device_battery_share), style = MaterialTheme.typography.bodyMedium)
                Text(
                    stringResource(R.string.location_device_battery_share_help),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Switch(
                colors = orbitSwitchColors(),
                checked = device.batteryShared,
                enabled = enabled,
                onCheckedChange = onBatteryShared,
                modifier = Modifier.testTag("battery-${device.id}"),
            )
        }
    }
}
