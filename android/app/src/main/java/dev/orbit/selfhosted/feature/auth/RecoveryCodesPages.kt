package dev.orbit.selfhosted.feature.auth

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.PersistableBundle
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material3.Checkbox
import androidx.compose.material3.FilterChip
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AccountRecoveryResult
import dev.orbit.selfhosted.core.auth.RecoveryCodesResult
import dev.orbit.selfhosted.core.auth.RecoveryMethod
import dev.orbit.selfhosted.core.auth.isValidNewPassword
import dev.orbit.selfhosted.core.auth.isValidUsername
import dev.orbit.selfhosted.core.auth.normalizeRecoveryCode
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar

/**
 * Blocking "save your recovery codes" screen (ADR 0030 §2). The codes exist
 * only in memory here; the server stores digests and cannot show them again.
 * Back is swallowed so the user cannot skip past without confirming.
 */
@Composable
fun RecoveryCodesPage(
    codes: List<String>,
    onSaved: () -> Unit,
) {
    val context = LocalContext.current
    var saved by remember(codes) { mutableStateOf(false) }
    var copied by remember(codes) { mutableStateOf(false) }
    val shareText = stringResource(R.string.recovery_codes_share_text, codes.joinToString("\n"))
    BackHandler(enabled = true) {}

    PageColumn {
        Text(
            stringResource(R.string.recovery_codes_title),
            style = MaterialTheme.typography.headlineMedium,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.semantics { heading() },
        )
        Text(
            stringResource(R.string.recovery_codes_body),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        OrbitCard(modifier = Modifier.fillMaxWidth().testTag("recovery-codes-list")) {
            Column(
                modifier = Modifier.padding(OrbitSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
            ) {
                codes.forEachIndexed { index, code ->
                    Text(
                        "${index + 1}. $code",
                        style = MaterialTheme.typography.titleMedium,
                        fontFamily = FontFamily.Monospace,
                        modifier = Modifier.semantics {
                            // Read character by character instead of as words.
                            contentDescription = "${index + 1}: ${code.toCharArray().joinToString(" ")}"
                        },
                    )
                }
            }
        }
        if (copied) {
            OrbitInlineMessage(stringResource(R.string.recovery_codes_copied), OrbitStatusTone.Success)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md), modifier = Modifier.fillMaxWidth()) {
            OrbitButton(
                text = stringResource(R.string.recovery_codes_copy),
                onClick = {
                    copySensitive(context, shareText)
                    copied = true
                },
                modifier = Modifier.weight(1f).testTag("recovery-codes-copy"),
                style = OrbitButtonStyle.Secondary,
            )
            OrbitButton(
                text = stringResource(R.string.recovery_codes_share),
                onClick = {
                    val send = Intent(Intent.ACTION_SEND).apply {
                        type = "text/plain"
                        putExtra(Intent.EXTRA_TEXT, shareText)
                    }
                    context.startActivity(Intent.createChooser(send, null))
                },
                modifier = Modifier.weight(1f).testTag("recovery-codes-share"),
                style = OrbitButtonStyle.Secondary,
            )
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .toggleable(value = saved, role = Role.Checkbox, onValueChange = { saved = it })
                .testTag("recovery-codes-saved"),
        ) {
            Checkbox(checked = saved, onCheckedChange = null)
            Spacer(Modifier.size(OrbitSpacing.sm))
            Text(stringResource(R.string.recovery_codes_saved), style = MaterialTheme.typography.bodyLarge)
        }
        OrbitButton(
            text = stringResource(R.string.recovery_codes_continue),
            enabled = saved,
            onClick = onSaved,
            modifier = Modifier.fillMaxWidth().testTag("recovery-codes-continue"),
        )
    }
}

/** Password prompt before replacing the recovery codes. */
@Composable
fun RegenerateRecoveryCodesPage(
    remaining: Int?,
    busy: Boolean,
    result: RecoveryCodesResult?,
    onSubmit: (currentPassword: String) -> Unit,
    onBack: () -> Unit,
) {
    var password by remember { mutableStateOf("") }
    BackHandler(enabled = !busy, onBack = onBack)
    val submit = {
        if (!busy && password.isNotEmpty()) {
            onSubmit(password)
            password = ""
        }
    }
    val errorText = when (result) {
        RecoveryCodesResult.WrongPassword -> stringResource(R.string.username_confirm_wrong_password)
        RecoveryCodesResult.RateLimited -> stringResource(R.string.login_rate_limited)
        RecoveryCodesResult.SessionExpired -> stringResource(R.string.login_session_expired)
        RecoveryCodesResult.RecoveryCooldown -> stringResource(R.string.recovery_cooldown_blocked)
        RecoveryCodesResult.Failed -> stringResource(R.string.login_server_unavailable)
        is RecoveryCodesResult.Issued, null -> null
    }
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.recovery_codes_menu),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = if (busy) null else onBack,
        )
        PageColumn(topSpacing = false) {
            remaining?.let {
                OrbitInlineMessage(
                    recoveryCodesStatus(it),
                    if (it <= LOW_RECOVERY_CODES) OrbitStatusTone.Warning else OrbitStatusTone.Info,
                )
            }
            Text(
                stringResource(R.string.recovery_codes_regenerate_body),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            errorText?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("recovery-regenerate-error"))
            }
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.username_confirm_password)) },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth().testTag("recovery-regenerate-password"),
            )
            OrbitButton(
                text = stringResource(R.string.recovery_codes_regenerate),
                enabled = !busy && password.isNotEmpty(),
                onClick = submit,
                modifier = Modifier.fillMaxWidth().testTag("recovery-regenerate-submit"),
                leadingIcon = busyIndicator(busy),
            )
        }
    }
}

