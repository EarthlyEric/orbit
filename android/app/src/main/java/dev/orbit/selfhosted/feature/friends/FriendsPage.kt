package dev.orbit.selfhosted.feature.friends

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.Group
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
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
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitButton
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
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SharingGrantUpdate
import dev.orbit.selfhosted.core.social.SocialConflictException
import dev.orbit.selfhosted.core.social.SocialNotFoundException
import dev.orbit.selfhosted.core.social.SocialRepository
import dev.orbit.selfhosted.core.social.SocialSnapshot
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private enum class FriendAction { Remove, Block }

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun FriendsPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: SocialRepository,
    onBack: () -> Unit,
) {
    var inviteeId by remember(server.instanceId, server.baseUrl) { mutableStateOf("") }
    var friendships by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<Friendship>>(emptyList())
    }
    var grants by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<SocialSnapshot?>(null)
    }
    var loading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var busy by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var errorMessage by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var showAddSheet by remember { mutableStateOf(false) }
    var pendingAction by remember { mutableStateOf<Pair<FriendAction, Friendship>?>(null) }
    val clipboard = LocalClipboardManager.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }

    fun showMessage(message: Int) {
        scope.launch { snackbar.showSnackbar(context.getString(message)) }
    }

    suspend fun reload() {
        loading = true
        errorMessage = null
        try {
            val snapshot = repository.load(server, profile.id)
            friendships = snapshot.friendships
            grants = snapshot
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            errorMessage = when (error) {
                is AuthForbiddenException -> R.string.friends_forbidden
                is AuthUnauthorizedException -> R.string.login_session_expired
                is AuthRateLimitedException -> R.string.login_rate_limited
                else -> R.string.friends_offline
            }
        } finally {
            loading = false
        }
    }
    val lifecycleOwner = LocalLifecycleOwner.current
    val latestLoading by rememberUpdatedState(loading)
    val latestReload by rememberUpdatedState<() -> Unit> {
        scope.launch { reload() }
    }

    fun performAction(successMessage: Int?, action: suspend () -> Unit) {
        if (busy) return
        scope.launch {
            busy = true
            try {
                action()
                successMessage?.let(::showMessage)
                reload()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                showMessage(
                    when (error) {
                        is SocialConflictException -> R.string.friends_conflict
                        is SocialNotFoundException -> R.string.friends_not_found
                        is AuthForbiddenException ->
                            if (error.isRecoveryCooldown) R.string.recovery_cooldown_blocked else R.string.friends_forbidden
                        is AuthUnauthorizedException -> R.string.login_session_expired
                        is AuthRateLimitedException -> R.string.login_rate_limited
                        else -> R.string.friends_offline
                    },
                )
                if (error is SocialConflictException || error is SocialNotFoundException) reload()
            } finally {
                busy = false
            }
        }
    }

    BackHandler(onBack = onBack)
    DisposableEffect(lifecycleOwner, server.instanceId, server.baseUrl, profile.id, repository) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME && !latestLoading) {
                latestReload()
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
            repository.cancel(server)
        }
    }
    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) {
        reload()
    }

    val currentSnapshot = grants
    val accepted = friendships.filter { it.status == "accepted" }
    val incoming = friendships.filter { it.status == "pending" && it.addresseeId == profile.id }
    val outgoing = friendships.filter { it.status == "pending" && it.requesterId == profile.id }
    val visible = accepted.isNotEmpty() || incoming.isNotEmpty() || outgoing.isNotEmpty()

    Scaffold(
        snackbarHost = { SnackbarHost(snackbar) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets(0),
        topBar = {
            OrbitTopAppBar(
                title = stringResource(R.string.friends_title),
                actions = {
                    IconButton(
                        enabled = !loading && !busy,
                        onClick = { scope.launch { reload() } },
                        modifier = Modifier.testTag("friends-refresh"),
                    ) {
                        Icon(Icons.Rounded.Refresh, contentDescription = stringResource(R.string.friends_refresh))
                    }
                    IconButton(
                        onClick = { showAddSheet = true },
                        modifier = Modifier.testTag("friends-add"),
                    ) {
                        Icon(Icons.Rounded.PersonAdd, contentDescription = stringResource(R.string.friends_add))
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
            errorMessage?.let { message ->
                OrbitInlineMessage(
                    text = stringResource(message),
                    tone = OrbitStatusTone.Error,
                    action = {
                        TextButton(
                            onClick = { scope.launch { reload() } },
                            modifier = Modifier.testTag("friends-retry"),
                        ) { Text(stringResource(R.string.friends_retry)) }
                    },
                )
            }
            when {
                loading && friendships.isEmpty() -> OrbitLoadingState()
                !visible && errorMessage == null -> OrbitEmptyState(
                    title = stringResource(R.string.friends_empty_title),
                    description = stringResource(R.string.friends_empty),
                    icon = Icons.Rounded.Group,
                    modifier = Modifier
                        .padding(top = OrbitSpacing.xxl)
                        .testTag("friends-empty"),
                    action = {
                        OrbitButton(
                            text = stringResource(R.string.friends_add),
                            onClick = { showAddSheet = true },
                            leadingIcon = { Icon(Icons.Rounded.PersonAdd, contentDescription = null) },
                        )
                    },
                )
            }

            if (incoming.isNotEmpty()) {
                OrbitSectionHeader(stringResource(R.string.friends_pending_in))
                OrbitGroup {
                    incoming.forEachIndexed { index, friendship ->
                        if (index > 0) OrbitGroupDivider()
                        FriendRow(
                            name = friendship.displayLabel(),
                            seed = friendship.otherId(profile.id),
                            trailing = {
                                TextButton(
                                    enabled = !busy,
                                    onClick = {
                                        performAction(null) {
                                            repository.decline(server, profile.id, friendship.id)
                                        }
                                    },
                                ) { Text(stringResource(R.string.friends_decline)) }
                                FilledTonalButton(
                                    enabled = !busy,
                                    onClick = {
                                        performAction(R.string.friends_update_success) {
                                            repository.accept(server, profile.id, friendship.id)
                                        }
                                    },
                                    modifier = Modifier.testTag("friends-accept-${friendship.id}"),
                                ) { Text(stringResource(R.string.friends_accept)) }
                                FriendMenu(
                                    enabled = !busy,
                                    showRemove = false,
                                    onRemove = {},
                                    onBlock = { pendingAction = FriendAction.Block to friendship },
                                )
                            },
                        )
                    }
                }
            }

            if (accepted.isNotEmpty()) {
                OrbitSectionHeader(stringResource(R.string.friends_section_accepted))
                OrbitGroup {
                    accepted.forEachIndexed { index, friendship ->
                        if (index > 0) OrbitGroupDivider()
                        val viewerId = friendship.otherId(profile.id)
                        val grant = currentSnapshot?.grants?.firstOrNull {
                            it.ownerId == profile.id && it.viewerId == viewerId
                        }
                        AcceptedFriend(
                            friendship = friendship,
                            viewerId = viewerId,
                            grant = grant,
                            busy = busy,
                            onSetSharing = { enabled ->
                                performAction(null) {
                                    repository.setLatestSharing(
                                        server,
                                        profile.id,
                                        viewerId,
                                        enabled,
                                        currentGrant = grant,
                                    )
                                }
                            },
                            onUpdate = { update ->
                                performAction(null) {
                                    repository.updateGrant(server, profile.id, viewerId, update)
                                }
                            },
                            onRemove = { pendingAction = FriendAction.Remove to friendship },
                            onBlock = { pendingAction = FriendAction.Block to friendship },
                        )
                    }
                }
            }

            if (outgoing.isNotEmpty()) {
                OrbitSectionHeader(stringResource(R.string.friends_pending_out))
                OrbitGroup {
                    outgoing.forEachIndexed { index, friendship ->
                        if (index > 0) OrbitGroupDivider()
                        FriendRow(
                            name = friendship.displayLabel(),
                            seed = friendship.otherId(profile.id),
                            supporting = stringResource(R.string.friends_status_pending),
                            trailing = {
                                TextButton(
                                    enabled = !busy,
                                    onClick = {
                                        performAction(null) {
                                            repository.remove(server, profile.id, friendship.id)
                                        }
                                    },
                                ) { Text(stringResource(R.string.friends_cancel_invite)) }
                            },
                        )
                    }
                }
            }
        }
    }

    if (showAddSheet) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val canInvite = !busy && validUuid(inviteeId) && inviteeId != profile.id
        fun submitInvite() {
            if (!validUuid(inviteeId) || inviteeId == profile.id) {
                showMessage(R.string.friends_invite_invalid)
                return
            }
            val target = inviteeId
            inviteeId = ""
            showAddSheet = false
            performAction(R.string.friends_invite_success) {
                repository.invite(server, profile.id, target)
            }
        }
        ModalBottomSheet(
            onDismissRequest = { showAddSheet = false },
            sheetState = sheetState,
            containerColor = MaterialTheme.colorScheme.surfaceContainer,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .padding(horizontal = OrbitSpacing.xl)
                    .padding(bottom = OrbitSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            ) {
                Text(stringResource(R.string.friends_add), style = MaterialTheme.typography.headlineSmall)
                Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs)) {
                    Text(
                        stringResource(R.string.friends_account_title),
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    OrbitGroup {
                        Row(
                            modifier = Modifier.padding(start = OrbitSpacing.lg),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                profile.id,
                                style = MaterialTheme.typography.bodyMedium,
                                fontFamily = FontFamily.Monospace,
                                modifier = Modifier.weight(1f).testTag("friends-my-id"),
                            )
                            IconButton(
                                onClick = {
                                    clipboard.setText(AnnotatedString(profile.id))
                                    showMessage(R.string.friends_copied)
                                },
                            ) {
                                Icon(
                                    Icons.Rounded.ContentCopy,
                                    contentDescription = stringResource(R.string.friends_copy_id),
                                )
                            }
                        }
                    }
                }
                OutlinedTextField(
                    value = inviteeId,
                    onValueChange = { inviteeId = it.trim().lowercase(Locale.ROOT) },
                    label = { Text(stringResource(R.string.friends_invite_id)) },
                    enabled = !busy,
                    singleLine = true,
                    isError = inviteeId.isNotEmpty() && inviteeId.length >= 36 && !validUuid(inviteeId),
                    keyboardOptions = KeyboardOptions(
                        keyboardType = KeyboardType.Ascii,
                        imeAction = ImeAction.Send,
                    ),
                    keyboardActions = KeyboardActions(onSend = { if (canInvite) submitInvite() }),
                    modifier = Modifier.fillMaxWidth().testTag("friends-invite-id"),
                )
                OrbitButton(
                    text = stringResource(R.string.friends_invite),
                    enabled = canInvite,
                    onClick = ::submitInvite,
                    modifier = Modifier.fillMaxWidth().testTag("friends-invite-submit"),
                )
            }
        }
    }

    pendingAction?.let { (action, friendship) ->
        val name = friendship.displayLabel()
        AlertDialog(
            onDismissRequest = { pendingAction = null },
            title = {
                Text(
                    stringResource(
                        if (action == FriendAction.Remove) R.string.friends_remove_title else R.string.friends_block_title,
                        name,
                    ),
                )
            },
            text = {
                Text(
                    stringResource(
                        if (action == FriendAction.Remove) R.string.friends_remove_body else R.string.friends_block_body,
                    ),
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        pendingAction = null
                        performAction(R.string.friends_update_success) {
                            if (action == FriendAction.Remove) {
                                repository.remove(server, profile.id, friendship.id)
                            } else {
                                repository.block(server, profile.id, friendship.id)
                            }
                        }
                    },
                    modifier = Modifier.testTag("friends-action-confirm"),
                ) {
                    Text(
                        stringResource(
                            if (action == FriendAction.Remove) R.string.friends_remove else R.string.friends_block,
                        ),
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingAction = null }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }
}

@Composable
private fun AcceptedFriend(
    friendship: Friendship,
    viewerId: String,
    grant: SharingGrant?,
    busy: Boolean,
    onSetSharing: (Boolean) -> Unit,
    onUpdate: (SharingGrantUpdate) -> Unit,
    onRemove: () -> Unit,
    onBlock: () -> Unit,
) {
    val sharing = grant?.status == "active" && grant.canViewLatest
    val paused = grant?.status == "paused"
    val canViewPlace = grant?.status == "active" && grant.canViewPlace
    val canReceiveGeofence = grant?.status == "active" && grant.canReceiveGeofence
    fun updateCapabilities(
        place: Boolean = canViewPlace,
        geofence: Boolean = canReceiveGeofence,
    ): SharingGrantUpdate {
        val activeGrant = grant?.takeIf { it.status == "active" }
        return SharingGrantUpdate(
            canViewLatest = activeGrant?.canViewLatest == true || place || geofence,
            canViewBattery = activeGrant?.canViewBattery == true,
            canViewHistory = activeGrant?.canViewHistory == true,
            canReceiveGeofence = geofence,
            canViewPlace = place,
        )
    }
    Column {
        FriendRow(
            name = friendship.displayLabel(),
            seed = viewerId,
            supporting = stringResource(
                when {
                    sharing -> R.string.friends_share_on
                    paused -> R.string.friends_share_paused
                    else -> R.string.friends_share_off
                },
            ),
            supportingHighlighted = sharing,
            trailing = {
                Switch(
                    colors = orbitSwitchColors(),
                    checked = sharing,
                    enabled = !busy,
                    onCheckedChange = onSetSharing,
                    modifier = Modifier.testTag("friends-share-$viewerId"),
                )
                FriendMenu(enabled = !busy, showRemove = true, onRemove = onRemove, onBlock = onBlock)
            },
        )
        if (paused) {
            Text(
                stringResource(R.string.friends_share_paused_help),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier
                    .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.xs)
                    .testTag("friends-paused-$viewerId"),
            )
        }
        if (sharing) {
            ScopeSwitch(
                label = R.string.friends_share_private_place,
                supporting = R.string.friends_share_private_place_help,
                checked = canViewPlace,
                enabled = !busy,
                testTag = "friends-place-$viewerId",
                onCheckedChange = { onUpdate(updateCapabilities(place = it)) },
            )
            ScopeSwitch(
                label = R.string.friends_share_geofence,
                supporting = R.string.friends_share_geofence_help,
                checked = canReceiveGeofence,
                enabled = !busy,
                testTag = "friends-geofence-$viewerId",
                onCheckedChange = { onUpdate(updateCapabilities(geofence = it)) },
            )
        }
    }
}

@Composable
private fun FriendRow(
    name: String,
    seed: String,
    supporting: String? = null,
    supportingHighlighted: Boolean = false,
    trailing: @Composable () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = OrbitSpacing.xxl * 2)
            .padding(start = OrbitSpacing.lg, end = OrbitSpacing.xs, top = OrbitSpacing.sm, bottom = OrbitSpacing.sm),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OrbitAvatar(name = name, seed = seed)
        Column(modifier = Modifier.weight(1f)) {
            Text(
                name,
                style = MaterialTheme.typography.titleSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            supporting?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = if (supportingHighlighted) {
                        MaterialTheme.colorScheme.primary
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                    maxLines = 1,
                )
            }
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
            verticalAlignment = Alignment.CenterVertically,
        ) { trailing() }
    }
}

