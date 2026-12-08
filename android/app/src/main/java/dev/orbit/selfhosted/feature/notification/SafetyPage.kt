package dev.orbit.selfhosted.feature.notification

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ChatBubble
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Notifications
import androidx.compose.material.icons.rounded.Place
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Emergency
import androidx.compose.material.icons.rounded.Sos
import androidx.compose.material.icons.rounded.TouchApp
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.AssistChipDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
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
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitInteraction
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitPillShape
import dev.orbit.selfhosted.core.design.OrbitSectionHeader
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusColors
import dev.orbit.selfhosted.core.design.OrbitStatusDot
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.location.LocationTransientException
import dev.orbit.selfhosted.core.notification.InboxItem
import dev.orbit.selfhosted.core.notification.KIND_PASSWORD_RESET
import dev.orbit.selfhosted.core.notification.KIND_VIEWER_PASSWORD_RESET
import dev.orbit.selfhosted.core.notification.KIND_VIEWER_PASSWORD_RESET_PAUSED
import dev.orbit.selfhosted.core.notification.NotificationDataSource
import dev.orbit.selfhosted.core.notification.SosReceipt
import dev.orbit.selfhosted.core.realtime.RealtimeClient
import dev.orbit.selfhosted.core.social.Friendship
import dev.orbit.selfhosted.core.social.SharingGrant
import dev.orbit.selfhosted.core.social.SocialRepository
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private data class SafetyFriend(val id: String, val name: String)

private val quickMessageKeys = listOf("need_help", "please_call", "on_my_way", "are_you_ok")
private val sosMessageKeys = listOf("need_help", "please_call")
private val notificationTimeFormatter = DateTimeFormatter
    .ofPattern("M/d HH:mm", Locale.TAIWAN)
    .withZone(ZoneId.systemDefault())

