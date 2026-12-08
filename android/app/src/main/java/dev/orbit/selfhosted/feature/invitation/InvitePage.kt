package dev.orbit.selfhosted.feature.invitation

import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthConflictException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitEmptyState
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitListRow
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitSectionHeader
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusPill
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.invitation.InvitationLifetimes
import dev.orbit.selfhosted.core.invitation.InvitationNotFoundException
import dev.orbit.selfhosted.core.invitation.InvitationNotInviteOnlyException
import dev.orbit.selfhosted.core.invitation.InvitationRepository
import dev.orbit.selfhosted.core.invitation.InvitationStatus
import dev.orbit.selfhosted.core.invitation.RegistrationInvitation
import dev.orbit.selfhosted.core.invitation.encodeQrMatrix
import dev.orbit.selfhosted.core.invitation.orbitInviteLink
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private val lifetimeOptions = listOf(
    InvitationLifetimes.ONE_DAY to R.string.invite_lifetime_1d,
    InvitationLifetimes.SEVEN_DAYS to R.string.invite_lifetime_7d,
    InvitationLifetimes.THIRTY_DAYS to R.string.invite_lifetime_30d,
)

private data class SharedInvite(val link: String)

/**
 * Lets a user whom the server allows to invite create one-time invitations and share them.
 * The plaintext code exists only in memory while this screen shows it.
 */
@Composable
fun InvitePage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: InvitationRepository,
    onBack: () -> Unit,
) {
    BackHandler(onBack = onBack)
    val context = LocalContext.current
    val clipboard = LocalClipboardManager.current
    val scope = rememberCoroutineScope()
    val key = "${server.instanceId}|${server.baseUrl}|${profile.id}"
    var invitations by remember(key) { mutableStateOf<List<RegistrationInvitation>>(emptyList()) }
    var loading by remember(key) { mutableStateOf(true) }
    var busy by remember(key) { mutableStateOf(false) }
    var lifetime by remember(key) { mutableStateOf(InvitationLifetimes.SEVEN_DAYS) }
    var shared by remember(key) { mutableStateOf<SharedInvite?>(null) }
    var error by remember(key) { mutableStateOf<Int?>(null) }
    var notice by remember(key) { mutableStateOf<Int?>(null) }

    fun messageFor(failure: Throwable): Int = when (failure) {
        is AuthForbiddenException -> R.string.invite_error_forbidden
        is InvitationNotInviteOnlyException -> R.string.invite_error_not_invite_only
        is AuthConflictException, is InvitationNotFoundException -> R.string.invite_error_unavailable
        is AuthRateLimitedException -> R.string.invite_error_rate_limited
        else -> R.string.invite_error_offline
    }

    suspend fun reload() {
        loading = true
        try {
            invitations = repository.list(server, profile.id)
            error = null
        } catch (cancel: CancellationException) {
            throw cancel
        } catch (failure: Exception) {
            error = messageFor(failure)
        } finally {
            loading = false
        }
    }

    LaunchedEffect(key) { reload() }

    fun create() {
        if (busy) return
        scope.launch {
            busy = true
            notice = null
            try {
                val created = repository.create(server, profile.id, lifetime)
                shared = SharedInvite(orbitInviteLink(server.baseUrl, server.instanceId, created.code))
                invitations = listOf(created.invitation) + invitations.filterNot { it.id == created.invitation.id }
                error = null
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (failure: Exception) {
                error = messageFor(failure)
            } finally {
                busy = false
            }
        }
    }

    fun revoke(invitation: RegistrationInvitation) {
        if (busy) return
        scope.launch {
            busy = true
            notice = null
            try {
                repository.revoke(server, profile.id, invitation.id)
                notice = R.string.invite_revoked
                reload()
            } catch (cancel: CancellationException) {
                throw cancel
            } catch (failure: Exception) {
                error = messageFor(failure)
            } finally {
                busy = false
            }
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.invite_title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = onBack,
        )
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            error?.let { message ->
                OrbitInlineMessage(
                    text = stringResource(message),
                    tone = OrbitStatusTone.Error,
                    action = {
                        TextButton(onClick = { scope.launch { reload() } }, enabled = !busy && !loading) {
                            Text(stringResource(R.string.invite_retry))
                        }
                    },
                )
            }
            notice?.let { message ->
                OrbitInlineMessage(text = stringResource(message), tone = OrbitStatusTone.Success)
            }

            val current = shared
            if (current != null) {
                SharedInviteCard(
                    link = current.link,
                    onShare = {
                        val send = Intent(Intent.ACTION_SEND).apply {
                            type = "text/plain"
                            putExtra(Intent.EXTRA_TEXT, context.getString(R.string.invite_share_text, current.link))
                        }
                        context.startActivity(Intent.createChooser(send, null))
                    },
                    onCopy = {
                        clipboard.setText(AnnotatedString(current.link))
                        notice = R.string.invite_copied
                    },
                    onDone = {
                        shared = null
                        notice = null
                    },
                )
            } else {
                OrbitCard(modifier = Modifier.fillMaxWidth()) {
                    Column(
                        modifier = Modifier.padding(OrbitSpacing.lg),
                        verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                    ) {
                        Text(
                            stringResource(R.string.invite_intro),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Text(stringResource(R.string.invite_lifetime), style = MaterialTheme.typography.labelLarge)
                        Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                            lifetimeOptions.forEach { (seconds, label) ->
                                FilterChip(
                                    selected = lifetime == seconds,
                                    onClick = { lifetime = seconds },
                                    enabled = !busy,
                                    label = { Text(stringResource(label)) },
                                    modifier = Modifier.testTag("invite-lifetime-$seconds"),
                                )
                            }
                        }
                        OrbitButton(
                            text = stringResource(if (busy) R.string.invite_creating else R.string.invite_create),
                            onClick = ::create,
                            enabled = !busy,
                            leadingIcon = { Icon(Icons.Rounded.PersonAdd, contentDescription = null) },
                            modifier = Modifier.fillMaxWidth().testTag("invite-create"),
                        )
                    }
                }
            }

            OrbitSectionHeader(stringResource(R.string.invite_list_title))
            when {
                loading && invitations.isEmpty() -> OrbitLoadingState()
                invitations.isEmpty() && error == null -> OrbitEmptyState(
                    title = stringResource(R.string.invite_list_empty),
                    description = stringResource(R.string.invite_list_empty_hint),
                    icon = Icons.Rounded.PersonAdd,
                )
                invitations.isNotEmpty() -> InvitationList(
                    invitations = invitations,
                    busy = busy,
                    onRevoke = ::revoke,
                )
            }
        }
    }
}

