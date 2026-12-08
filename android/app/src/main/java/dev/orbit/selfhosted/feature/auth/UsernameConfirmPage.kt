package dev.orbit.selfhosted.feature.auth

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.UsernameChangeResult
import dev.orbit.selfhosted.core.auth.isValidUsername
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone

/**
 * One-time screen for accounts migrated from email (ADR 0030): the server
 * generated a username from the old email; the user keeps or changes it once
 * before entering the app. The server stays authoritative for every check.
 */
@Composable
fun UsernameConfirmPage(
    generatedUsername: String,
    busy: Boolean,
    result: UsernameChangeResult?,
    onSubmit: (username: String, currentPassword: String) -> Unit,
    onLogout: () -> Unit,
) {
    var username by remember(generatedUsername) { mutableStateOf(generatedUsername) }
    var password by remember(generatedUsername) { mutableStateOf("") }
    val formatError = username.isNotBlank() && !isValidUsername(username)
    val canSubmit = !busy && isValidUsername(username) && password.isNotEmpty()
    val submit = {
        if (canSubmit) {
            onSubmit(username.trim().lowercase(), password)
            password = ""
        }
    }
    val errorText = when (result) {
        UsernameChangeResult.WrongPassword -> stringResource(R.string.username_confirm_wrong_password)
        UsernameChangeResult.Unavailable -> stringResource(R.string.registration_conflict)
        UsernameChangeResult.TooSoon -> stringResource(R.string.username_confirm_too_soon)
        UsernameChangeResult.RateLimited -> stringResource(R.string.login_rate_limited)
        UsernameChangeResult.SessionExpired -> stringResource(R.string.login_session_expired)
        UsernameChangeResult.RecoveryCooldown -> stringResource(R.string.recovery_cooldown_blocked)
        UsernameChangeResult.Failed -> stringResource(R.string.login_server_unavailable)
        is UsernameChangeResult.Changed, null -> null
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = OrbitSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(OrbitSpacing.xxl * 2))
        Column(
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 14).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Text(
                stringResource(R.string.username_confirm_title),
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                stringResource(R.string.username_confirm_body),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            errorText?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("username-confirm-error"))
            }
            OutlinedTextField(
                value = username,
                onValueChange = { username = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.login_username)) },
                singleLine = true,
                isError = formatError,
                supportingText = { Text(stringResource(R.string.registration_username_help)) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Next),
                modifier = Modifier.fillMaxWidth().testTag("username-confirm-username"),
            )
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                enabled = !busy,
                label = { Text(stringResource(R.string.username_confirm_password)) },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth().testTag("username-confirm-password"),
            )
            OrbitButton(
                text = stringResource(
                    if (username.trim().lowercase() == generatedUsername) {
                        R.string.username_confirm_keep
                    } else {
                        R.string.username_confirm_change
                    },
                ),
                enabled = canSubmit,
                onClick = submit,
                modifier = Modifier.fillMaxWidth().testTag("username-confirm-submit"),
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
            OrbitButton(
                text = stringResource(R.string.logout),
                enabled = !busy,
                onClick = onLogout,
                modifier = Modifier.fillMaxWidth().testTag("username-confirm-logout"),
                style = OrbitButtonStyle.Text,
            )
        }
        Spacer(Modifier.height(OrbitSpacing.xl))
    }
}