@Composable
@OptIn(ExperimentalLayoutApi::class)
fun SafetyPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    notificationRepository: NotificationDataSource,
    socialRepository: SocialRepository,
    realtimeClient: RealtimeClient? = null,
    onSessionExpired: () -> Unit,
    onBack: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val genericError = stringResource(R.string.m5_notifications_error)
    val deniedError = stringResource(R.string.m5_notifications_denied)
    val quickMessageSent = stringResource(R.string.m5_quick_message_sent)
    val sosReceived = stringResource(R.string.m5_sos_received)
    val sosNoRecipients = stringResource(R.string.m5_sos_no_recipients)
    var inbox by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<InboxItem>?>(null) }
    var friends by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<SafetyFriend>>(emptyList()) }
    // Own outbound grants, to offer stop/resume on password-reset notices (ADR 0030 §5).
    var grants by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<List<SharingGrant>>(emptyList()) }
    val sharingStopped = stringResource(R.string.m5_notification_sharing_stopped)
    val sharingResumed = stringResource(R.string.m5_notification_sharing_resumed)
    val cooldownBlocked = stringResource(R.string.recovery_cooldown_blocked)
    var loading by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(true) }
    var busy by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var error by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var notice by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<String?>(null) }
    var quickTarget by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<SafetyFriend?>(null) }
    var quickMessageKey by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("need_help") }
    var selectedSosRecipients by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Set<String>>(emptySet())
    }
    var pendingNotificationRefresh by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var sosMessageKey by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf("need_help") }
    var confirmSos by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var sosReceipt by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<SosReceipt?>(null) }
    var holdingSos by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    val sosHoldProgress = remember(server.instanceId, server.baseUrl, profile.id) { Animatable(0f) }
    val haptics = LocalHapticFeedback.current
    val snackbar = remember { SnackbarHostState() }
    LaunchedEffect(notice) {
        notice?.let {
            snackbar.showSnackbar(it)
            notice = null
        }
    }

    fun handleFailure(cause: Exception) {
        pendingNotificationRefresh = false
        if (cause is CancellationException) throw cause
        inbox = null
        friends = emptyList()
        grants = emptyList()
        quickTarget = null
        selectedSosRecipients = emptySet()
        sosReceipt = null
        when (cause) {
            is AuthUnauthorizedException -> onSessionExpired()
            is AuthForbiddenException -> error = if (cause.isRecoveryCooldown) cooldownBlocked else deniedError
            is LocationTransientException -> error = genericError
            else -> error = genericError
        }
    }

    suspend fun reload() {
        loading = true
        error = null
        inbox = null
        try {
            val nextInbox = notificationRepository.inbox(server, profile.id)
            val social = socialRepository.load(server, profile.id)
            inbox = nextInbox
            grants = social.grants
            friends = social.friendships
                .asSequence()
                .filter { it.status == "accepted" }
                .mapNotNull { it.toSafetyFriend(profile.id) }
                .distinctBy { it.id }
                .sortedBy { it.name.lowercase(Locale.ROOT) }
                .toList()
            val acceptedIds = friends.mapTo(mutableSetOf()) { it.id }
            selectedSosRecipients = selectedSosRecipients.intersect(acceptedIds)
        } catch (cause: Exception) {
            handleFailure(cause)
        } finally {
            loading = false
        }
    }

    LaunchedEffect(server.instanceId, server.baseUrl, profile.id) { reload() }
    LaunchedEffect(holdingSos) {
        if (holdingSos) {
            sosHoldProgress.snapTo(0f)
            sosHoldProgress.animateTo(
                targetValue = 1f,
                animationSpec = tween(OrbitInteraction.sosHoldDurationMillis.toInt()),
            )
            if (holdingSos) {
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                confirmSos = true
                holdingSos = false
            }
        } else {
            sosHoldProgress.snapTo(0f)
        }
    }
    LaunchedEffect(server.instanceId, server.baseUrl, profile.id, realtimeClient) {
        val client = realtimeClient ?: return@LaunchedEffect
        try {
            client.runReconnecting(
                context = server,
                expectedUserId = profile.id,
                onState = {},
                onSnapshotInvalidated = {},
                onNotificationInvalidated = {
                    scope.launch { pendingNotificationRefresh = true }
                },
            )
        } catch (cause: Exception) {
            handleFailure(cause)
        }
    }
    LaunchedEffect(pendingNotificationRefresh, busy, loading) {
        if (pendingNotificationRefresh && !busy && !loading) {
            pendingNotificationRefresh = false
            reload()
        }
    }
    DisposableEffect(server.instanceId, server.baseUrl, profile.id) {
        onDispose {
            notificationRepository.cancel(server)
            socialRepository.cancel(server)
        }
    }

    fun sendQuickMessage(friend: SafetyFriend, key: String) {
        scope.launch {
            busy = true
            error = null
            try {
                notificationRepository.sendQuickMessage(server, profile.id, friend.id, key, confirmed = true)
                notice = quickMessageSent
                reload()
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun sendSos() {
        val recipients = selectedSosRecipients.toList()
        if (recipients.isEmpty() || recipients.size > 10) {
            error = sosNoRecipients
            return
        }
        scope.launch {
            busy = true
            error = null
            try {
                sosReceipt = notificationRepository.sendSos(
                    server,
                    profile.id,
                    recipients,
                    sosMessageKey,
                    confirmed = true,
                )
                notice = sosReceived
                selectedSosRecipients = emptySet()
                reload()
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun refreshSosStatus() {
        val receipt = sosReceipt ?: return
        scope.launch {
            busy = true
            error = null
            try {
                sosReceipt = notificationRepository.sosStatus(server, profile.id, receipt.id)
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun markRead(item: InboxItem) {
        scope.launch {
            busy = true
            try {
                notificationRepository.markRead(server, profile.id, item.id)
                reload()
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    fun changeSharing(item: InboxItem, resume: Boolean) {
        val viewerId = item.subjectUserId ?: return
        scope.launch {
            busy = true
            try {
                if (resume) {
                    socialRepository.resumeGrant(server, profile.id, viewerId)
                } else {
                    socialRepository.setLatestSharing(server, profile.id, viewerId, enabled = false)
                }
                if (item.readAt == null) notificationRepository.markRead(server, profile.id, item.id)
                notice = if (resume) sharingResumed else sharingStopped
                reload()
            } catch (cause: Exception) {
                handleFailure(cause)
            } finally {
                busy = false
            }
        }
    }

    val canSendSos = !busy &&
        selectedSosRecipients.isNotEmpty() &&
        selectedSosRecipients.size <= 10
    val unreadCount = inbox.orEmpty().count { it.readAt == null }

    Scaffold(
        snackbarHost = { SnackbarHost(snackbar, modifier = Modifier.testTag("safety-notice")) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = WindowInsets(0),
        topBar = {
            OrbitTopAppBar(
                title = stringResource(R.string.m5_safety_title),
                actions = {
                    IconButton(
                        onClick = { scope.launch { reload() } },
                        enabled = !busy && !loading,
                        modifier = Modifier.testTag("safety-refresh"),
                    ) {
                        Icon(Icons.Rounded.Refresh, contentDescription = stringResource(R.string.m5_notifications_refresh))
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
            error?.let {
                OrbitInlineMessage(
                    text = it,
                    tone = OrbitStatusTone.Error,
                    modifier = Modifier.testTag("safety-error"),
                    action = {
                        TextButton(onClick = { scope.launch { reload() } }) {
                            Text(stringResource(R.string.friends_retry))
                        }
                    },
                )
            }

            OrbitCard(modifier = Modifier.fillMaxWidth()) {
                Column(
                    modifier = Modifier.padding(OrbitSpacing.lg),
                    verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                ) {
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            Icons.Rounded.Emergency,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.error,
                        )
                        Text(
                            stringResource(R.string.m5_sos_title),
                            style = MaterialTheme.typography.titleLarge,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    Text(
                        stringResource(R.string.m5_sos_help),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    FieldLabel(stringResource(R.string.m5_sos_choose_recipients))
                    if (friends.isEmpty() && !loading) {
                        Text(
                            stringResource(R.string.m5_places_no_friends),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                        friends.forEach { friend ->
                            val selected = friend.id in selectedSosRecipients
                            val atLimit = selectedSosRecipients.size >= 10
                            FilterChip(
                                selected = selected,
                                onClick = {
                                    selectedSosRecipients = if (selected) {
                                        selectedSosRecipients - friend.id
                                    } else {
                                        selectedSosRecipients + friend.id
                                    }
                                },
                                enabled = !busy && (selected || !atLimit),
                                label = { Text(friend.name) },
                                leadingIcon = if (selected) {
                                    {
                                        Icon(
                                            Icons.Rounded.Check,
                                            contentDescription = null,
                                            modifier = Modifier.size(FilterChipDefaults.IconSize),
                                        )
                                    }
                                } else {
                                    null
                                },
                                modifier = Modifier
                                    .semantics { this.selected = selected }
                                    .testTag("sos-recipient-${friend.id}"),
                            )
                        }
                    }
                    FieldLabel(stringResource(R.string.m5_message_select))
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                        sosMessageKeys.forEach { key ->
                            val selected = sosMessageKey == key
                            FilterChip(
                                selected = selected,
                                onClick = { sosMessageKey = key },
                                enabled = !busy,
                                label = { Text(messageLabel(key)) },
                                modifier = Modifier.semantics {
                                    this.role = Role.RadioButton
                                    this.selected = selected
                                },
                            )
                        }
                    }
                    SosHoldButton(
                        enabled = canSendSos,
                        holding = holdingSos,
                        progress = sosHoldProgress.value,
                        onHoldChange = { holdingSos = it },
                        onAccessibilityClick = { confirmSos = true },
                    )
                    sosReceipt?.let { receipt ->
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(MaterialTheme.shapes.medium)
                                .background(MaterialTheme.colorScheme.surfaceContainerHigh)
                                .padding(start = OrbitSpacing.md, end = OrbitSpacing.xs)
                                .testTag("sos-receipt"),
                            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Icon(
                                Icons.Rounded.CheckCircle,
                                contentDescription = null,
                                tint = OrbitStatusColors.success,
                                modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
                            )
                            Column(modifier = Modifier.weight(1f).padding(vertical = OrbitSpacing.sm)) {
                                Text(stringResource(R.string.m5_sos_received), style = MaterialTheme.typography.titleSmall)
                                Text(
                                    stringResource(
                                        R.string.m5_sos_recipient_status_count,
                                        receipt.recipients.count { it.status == "recipient_viewed" },
                                        receipt.recipients.size,
                                    ),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            TextButton(onClick = ::refreshSosStatus, enabled = !busy) {
                                Text(stringResource(R.string.m5_sos_status_refresh))
                            }
                        }
                    }
                }
            }

            if (friends.isNotEmpty()) {
                OrbitSectionHeader(stringResource(R.string.m5_quick_message_title))
                FlowRow(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                    friends.forEach { friend ->
                        AssistChip(
                            onClick = {
                                quickTarget = friend
                                quickMessageKey = quickMessageKeys.first()
                            },
                            enabled = !busy,
                            label = { Text(friend.name) },
                            leadingIcon = {
                                OrbitAvatar(
                                    name = friend.name,
                                    seed = friend.id,
                                    size = AssistChipDefaults.IconSize + OrbitSpacing.xs,
                                )
                            },
                            modifier = Modifier.testTag("quick-message-${friend.id}"),
                        )
                    }
                }
            }

            OrbitSectionHeader(
                if (unreadCount > 0) {
                    stringResource(R.string.m5_notifications_title) + " · " + unreadCount
                } else {
                    stringResource(R.string.m5_notifications_title)
                },
            )
            val items = inbox.orEmpty()
            when {
                loading && inbox == null -> OrbitLoadingState()
                items.isEmpty() -> Text(
                    stringResource(R.string.m5_notifications_empty_title),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = OrbitSpacing.xs, vertical = OrbitSpacing.sm),
                )
                else -> OrbitGroup {
                    items.forEachIndexed { index, item ->
                        if (index > 0) OrbitGroupDivider()
                        NotificationRow(
                            item = item,
                            enabled = !busy,
                            subjectName = item.subjectUserId?.let { id -> friends.firstOrNull { it.id == id }?.name },
                            grantStatus = item.subjectUserId?.let { id -> grants.firstOrNull { it.viewerId == id }?.status },
                            onMarkRead = { markRead(item) },
                            onStopSharing = { changeSharing(item, resume = false) },
                            onResumeSharing = { changeSharing(item, resume = true) },
                        )
                    }
                }
            }
        }
    }

    quickTarget?.let { friend ->
        AlertDialog(
            onDismissRequest = { quickTarget = null },
            title = { Text(stringResource(R.string.safety_quick_to, friend.name)) },
            text = {
                Column {
                    quickMessageKeys.forEach { key ->
                        MessageChoice(
                            key = key,
                            selected = quickMessageKey == key,
                            enabled = !busy,
                            onClick = { quickMessageKey = key },
                        )
                    }
                }
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        val key = quickMessageKey
                        quickTarget = null
                        sendQuickMessage(friend, key)
                    },
                    enabled = !busy,
                    modifier = Modifier.testTag("quick-message-confirm"),
                ) { Text(stringResource(R.string.m5_quick_message_send)) }
            },
            dismissButton = {
                TextButton(onClick = { quickTarget = null }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }

    if (confirmSos) {
        AlertDialog(
            onDismissRequest = { confirmSos = false },
            icon = { Icon(Icons.Rounded.Sos, contentDescription = null, tint = MaterialTheme.colorScheme.error) },
            title = { Text(stringResource(R.string.m5_sos_confirm_title)) },
            text = {
                Text(
                    stringResource(
                        R.string.m5_sos_confirmation,
                        messageLabel(sosMessageKey),
                        selectedSosRecipients.size,
                    ),
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        confirmSos = false
                        sendSos()
                    },
                    enabled = !busy,
                    modifier = Modifier.testTag("sos-confirm-send"),
                ) { Text(stringResource(R.string.m5_sos_send), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = {
                TextButton(onClick = { confirmSos = false }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }
}

@Composable
private fun FieldLabel(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.labelLarge,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun SosHoldButton(
    enabled: Boolean,
    holding: Boolean,
    progress: Float,
    onHoldChange: (Boolean) -> Unit,
    onAccessibilityClick: () -> Unit,
) {
    val label = stringResource(R.string.m5_sos_hold_to_confirm)
    val contentColor = when {
        !enabled -> MaterialTheme.colorScheme.onSurfaceVariant
        holding && progress > 0.5f -> MaterialTheme.colorScheme.onError
        else -> MaterialTheme.colorScheme.onErrorContainer
    }
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = OrbitSpacing.xxl + OrbitSpacing.lg)
            .clip(OrbitPillShape)
            .background(
                if (enabled) MaterialTheme.colorScheme.errorContainer
                else MaterialTheme.colorScheme.surfaceContainerHighest,
            )
            .pointerInput(enabled) {
                detectTapGestures(
                    onPress = {
                        if (enabled) {
                            onHoldChange(true)
                            tryAwaitRelease()
                            onHoldChange(false)
                        }
                    },
                )
            }
            .semantics {
                role = Role.Button
                contentDescription = label
                onClick(label = label) {
                    if (enabled) {
                        onAccessibilityClick()
                        true
                    } else {
                        false
                    }
                }
            }
            .testTag("sos-confirm-open"),
        contentAlignment = Alignment.Center,
    ) {
        if (enabled) {
            Box(modifier = Modifier.matchParentSize()) {
                Box(
                    modifier = Modifier
                        .fillMaxHeight()
                        .fillMaxWidth(if (holding) progress else 0f)
                        .background(MaterialTheme.colorScheme.error),
                )
            }
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(Icons.Rounded.TouchApp, contentDescription = null, tint = contentColor)
            Text(label, style = MaterialTheme.typography.titleSmall, color = contentColor)
        }
    }
}

@Composable
private fun NotificationRow(
    item: InboxItem,
    enabled: Boolean,
    subjectName: String?,
    grantStatus: String?,
    onMarkRead: () -> Unit,
    onStopSharing: () -> Unit,
    onResumeSharing: () -> Unit,
) {
    val unread = item.readAt == null
    val (icon, tint) = when (item.kind) {
        "sos" -> Icons.Rounded.Sos to MaterialTheme.colorScheme.error
        KIND_PASSWORD_RESET, KIND_VIEWER_PASSWORD_RESET, KIND_VIEWER_PASSWORD_RESET_PAUSED ->
            Icons.Rounded.Notifications to MaterialTheme.colorScheme.error
        "geofence_entered", "geofence_exited" -> Icons.Rounded.Place to MaterialTheme.colorScheme.primary
        "quick_message" -> Icons.Rounded.ChatBubble to MaterialTheme.colorScheme.tertiary
        else -> Icons.Rounded.Notifications to MaterialTheme.colorScheme.onSurfaceVariant
    }
    val markReadLabel = stringResource(R.string.m5_notifications_read)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .then(
                if (unread) {
                    Modifier
                        .clickable(enabled = enabled, onClickLabel = markReadLabel, onClick = onMarkRead)
                        .testTag("notification-read-${item.id}")
                } else {
                    Modifier
                },
            )
            .heightIn(min = OrbitSpacing.xxl * 2)
            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xl + OrbitSpacing.md)
                .clip(CircleShape)
                .background(MaterialTheme.colorScheme.surfaceContainerHigh),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs))
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                item.localizedText(subjectName),
                style = MaterialTheme.typography.bodyLarge,
                fontWeight = if (unread) FontWeight.SemiBold else FontWeight.Normal,
                color = if (unread) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                notificationTimeFormatter.format(item.createdAt),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            // One-tap stop (and resume after a pause) for the sharer. Shown
            // only while the grant still exists in the matching state.
            if (item.subjectUserId != null && (grantStatus == "active" || grantStatus == "paused")) {
                Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                    if (grantStatus == "paused") {
                        TextButton(
                            onClick = onResumeSharing,
                            enabled = enabled,
                            modifier = Modifier.testTag("notification-resume-${item.id}"),
                        ) { Text(stringResource(R.string.m5_notification_resume_sharing)) }
                    }
                    TextButton(
                        onClick = onStopSharing,
                        enabled = enabled,
                        modifier = Modifier.testTag("notification-stop-${item.id}"),
                    ) { Text(stringResource(R.string.m5_notification_stop_sharing)) }
                }
            }
        }
        if (unread) {
            val unreadLabel = stringResource(R.string.m5_notifications_unread)
            OrbitStatusDot(
                color = MaterialTheme.colorScheme.primary,
                modifier = Modifier.semantics { contentDescription = unreadLabel },
            )
        }
    }
}

@Composable
private fun MessageChoice(key: String, selected: Boolean, enabled: Boolean, onClick: () -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .semantics {
                this.role = Role.RadioButton
                this.selected = selected
            }
            .clickable(enabled = enabled, onClick = onClick)
            .heightIn(min = OrbitSpacing.minTouchTarget),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RadioButton(selected = selected, onClick = null, enabled = enabled)
        Text(messageLabel(key), modifier = Modifier.padding(start = OrbitSpacing.sm))
    }
}

@Composable
private fun messageLabel(key: String): String = stringResource(
    when (key) {
        "need_help" -> R.string.m5_quick_need_help
        "please_call" -> R.string.m5_quick_please_call
        "on_my_way" -> R.string.m5_quick_on_my_way
        "are_you_ok" -> R.string.m5_quick_are_you_ok
        else -> R.string.m5_status_unknown
    },
)

@Composable
private fun InboxItem.localizedText(subjectName: String?): String {
    when (kind) {
        KIND_PASSWORD_RESET -> return stringResource(R.string.m5_kind_password_reset)
        KIND_VIEWER_PASSWORD_RESET, KIND_VIEWER_PASSWORD_RESET_PAUSED -> {
            val name = subjectName ?: stringResource(R.string.m5_notification_friend_fallback)
            return stringResource(
                if (kind == KIND_VIEWER_PASSWORD_RESET) {
                    R.string.m5_kind_viewer_password_reset
                } else {
                    R.string.m5_kind_viewer_password_reset_paused
                },
                name,
            )
        }
    }
    val alias = placeAlias ?: stringResource(R.string.m5_place_label_private)
    val message = messageKey?.let { messageLabel(it) } ?: stringResource(R.string.m5_status_unknown)
    return stringResource(
        when (kind) {
            "geofence_entered" -> R.string.m5_kind_geofence_entered
            "geofence_exited" -> R.string.m5_kind_geofence_exited
            "quick_message" -> R.string.m5_kind_quick_message
            "sos" -> R.string.m5_kind_sos
            else -> R.string.m5_status_unknown
        },
        if (kind == "geofence_entered" || kind == "geofence_exited") alias else message,
    )
}

private fun Friendship.toSafetyFriend(userId: String): SafetyFriend? = when (userId) {
    requesterId -> SafetyFriend(addresseeId, displayName)
    addresseeId -> SafetyFriend(requesterId, displayName)
    else -> null
}
