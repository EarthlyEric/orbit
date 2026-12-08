package dev.orbit.selfhosted.feature.admin

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.invitation.encodeQrMatrix
import java.time.Instant
import kotlinx.coroutines.delay

/** Reason dialog before issuing a reset code (ADR 0030 §3). */
@Composable
internal fun AdminPasswordResetDialog(
    displayName: String,
    busy: Boolean,
    error: Int?,
    onConfirm: (reason: String) -> Unit,
    onDismiss: () -> Unit,
) {
    var reason by remember(displayName) { mutableStateOf("") }
    val valid = reason.trim().length in 5..250
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(stringResource(R.string.admin_reset_dialog_title, displayName)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md)) {
                Text(
                    stringResource(R.string.admin_reset_dialog_body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                error?.let {
                    OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error, Modifier.testTag("admin-reset-error"))
                }
                OutlinedTextField(
                    value = reason,
                    onValueChange = { if (it.length <= 250) reason = it },
                    enabled = !busy,
                    label = { Text(stringResource(R.string.admin_reset_reason)) },
                    supportingText = { Text(stringResource(R.string.admin_reset_reason_help)) },
                    minLines = 2,
                    modifier = Modifier.fillMaxWidth().testTag("admin-reset-reason"),
                )
            }
        },
        confirmButton = {
            TextButton(
                onClick = { onConfirm(reason.trim()) },
                enabled = valid && !busy,
                modifier = Modifier.testTag("admin-reset-confirm"),
            ) {
                Text(stringResource(if (busy) R.string.admin_reset_issuing else R.string.admin_reset_issue))
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, enabled = !busy) {
                Text(stringResource(R.string.admin_reset_cancel))
            }
        },
    )
}

/**
 * One-time view of an issued code: local QR of the `orbit://reset` link, the
 * code, a countdown, revoke and done. Nothing is persisted; expiry hides it.
 */
@Composable
internal fun IssuedPasswordResetCard(
    displayName: String,
    link: String,
    code: String,
    expiresAt: Instant,
    busy: Boolean,
    message: Int?,
    onRevoke: () -> Unit,
    onDone: () -> Unit,
) {
    var nowMillis by remember(code) { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(code) {
        while (nowMillis < expiresAt.toEpochMilli()) {
            delay(1_000)
            nowMillis = System.currentTimeMillis()
        }
    }
    val secondsLeft = ((expiresAt.toEpochMilli() - nowMillis) / 1_000).coerceAtLeast(0)
    OrbitCard(modifier = Modifier.fillMaxWidth().testTag("admin-reset-issued")) {
        Column(
            modifier = Modifier.padding(OrbitSpacing.lg).fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        ) {
            Text(
                stringResource(R.string.admin_reset_issued_title, displayName),
                style = MaterialTheme.typography.titleMedium,
            )
            message?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
            if (secondsLeft > 0) {
                ResetQr(link)
                Text(
                    code,
                    style = MaterialTheme.typography.titleLarge,
                    fontFamily = FontFamily.Monospace,
                    modifier = Modifier.testTag("admin-reset-code"),
                )
                Text(
                    stringResource(
                        R.string.admin_reset_countdown,
                        secondsLeft / 60,
                        secondsLeft % 60,
                    ),
                    style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.testTag("admin-reset-countdown"),
                )
                Text(
                    stringResource(R.string.admin_reset_issued_hint),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                OrbitButton(
                    text = stringResource(R.string.admin_reset_revoke),
                    onClick = onRevoke,
                    enabled = !busy,
                    style = OrbitButtonStyle.Secondary,
                    modifier = Modifier.fillMaxWidth().testTag("admin-reset-revoke"),
                )
            } else {
                OrbitInlineMessage(
                    stringResource(R.string.admin_reset_expired),
                    OrbitStatusTone.Warning,
                    Modifier.testTag("admin-reset-expired"),
                )
            }
            OrbitButton(
                text = stringResource(R.string.admin_reset_done),
                onClick = onDone,
                enabled = !busy,
                style = OrbitButtonStyle.Text,
                modifier = Modifier.fillMaxWidth().testTag("admin-reset-done"),
            )
        }
    }
}

@Composable
private fun ResetQr(link: String) {
    val description = stringResource(R.string.admin_reset_qr_description)
    val matrix = remember(link) { encodeQrMatrix(link) }
    // Same Mocha token pairing as the invitation QR: dark modules on a light field.
    val field = MaterialTheme.colorScheme.onSurface
    val modules = MaterialTheme.colorScheme.surfaceContainerLowest
    Canvas(
        modifier = Modifier
            .widthIn(max = OrbitSpacing.xxl * 8)
            .fillMaxWidth()
            .aspectRatio(1f)
            .clip(MaterialTheme.shapes.medium)
            .semantics { contentDescription = description }
            .testTag("admin-reset-qr"),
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