@Composable
private fun FriendMenu(
    enabled: Boolean,
    showRemove: Boolean,
    onRemove: () -> Unit,
    onBlock: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }, enabled = enabled) {
            Icon(Icons.Rounded.MoreVert, contentDescription = stringResource(R.string.common_more))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            if (showRemove) {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.friends_remove)) },
                    onClick = {
                        open = false
                        onRemove()
                    },
                )
            }
            DropdownMenuItem(
                text = { Text(stringResource(R.string.friends_block), color = MaterialTheme.colorScheme.error) },
                onClick = {
                    open = false
                    onBlock()
                },
            )
        }
    }
}

@Composable
private fun ScopeSwitch(
    label: Int,
    supporting: Int,
    checked: Boolean,
    enabled: Boolean,
    testTag: String,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(
                start = OrbitSpacing.lg + OrbitSpacing.xl + OrbitSpacing.md + OrbitSpacing.md,
                end = OrbitSpacing.lg + OrbitSpacing.xxl + OrbitSpacing.unit,
                bottom = OrbitSpacing.sm,
            ),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(stringResource(label), style = MaterialTheme.typography.bodyMedium)
            Text(
                stringResource(supporting),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Switch(
            colors = orbitSwitchColors(),
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
            modifier = Modifier.testTag(testTag),
        )
    }
}

private fun Friendship.otherId(selfId: String): String =
    if (requesterId == selfId) addresseeId else requesterId

private fun Friendship.displayLabel(): String = displayName.ifBlank { id.shortId() }

private fun validUuid(value: String): Boolean =
    runCatching { UUID.fromString(value) }.isSuccess && value.matches(
        Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$"),
    )

private fun String.shortId(): String =
    if (length <= 12) this else "${take(6)}…${takeLast(4)}"