@Composable
private fun SharedInviteCard(
    link: String,
    onShare: () -> Unit,
    onCopy: () -> Unit,
    onDone: () -> Unit,
) {
    val description = stringResource(R.string.invite_qr_description)
    val matrix = remember(link) { encodeQrMatrix(link) }
    // Dark modules on a light field scan reliably; both colours come from the Mocha theme tokens.
    val field = MaterialTheme.colorScheme.onSurface
    val modules = MaterialTheme.colorScheme.surfaceContainerLowest
    OrbitCard(modifier = Modifier.fillMaxWidth().testTag("invite-shared")) {
        Column(
            modifier = Modifier.padding(OrbitSpacing.lg).fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        ) {
            Text(stringResource(R.string.invite_created_title), style = MaterialTheme.typography.titleMedium)
            Canvas(
                modifier = Modifier
                    .widthIn(max = OrbitSpacing.xxl * 8)
                    .fillMaxWidth()
                    .aspectRatio(1f)
                    .clip(MaterialTheme.shapes.medium)
                    .semantics { contentDescription = description }
                    .testTag("invite-qr"),
            ) {
                drawRect(field)
                val cell = size.width / matrix.size
                for (y in 0 until matrix.size) {
                    for (x in 0 until matrix.size) {
                        if (matrix[x, y]) {
                            drawRect(
                                color = modules,
                                topLeft = Offset(x * cell, y * cell),
                                // Slight overlap avoids hairline gaps between modules on fractional pixels.
                                size = Size(cell + 0.5f, cell + 0.5f),
                            )
                        }
                    }
                }
            }
            Text(
                stringResource(R.string.invite_created_hint),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OrbitButton(
                text = stringResource(R.string.invite_share),
                onClick = onShare,
                leadingIcon = { Icon(Icons.Rounded.Share, contentDescription = null) },
                modifier = Modifier.fillMaxWidth().testTag("invite-share"),
            )
            OrbitButton(
                text = stringResource(R.string.invite_copy),
                onClick = onCopy,
                style = OrbitButtonStyle.Secondary,
                leadingIcon = { Icon(Icons.Rounded.ContentCopy, contentDescription = null) },
                modifier = Modifier.fillMaxWidth().testTag("invite-copy"),
            )
            OrbitButton(
                text = stringResource(R.string.invite_done),
                onClick = onDone,
                style = OrbitButtonStyle.Text,
                modifier = Modifier.fillMaxWidth().testTag("invite-done"),
            )
        }
    }
}

@Composable
private fun InvitationList(
    invitations: List<RegistrationInvitation>,
    busy: Boolean,
    onRevoke: (RegistrationInvitation) -> Unit,
) {
    val now = System.currentTimeMillis()
    val format = remember { DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT) }
    OrbitGroup {
        invitations.forEachIndexed { index, invitation ->
            if (index > 0) OrbitGroupDivider()
            val status = invitation.status(now)
            val expires = format.format(Date(invitation.expiresAtMillis))
            val revokeDescription = stringResource(R.string.invite_revoke_description, expires)
            OrbitListRow(
                headline = stringResource(R.string.invite_expires, expires),
                leading = { InvitationStatusPill(status) },
                trailing = if (status == InvitationStatus.ACTIVE) {
                    {
                        TextButton(
                            onClick = { onRevoke(invitation) },
                            enabled = !busy,
                            modifier = Modifier
                                .semantics { contentDescription = revokeDescription }
                                .testTag("invite-revoke-${invitation.id}"),
                        ) {
                            Text(stringResource(R.string.invite_revoke), color = MaterialTheme.colorScheme.error)
                        }
                    }
                } else {
                    null
                },
            )
        }
    }
}

@Composable
private fun InvitationStatusPill(status: InvitationStatus) {
    val (label, tone) = when (status) {
        InvitationStatus.ACTIVE -> R.string.invite_status_active to OrbitStatusTone.Success
        InvitationStatus.USED -> R.string.invite_status_used to OrbitStatusTone.Info
        InvitationStatus.REVOKED -> R.string.invite_status_revoked to OrbitStatusTone.Neutral
        InvitationStatus.EXPIRED -> R.string.invite_status_expired to OrbitStatusTone.Warning
    }
    OrbitStatusPill(text = stringResource(label), tone = tone)
}
