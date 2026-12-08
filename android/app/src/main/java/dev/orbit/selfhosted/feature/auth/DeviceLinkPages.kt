package dev.orbit.selfhosted.feature.auth

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.DeviceLinkApproveResult
import dev.orbit.selfhosted.core.auth.DeviceLinkClaimState
import dev.orbit.selfhosted.core.auth.DeviceLinkStart
import dev.orbit.selfhosted.core.auth.buildOrbitDeviceLink
import dev.orbit.selfhosted.core.auth.normalizeRecoveryCode
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.invitation.encodeQrMatrix
import kotlinx.coroutines.delay

/** Where the new device is in the QR device link (ADR 0030 §6). */
private enum class DeviceLinkPhase { Starting, Waiting, Expired, Failed, Offline, Unavailable }

/**
 * Shown on the device that is not signed in. It shows a pairing QR built
 * locally from the selected server, polls the claim endpoint and hands the
 * resulting session to [onSignedIn]. The claim token stays in memory only.
 */
@Composable
fun DeviceLinkQrPage(
    server: AuthServerContext,
    repository: AuthRepository,
    onSignedIn: (AuthSessionState) -> Unit,
    onBack: () -> Unit,
    nowMillis: () -> Long = System::currentTimeMillis,
) {
    var attempt by remember { mutableIntStateOf(0) }
    var link by remember { mutableStateOf<DeviceLinkStart?>(null) }
    var phase by remember { mutableStateOf(DeviceLinkPhase.Starting) }
    var remainingSeconds by remember { mutableLongStateOf(0L) }
    BackHandler(onBack = onBack)

    LaunchedEffect(server, attempt) {
        phase = DeviceLinkPhase.Starting
        link = null
        val started = repository.startDeviceLink(server)
        if (started == null) {
            phase = DeviceLinkPhase.Unavailable
            return@LaunchedEffect
        }
        link = started
        phase = DeviceLinkPhase.Waiting
        while (true) {
            remainingSeconds = ((started.expiresAtMillis - nowMillis()) / 1_000L).coerceAtLeast(0L)
            if (remainingSeconds <= 0L) {
                phase = DeviceLinkPhase.Expired
                link = null
                return@LaunchedEffect
            }
            delay(started.pollIntervalSeconds * 1_000L)
            when (val claim = repository.claimDeviceLink(server, started)) {
                DeviceLinkClaimState.Pending -> phase = DeviceLinkPhase.Waiting
                // A transient network error: keep polling until the request expires.
                DeviceLinkClaimState.Offline -> phase = DeviceLinkPhase.Offline
                DeviceLinkClaimState.Failed -> {
                    phase = DeviceLinkPhase.Failed
                    link = null
                    return@LaunchedEffect
                }
                is DeviceLinkClaimState.SignedIn -> {
                    link = null
                    onSignedIn(claim.session)
                    return@LaunchedEffect
                }
            }
        }
    }

    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.device_link_title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = onBack,
        )
        DeviceLinkColumn {
            Text(
                stringResource(R.string.device_link_body),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            val current = link
            when {
                phase == DeviceLinkPhase.Starting -> CircularProgressIndicator(
                    modifier = Modifier.align(Alignment.CenterHorizontally).testTag("device-link-loading"),
                )
                current != null -> {
                    val content = remember(current.code, server) {
                        buildOrbitDeviceLink(server.baseUrl, server.instanceId, current.code)
                    }
                    DeviceLinkQr(content)
                    Text(
                        current.code,
                        style = MaterialTheme.typography.titleLarge,
                        fontFamily = FontFamily.Monospace,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.align(Alignment.CenterHorizontally).testTag("device-link-code"),
                    )
                    Text(
                        stringResource(R.string.device_link_waiting, remainingSeconds),
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier
                            .align(Alignment.CenterHorizontally)
                            .semantics { liveRegion = LiveRegionMode.Polite }
                            .testTag("device-link-countdown"),
                    )
                    if (phase == DeviceLinkPhase.Offline) {
                        OrbitInlineMessage(stringResource(R.string.login_server_unavailable), OrbitStatusTone.Warning)
                    }
                }
                else -> {
                    val message = when (phase) {
                        DeviceLinkPhase.Expired -> R.string.device_link_expired
                        DeviceLinkPhase.Failed -> R.string.device_link_failed
                        else -> R.string.device_link_unavailable
                    }
                    OrbitInlineMessage(
                        stringResource(message),
                        OrbitStatusTone.Error,
                        Modifier.testTag("device-link-error"),
                    )
                    OrbitButton(
                        text = stringResource(R.string.device_link_retry),
                        onClick = { attempt++ },
                        modifier = Modifier.fillMaxWidth().testTag("device-link-retry"),
                    )
                }
            }
            Text(
                stringResource(R.string.device_link_footer),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            OrbitButton(
                text = stringResource(R.string.device_link_cancel),
                onClick = onBack,
                style = OrbitButtonStyle.Text,
                modifier = Modifier.fillMaxWidth().testTag("device-link-cancel"),
            )
        }
    }
}