/** Unauthenticated "forgot password" flow using one recovery code. */
@Composable
fun RecoverAccountPage(
    initialUsername: String,
    busy: Boolean,
    result: AccountRecoveryResult?,
    onSubmit: (username: String, code: String, newPassword: String, method: RecoveryMethod) -> Unit,
    onBack: () -> Unit,
    initialMethod: RecoveryMethod = RecoveryMethod.RecoveryCode,
    initialCode: String = "",
    /** Shown above the form, e.g. when an orbit://reset link could not be used. */
    linkMessage: String? = null,
) {
    var username by remember { mutableStateOf(initialUsername) }
    var method by remember(initialMethod, initialCode) { mutableStateOf(initialMethod) }
    var code by remember(initialMethod, initialCode) { mutableStateOf(initialCode) }
    var newPassword by remember { mutableStateOf("") }
    var confirmation by remember { mutableStateOf("") }
    BackHandler(enabled = !busy, onBack = onBack)
    val mismatch = confirmation.isNotEmpty() && confirmation != newPassword
    val weak = newPassword.isNotEmpty() && !isValidNewPassword(newPassword)
    val canSubmit = !busy && isValidUsername(username) && normalizeRecoveryCode(code) != null &&
        isValidNewPassword(newPassword) && confirmation == newPassword
    val submit = {
        if (canSubmit) {
            onSubmit(username.trim().lowercase(), code, newPassword, method)
            newPassword = ""
            confirmation = ""
        }
    }
    val errorText = when (result) {
        AccountRecoveryResult.Rejected -> stringResource(
            if (method == RecoveryMethod.AdminCode) R.string.recover_admin_rejected else R.string.recover_rejected,
        )
        AccountRecoveryResult.InvalidPassword -> stringResource(R.string.recover_password_help)
        AccountRecoveryResult.RateLimited -> stringResource(R.string.login_rate_limited)
        AccountRecoveryResult.Offline -> stringResource(R.string.login_server_unavailable)
        AccountRecoveryResult.Recovered, null -> null
    }
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(
                if (method == RecoveryMethod.AdminCode) R.string.recover_admin_title else R.string.recover_title,
            ),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = if (busy) null else onBack,
        )
        PageColumn(topSpacing = false) {
            Row(horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                FilterChip(
                    selected = method == RecoveryMethod.RecoveryCode,
                    onClick = { method = RecoveryMethod.RecoveryCode },
                    enabled = !busy,
                    label = { Text(stringResource(R.string.recover_method_recovery_code)) },
                    modifier = Modifier.testTag("recover-method-recovery-code"),
                )
                FilterChip(
                    selected = method == RecoveryMethod.AdminCode,
                    onClick = { method = RecoveryMethod.AdminCode },
                    enabled = !busy,
                    label = { Text(stringResource(R.string.recover_method_admin_code)) },
                    modifier = Modifier.testTag("recover-method-admin-code"),
                )
            }
            Text(
                stringResource(
                    if (method == RecoveryMethod.AdminCode) R.string.recover_admin_body else R.string.recover_body,
                ),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            linkMessage?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("recover-link-message"))
            }
            errorText?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("recover-error"))
            }
            OutlinedTextField(
                value = username,
                onValueChange = { username = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.login_username)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Next),
                modifier = Modifier.fillMaxWidth().testTag("recover-username"),
            )
            OutlinedTextField(
                value = code,
                onValueChange = { code = it },
                enabled = !busy,
                label = {
                    Text(
                        stringResource(
                            if (method == RecoveryMethod.AdminCode) R.string.recover_admin_code else R.string.recover_code,
                        ),
                    )
                },
                supportingText = { Text(stringResource(R.string.recover_code_help)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Ascii,
                    capitalization = KeyboardCapitalization.Characters,
                    autoCorrectEnabled = false,
                    imeAction = ImeAction.Next,
                ),
                modifier = Modifier.fillMaxWidth().testTag("recover-code"),
            )
            OutlinedTextField(
                value = newPassword,
                onValueChange = { newPassword = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.recover_new_password)) },
                supportingText = { Text(stringResource(R.string.recover_password_help)) },
                isError = weak,
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Next),
                modifier = Modifier.fillMaxWidth().testTag("recover-new-password"),
            )
            OutlinedTextField(
                value = confirmation,
                onValueChange = { confirmation = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.recover_confirm_password)) },
                supportingText = if (mismatch) {
                    { Text(stringResource(R.string.recover_password_mismatch)) }
                } else {
                    null
                },
                isError = mismatch,
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth().testTag("recover-confirm-password"),
            )
            OrbitButton(
                text = stringResource(R.string.recover_submit),
                enabled = canSubmit,
                onClick = submit,
                modifier = Modifier.fillMaxWidth().testTag("recover-submit"),
                leadingIcon = busyIndicator(busy),
            )
            Text(
                stringResource(
                    if (method == RecoveryMethod.AdminCode) R.string.recover_admin_footer else R.string.recover_no_codes,
                ),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
fun recoveryCodesStatus(remaining: Int): String = when {
    remaining == 0 -> stringResource(R.string.recovery_codes_none)
    remaining <= LOW_RECOVERY_CODES -> stringResource(R.string.recovery_codes_low, remaining)
    else -> stringResource(R.string.recovery_codes_remaining, remaining)
}

const val LOW_RECOVERY_CODES = 3

@Composable
private fun PageColumn(topSpacing: Boolean = true, content: @Composable () -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = OrbitSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(if (topSpacing) OrbitSpacing.xxl * 2 else OrbitSpacing.lg))
        Column(
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 14).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            content()
        }
        Spacer(Modifier.height(OrbitSpacing.xl))
    }
}

@Composable
private fun busyIndicator(busy: Boolean): (@Composable () -> Unit)? = if (busy) {
    {
        CircularProgressIndicator(
            modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.unit),
            strokeWidth = OrbitSpacing.unit / 2,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
} else {
    null
}

/** Marks the clip sensitive so Android 13+ hides it from the clipboard preview. */
private fun copySensitive(context: Context, text: String) {
    val manager = context.getSystemService(ClipboardManager::class.java) ?: return
    val clip = ClipData.newPlainText("Orbit", text)
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
        clip.description.extras = PersistableBundle().apply {
            putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
        }
    } else {
        clip.description.extras = PersistableBundle().apply {
            putBoolean("android.content.extra.IS_SENSITIVE", true)
        }
    }
    manager.setPrimaryClip(clip)
}