/**
 * Shown on the signed-in device. The code arrives from a scanned
 * `orbit://device-link` (validated against the selected server first) or is
 * typed. Nothing is sent until the user confirms.
 */
@Composable
fun ApproveDeviceLinkPage(
    initialCode: String,
    busy: Boolean,
    result: DeviceLinkApproveResult?,
    /** Shown above the form, e.g. when a scanned link named another server. */
    linkMessage: String?,
    onSubmit: (code: String) -> Unit,
    onBack: () -> Unit,
) {
    var code by remember(initialCode) { mutableStateOf(initialCode) }
    BackHandler(enabled = !busy, onBack = onBack)
    val approved = result as? DeviceLinkApproveResult.Approved
    val canSubmit = !busy && approved == null && normalizeRecoveryCode(code) != null
    val submit = { if (canSubmit) onSubmit(code) }
    val errorText = when (result) {
        DeviceLinkApproveResult.Rejected -> stringResource(R.string.device_link_approve_rejected)
        DeviceLinkApproveResult.RateLimited -> stringResource(R.string.login_rate_limited)
        DeviceLinkApproveResult.SessionExpired -> stringResource(R.string.login_session_expired)
        DeviceLinkApproveResult.RecoveryCooldown -> stringResource(R.string.recovery_cooldown_blocked)
        DeviceLinkApproveResult.Failed -> stringResource(R.string.login_server_unavailable)
        is DeviceLinkApproveResult.Approved, null -> null
    }
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.device_link_approve_title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = if (busy) null else onBack,
        )
        DeviceLinkColumn {
            linkMessage?.let { OrbitInlineMessage(it, OrbitStatusTone.Warning, Modifier.testTag("device-link-link-message")) }
            if (approved != null) {
                OrbitInlineMessage(
                    approved.deviceName?.let { stringResource(R.string.device_link_approved_named, it) }
                        ?: stringResource(R.string.device_link_approved),
                    OrbitStatusTone.Success,
                    Modifier.testTag("device-link-approved"),
                )
                OrbitButton(
                    text = stringResource(R.string.device_link_done),
                    onClick = onBack,
                    modifier = Modifier.fillMaxWidth().testTag("device-link-done"),
                )
                return@DeviceLinkColumn
            }
            OrbitInlineMessage(
                stringResource(R.string.device_link_approve_warning),
                OrbitStatusTone.Warning,
                Modifier.testTag("device-link-warning"),
            )
            Text(
                stringResource(R.string.device_link_approve_body),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            errorText?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("device-link-approve-error"))
            }
            OutlinedTextField(
                value = code,
                onValueChange = { code = it.take(64) },
                enabled = !busy,
                label = { Text(stringResource(R.string.device_link_code)) },
                supportingText = { Text(stringResource(R.string.recover_code_help)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(
                    capitalization = KeyboardCapitalization.Characters,
                    keyboardType = KeyboardType.Ascii,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth().testTag("device-link-approve-code"),
            )
            OrbitButton(
                text = stringResource(R.string.device_link_approve_submit),
                enabled = canSubmit,
                onClick = submit,
                modifier = Modifier.fillMaxWidth().testTag("device-link-approve-submit"),
                leadingIcon = if (busy) {
                    {
                        CircularProgressIndicator(
                            modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.unit),
                            strokeWidth = OrbitSpacing.unit / 2,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                } else {
                    null
                },
            )
        }
    }
}

@Composable
private fun DeviceLinkColumn(content: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = OrbitSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(OrbitSpacing.lg))
        Column(
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 14).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            content = content,
        )
        Spacer(Modifier.height(OrbitSpacing.xl))
    }
}

@Composable
private fun androidx.compose.foundation.layout.ColumnScope.DeviceLinkQr(content: String) {
    val description = stringResource(R.string.device_link_qr_description)
    val matrix = remember(content) { encodeQrMatrix(content) }
    // Same Mocha token pairing as the invitation and reset QR: dark modules on a light field.
    val field = MaterialTheme.colorScheme.onSurface
    val modules = MaterialTheme.colorScheme.surfaceContainerLowest
    Canvas(
        modifier = Modifier
            .align(Alignment.CenterHorizontally)
            .widthIn(max = OrbitSpacing.xxl * 8)
            .fillMaxWidth()
            .aspectRatio(1f)
            .clip(MaterialTheme.shapes.medium)
            .semantics { contentDescription = description }
            .testTag("device-link-qr"),
    ) {
        drawRect(field)
        val cell = size.width / matrix.size
        for (y in 0 until matrix.size) {
            for (x in 0 until matrix.size) {
                if (matrix[x, y]) {
                    drawRect(
                        color = modules,
                        topLeft = Offset(x * cell, y * cell),
                        size = Size(cell + 0.5f, cell + 0.5f),
                    )
                }
            }
        }
    }
}
