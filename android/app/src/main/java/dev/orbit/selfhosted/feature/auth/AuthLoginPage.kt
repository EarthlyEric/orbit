package dev.orbit.selfhosted.feature.auth

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Logout
import androidx.compose.material.icons.rounded.AdminPanelSettings
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.Key
import androidx.compose.material.icons.rounded.QrCode2
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.isValidUsername
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.auth.AccountRecoveryResult
import dev.orbit.selfhosted.core.auth.DeviceLinkApproveResult
import dev.orbit.selfhosted.core.auth.PendingDeviceLink
import dev.orbit.selfhosted.core.auth.PendingResetLink
import dev.orbit.selfhosted.core.auth.RecoveryCodesResult
import dev.orbit.selfhosted.core.auth.RecoveryMethod
import dev.orbit.selfhosted.core.auth.UsernameChangeResult
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitListRow
import dev.orbit.selfhosted.core.design.OrbitPillShape
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

@Composable
fun AuthLoginPage(
    server: AuthServerContext?,
    repository: AuthRepository,
    serverDisplayName: String? = null,
    registrationInviteCode: String? = null,
    /** Discovery hint that the server accepts registration without an invitation. */
    registrationOpen: Boolean = false,
    requireFreshLogin: Boolean = false,
    onFreshLoginRequirementHandled: () -> Unit = {},
    adminEntryEnabled: Boolean = false,
    openMapOnSignIn: Boolean = false,
    onOpenFriends: (AuthenticatedProfile) -> Unit = {},
    onOpenMap: (AuthenticatedProfile) -> Unit = {},
    onOpenHistory: (AuthenticatedProfile) -> Unit = {},
    onOpenPlaces: (AuthenticatedProfile) -> Unit = {},
    onOpenSafety: (AuthenticatedProfile) -> Unit = {},
    onOpenDevices: (AuthenticatedProfile) -> Unit = {},
    onOpenAdmin: (AuthenticatedProfile) -> Unit = {},
    onOpenAbout: (AuthenticatedProfile) -> Unit = {},
    onOpenInvitations: (AuthenticatedProfile) -> Unit = {},
    onSessionAvailable: (AuthenticatedProfile) -> Unit = {},
    onBeforeLogout: suspend (AuthenticatedProfile) -> Unit = {},
    onClearAuthenticatedProfile: () -> Unit = {},
    /** An `orbit://reset` link routed here by the app (ADR 0030 §3). */
    resetLink: PendingResetLink? = null,
    onResetLinkHandled: () -> Unit = {},
    /** An `orbit://device-link` routed here by the app (ADR 0030 §6). */
    deviceLink: PendingDeviceLink? = null,
    onDeviceLinkHandled: () -> Unit = {},
    onBack: () -> Unit,
) {
    var username by remember(serverKey(server)) { mutableStateOf("") }
    var password by remember(serverKey(server)) { mutableStateOf("") }
    var displayName by remember(serverKey(server)) { mutableStateOf("") }
    var session by remember(serverKey(server)) { mutableStateOf<AuthSessionState>(AuthSessionState.SignedOut) }
    var registrationMode by remember(serverKey(server), registrationInviteCode) {
        mutableStateOf(registrationInviteCode != null)
    }
    var busy by remember(serverKey(server)) { mutableStateOf(false) }
    var passwordVisible by remember(serverKey(server)) { mutableStateOf(false) }
    var logoutNotice by remember(serverKey(server)) { mutableStateOf<String?>(null) }
    var operationJob by remember(serverKey(server)) { mutableStateOf<Job?>(null) }
    var usernameChange by remember(serverKey(server)) { mutableStateOf<UsernameChangeResult?>(null) }
    var recoverMode by remember(serverKey(server)) { mutableStateOf(false) }
    var recoverResult by remember(serverKey(server)) { mutableStateOf<AccountRecoveryResult?>(null) }
    var recoverMethod by remember(serverKey(server)) { mutableStateOf(RecoveryMethod.RecoveryCode) }
    var recoverInitialCode by remember(serverKey(server)) { mutableStateOf("") }
    var recoverLinkMessage by remember(serverKey(server)) { mutableStateOf<Int?>(null) }
    LaunchedEffect(resetLink) {
        val link = resetLink ?: return@LaunchedEffect
        // The code only fills the form; nothing is sent until the user
        // enters a username and a new password and submits.
        recoverMethod = RecoveryMethod.AdminCode
        recoverResult = null
        when (link) {
            is PendingResetLink.Code -> {
                recoverInitialCode = link.code
                recoverLinkMessage = null
            }
            PendingResetLink.UnknownServer -> {
                recoverInitialCode = ""
                recoverLinkMessage = R.string.recover_link_unknown_server
            }
            PendingResetLink.Invalid -> {
                recoverInitialCode = ""
                recoverLinkMessage = R.string.recover_link_invalid
            }
        }
        recoverMode = true
        onResetLinkHandled()
    }
    var deviceLinkMode by remember(serverKey(server)) { mutableStateOf(false) }
    var approveOpen by remember(serverKey(server)) { mutableStateOf(false) }
    var approveInitialCode by remember(serverKey(server)) { mutableStateOf("") }
    var approveMessage by remember(serverKey(server)) { mutableStateOf<Int?>(null) }
    var approveResult by remember(serverKey(server)) { mutableStateOf<DeviceLinkApproveResult?>(null) }
    LaunchedEffect(deviceLink) {
        val link = deviceLink ?: return@LaunchedEffect
        // The code only fills the approval form; nothing is sent until the
        // signed-in user reads the warning and confirms.
        approveResult = null
        when (link) {
            is PendingDeviceLink.Code -> {
                approveInitialCode = link.code
                approveMessage = null
            }
            PendingDeviceLink.OtherServer -> {
                approveInitialCode = ""
                approveMessage = R.string.device_link_other_server
            }
            PendingDeviceLink.Invalid -> {
                approveInitialCode = ""
                approveMessage = R.string.device_link_invalid
            }
        }
        approveOpen = true
        onDeviceLinkHandled()
    }
    var regenerateOpen by remember(serverKey(server)) { mutableStateOf(false) }
    var regenerateResult by remember(serverKey(server)) { mutableStateOf<RecoveryCodesResult?>(null) }
    var freshRecoveryCodes by remember(serverKey(server)) { mutableStateOf<List<String>>(emptyList()) }
    val recoverSuccessNotice = stringResource(R.string.recover_success)
    val logoutStorageClearFailedNotice = stringResource(R.string.logout_storage_clear_failed)
    val logoutRevokedNotice = stringResource(R.string.logout_revoked_notice)
    val logoutServerUnknownNotice = stringResource(R.string.logout_server_unknown_notice)
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val switchToServers = {
        operationJob?.cancel()
        operationJob = null
        server?.let(repository::cancelPendingOperations)
        username = ""
        password = ""
        session = AuthSessionState.SignedOut
        logoutNotice = null
        onClearAuthenticatedProfile()
        onBack()
    }
    val signedIn = session is AuthSessionState.SignedIn

    // Signed in, this page is the "我的" tab: system back belongs to tab navigation.
    BackHandler(enabled = !signedIn, onBack = switchToServers)
    DisposableEffect(server, repository) {
        onDispose {
            // Leaving the signed-in page for Friends/Map must not invalidate requests owned by
            // the destination screen; cancel only a login/logout operation still owned here.
            val pendingJob = operationJob
            if (busy || pendingJob?.isActive == true) {
                pendingJob?.cancel()
                server?.let(repository::cancelPendingOperations)
            }
        }
    }

    LaunchedEffect(serverKey(server)) {
        if (server != null) {
            busy = true
            try {
                if (requireFreshLogin) {
                    val cleared = try {
                        repository.clearSavedSessionForFreshLogin(server)
                    } catch (error: CancellationException) {
                        throw error
                    } catch (_: Exception) {
                        false
                    }
                    session = if (cleared) {
                        onFreshLoginRequirementHandled()
                        AuthSessionState.SignedOut
                    } else {
                        AuthSessionState.SecureStorageUnavailable
                    }
                } else {
                    session = repository.restore(server)
                }
            } finally {
                busy = false
            }
        } else {
            session = AuthSessionState.SignedOut
        }
    }

    fun submit() {
        if (server == null || busy || username.isBlank() || password.isEmpty() ||
            (registrationMode && (displayName.isBlank() || !isValidUsername(username)))
        ) {
            return
        }
        focusManager.clearFocus()
        operationJob = scope.launch {
            busy = true
            logoutNotice = null
            try {
                session = if (registrationMode && (registrationInviteCode != null || registrationOpen)) {
                    repository.register(server, username, password, displayName, registrationInviteCode.orEmpty())
                } else {
                    repository.login(server, username, password)
                }
                password = ""
            } finally {
                busy = false
                operationJob = null
            }
        }
    }

    fun logout(profile: AuthenticatedProfile) {
        if (server == null) return
        operationJob = scope.launch {
            busy = true
            try {
                onBeforeLogout(profile)
                val result = repository.logout(server)
                username = ""
                password = ""
                usernameChange = null
                session = if (result.localSecretsCleared) {
                    AuthSessionState.SignedOut
                } else {
                    AuthSessionState.SecureStorageUnavailable
                }
                onClearAuthenticatedProfile()
                logoutNotice = when {
                    !result.localSecretsCleared -> logoutStorageClearFailedNotice
                    result.serverSessionRevoked -> logoutRevokedNotice
                    else -> logoutServerUnknownNotice
                }
            } finally {
                busy = false
                operationJob = null
            }
        }
    }

    val current = session
    // ADR 0030: an account migrated from email confirms its generated username
    // once before the app (map, sharing, push) becomes available.
    if (current is AuthSessionState.SignedIn && server != null && !current.profile.usernameConfirmed) {
        UsernameConfirmPage(
            generatedUsername = current.profile.username,
            busy = busy,
            result = usernameChange,
            onSubmit = { newUsername, currentPassword ->
                operationJob = scope.launch {
                    busy = true
                    try {
                        val result = repository.changeUsername(
                            server,
                            current.profile.id,
                            newUsername,
                            currentPassword,
                        )
                        usernameChange = result
                        when (result) {
                            is UsernameChangeResult.Changed -> {
                                usernameChange = null
                                session = AuthSessionState.SignedIn(result.profile)
                            }
                            UsernameChangeResult.SessionExpired -> {
                                usernameChange = null
                                onClearAuthenticatedProfile()
                                session = AuthSessionState.SessionExpired
                            }
                            else -> Unit
                        }
                    } finally {
                        busy = false
                        operationJob = null
                    }
                }
            },
            onLogout = { logout(current.profile) },
        )
        return
    }
    // ADR 0030 §2: codes issued at registration are shown once and must be
    // acknowledged before the app (map, sharing, push) opens.
    if (current is AuthSessionState.SignedIn && server != null && current.recoveryCodes.isNotEmpty()) {
        RecoveryCodesPage(
            codes = current.recoveryCodes,
            onSaved = {
                session = AuthSessionState.SignedIn(
                    current.profile.copy(recoveryCodesRemaining = current.recoveryCodes.size),
                )
            },
        )
        return
    }
    if (current is AuthSessionState.SignedIn && server != null) {
        LaunchedEffect(current.profile.id, openMapOnSignIn) {
            onSessionAvailable(current.profile)
            if (openMapOnSignIn) onOpenMap(current.profile)
        }
        if (freshRecoveryCodes.isNotEmpty()) {
            RecoveryCodesPage(
                codes = freshRecoveryCodes,
                onSaved = {
                    session = AuthSessionState.SignedIn(
                        current.profile.copy(recoveryCodesRemaining = freshRecoveryCodes.size),
                    )
                    freshRecoveryCodes = emptyList()
                    regenerateOpen = false
                },
            )
            return
        }
        if (approveOpen) {
            val closeApprove = {
                approveOpen = false
                approveResult = null
                approveInitialCode = ""
                approveMessage = null
            }
            ApproveDeviceLinkPage(
                initialCode = approveInitialCode,
                busy = busy,
                result = approveResult,
                linkMessage = approveMessage?.let { stringResource(it) },
                onSubmit = { code ->
                    operationJob = scope.launch {
                        busy = true
                        try {
                            val result = repository.approveDeviceLink(server, current.profile.id, code)
                            approveResult = result
                            if (result == DeviceLinkApproveResult.SessionExpired) {
                                closeApprove()
                                onClearAuthenticatedProfile()
                                session = AuthSessionState.SessionExpired
                            }
                        } finally {
                            busy = false
                            operationJob = null
                        }
                    }
                },
                onBack = closeApprove,
            )
            return
        }
        if (regenerateOpen) {
            RegenerateRecoveryCodesPage(
                remaining = current.profile.recoveryCodesRemaining,
                busy = busy,
                result = regenerateResult,
                onSubmit = { currentPassword ->
                    operationJob = scope.launch {
                        busy = true
                        try {
                            val result = repository.regenerateRecoveryCodes(
                                server,
                                current.profile.id,
                                currentPassword,
                            )
                            regenerateResult = result
                            when (result) {
                                is RecoveryCodesResult.Issued -> {
                                    regenerateResult = null
                                    freshRecoveryCodes = result.codes
                                }
                                RecoveryCodesResult.SessionExpired -> {
                                    regenerateResult = null
                                    regenerateOpen = false
                                    onClearAuthenticatedProfile()
                                    session = AuthSessionState.SessionExpired
                                }
                                else -> Unit
                            }
                        } finally {
                            busy = false
                            operationJob = null
                        }
                    }
                },
                onBack = {
                    regenerateOpen = false
                    regenerateResult = null
                },
            )
            return
        }
        SignedInMenu(
            onOpenDeviceLink = {
                approveResult = null
                approveInitialCode = ""
                approveMessage = null
                approveOpen = true
            },
            onOpenRecoveryCodes = {
                regenerateResult = null
                regenerateOpen = true
            },
            profile = current.profile,
            serverName = serverDisplayName ?: server.baseUrl,
            busy = busy,
            adminEntryEnabled = adminEntryEnabled,
            onOpenHistory = { onOpenHistory(current.profile) },
            onOpenDevices = { onOpenDevices(current.profile) },
            onOpenAdmin = { onOpenAdmin(current.profile) },
            onOpenAbout = { onOpenAbout(current.profile) },
            onOpenInvitations = { onOpenInvitations(current.profile) },
            onSwitchServer = switchToServers,
            onLogout = { logout(current.profile) },
        )
        return
    }

    if (deviceLinkMode && server != null) {
        DeviceLinkQrPage(
            server = server,
            repository = repository,
            onSignedIn = { state ->
                deviceLinkMode = false
                logoutNotice = null
                session = state
            },
            onBack = { deviceLinkMode = false },
        )
        return
    }

    if (recoverMode && server != null) {
        RecoverAccountPage(
            initialUsername = username.takeIf { isValidUsername(it) }.orEmpty(),
            busy = busy,
            result = recoverResult,
            initialMethod = recoverMethod,
            initialCode = recoverInitialCode,
            linkMessage = recoverLinkMessage?.let { stringResource(it) },
            onSubmit = { recoverUsername, code, newPassword, method ->
                operationJob = scope.launch {
                    busy = true
                    try {
                        val result = repository.recover(server, recoverUsername, code, newPassword, method)
                        recoverResult = result
                        if (result == AccountRecoveryResult.Recovered) {
                            recoverResult = null
                            recoverMode = false
                            recoverInitialCode = ""
                            recoverLinkMessage = null
                            recoverMethod = RecoveryMethod.RecoveryCode
                            username = recoverUsername
                            password = ""
                            session = AuthSessionState.SignedOut
                            logoutNotice = recoverSuccessNotice
                        }
                    } finally {
                        busy = false
                        operationJob = null
                    }
                }
            },
            onBack = {
                recoverMode = false
                recoverResult = null
                recoverInitialCode = ""
                recoverLinkMessage = null
                recoverMethod = RecoveryMethod.RecoveryCode
            },
        )
        return
    }

    val errorText = when (current) {
        AuthSessionState.SessionExpired -> stringResource(R.string.login_session_expired)
        is AuthSessionState.PasswordReset -> stringResource(
            R.string.login_password_reset,
            passwordResetTimeFormatter.format(current.resetAt),
        )
        AuthSessionState.InvalidCredentials -> stringResource(R.string.login_invalid_credentials)
        AuthSessionState.RateLimited -> stringResource(R.string.login_rate_limited)
        AuthSessionState.RegistrationDenied -> stringResource(R.string.registration_denied)
        AuthSessionState.RegistrationConflict -> stringResource(R.string.registration_conflict)
        AuthSessionState.Offline -> stringResource(R.string.login_server_unavailable)
        AuthSessionState.SecureStorageUnavailable -> stringResource(R.string.login_secure_storage_error)
        else -> null
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = OrbitSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(OrbitSpacing.lg))
        ServerChip(
            name = serverDisplayName ?: server?.baseUrl ?: stringResource(R.string.login_server_required),
            onSwitch = switchToServers,
        )
        Spacer(Modifier.height(OrbitSpacing.xxl * 2))
        Column(
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 14).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Text(
                stringResource(if (registrationMode) R.string.registration_submit else R.string.login_title),
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.SemiBold,
            )
            logoutNotice?.let { OrbitInlineMessage(it, OrbitStatusTone.Info) }
            if (approveOpen) {
                OrbitInlineMessage(
                    stringResource(R.string.device_link_sign_in_first),
                    OrbitStatusTone.Info,
                    Modifier.testTag("device-link-sign-in-first"),
                )
            }
            errorText?.let {
                OrbitInlineMessage(it, OrbitStatusTone.Error, Modifier.testTag("auth-error"))
            }
            val usernameFormatError = registrationMode && username.isNotBlank() && !isValidUsername(username)
            if (registrationMode) {
                OutlinedTextField(
                    value = displayName,
                    onValueChange = { displayName = it },
                    enabled = !busy && server != null,
                    label = { Text(stringResource(R.string.registration_display_name)) },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
                    modifier = Modifier.fillMaxWidth().testTag("auth-display-name"),
                )
            }
            OutlinedTextField(
                value = username,
                onValueChange = { username = it },
                enabled = !busy && server != null,
                label = { Text(stringResource(R.string.login_username)) },
                singleLine = true,
                isError = usernameFormatError,
                supportingText = if (registrationMode) {
                    { Text(stringResource(R.string.registration_username_help)) }
                } else {
                    null
                },
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Ascii,
                    imeAction = ImeAction.Next,
                ),
                modifier = Modifier.fillMaxWidth().testTag("auth-username"),
            )
            OutlinedTextField(
                value = password,
                onValueChange = { password = it },
                enabled = !busy && server != null,
                label = { Text(stringResource(R.string.login_password)) },
                singleLine = true,
                visualTransformation = if (passwordVisible) {
                    VisualTransformation.None
                } else {
                    PasswordVisualTransformation()
                },
                trailingIcon = {
                    IconButton(onClick = { passwordVisible = !passwordVisible }) {
                        Icon(
                            imageVector = if (passwordVisible) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility,
                            contentDescription = stringResource(
                                if (passwordVisible) R.string.login_hide_password else R.string.login_show_password,
                            ),
                        )
                    }
                },
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Password,
                    imeAction = ImeAction.Done,
                ),
                keyboardActions = KeyboardActions(onDone = { submit() }),
                modifier = Modifier.fillMaxWidth().testTag("auth-password"),
            )
            OrbitButton(
                text = stringResource(
                    if (registrationMode) R.string.registration_submit else R.string.login_submit,
                ),
                enabled = server != null && !busy && username.isNotBlank() && password.isNotEmpty() &&
                    (!registrationMode || (displayName.isNotBlank() && isValidUsername(username))),
                onClick = ::submit,
                modifier = Modifier.fillMaxWidth().testTag("auth-submit"),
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
            if (!registrationMode) {
                OrbitButton(
                    text = stringResource(R.string.recover_open),
                    enabled = !busy && server != null,
                    onClick = {
                        recoverResult = null
                        recoverMode = true
                    },
                    modifier = Modifier.fillMaxWidth().testTag("auth-open-recover"),
                    style = OrbitButtonStyle.Text,
                )
                OrbitButton(
                    text = stringResource(R.string.device_link_open),
                    enabled = !busy && server != null,
                    onClick = { deviceLinkMode = true },
                    modifier = Modifier.fillMaxWidth().testTag("auth-open-device-link"),
                    style = OrbitButtonStyle.Text,
                )
            }
            if (registrationInviteCode != null || registrationOpen) {
                OrbitButton(
                    text = stringResource(
                        if (registrationMode) R.string.login_existing_account else R.string.registration_new_account,
                    ),
                    enabled = !busy,
                    onClick = { registrationMode = !registrationMode },
                    modifier = Modifier.fillMaxWidth().testTag("auth-toggle-registration"),
                    style = OrbitButtonStyle.Text,
                )
            }
        }
        Spacer(Modifier.height(OrbitSpacing.xl))
    }
}

@Composable
private fun ServerChip(name: String, onSwitch: () -> Unit) {
    Surface(
        shape = OrbitPillShape,
        color = MaterialTheme.colorScheme.surfaceContainer,
    ) {
        Row(
            modifier = Modifier.padding(start = OrbitSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            Icon(
                Icons.Rounded.Dns,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.primary,
                modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.unit / 2),
            )
            Text(
                name,
                modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 6),
                style = MaterialTheme.typography.labelLarge,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            TextButton(onClick = onSwitch, modifier = Modifier.testTag("auth-back")) {
                Text(stringResource(R.string.login_switch_server))
            }
        }
    }
}

@Composable
private fun SignedInMenu(
    profile: AuthenticatedProfile,
    serverName: String,
    busy: Boolean,
    adminEntryEnabled: Boolean,
    onOpenHistory: () -> Unit,
    onOpenDevices: () -> Unit,
    onOpenAdmin: () -> Unit,
    onOpenAbout: () -> Unit,
    onOpenInvitations: () -> Unit,
    onOpenRecoveryCodes: () -> Unit,
    onOpenDeviceLink: () -> Unit,
    onSwitchServer: () -> Unit,
    onLogout: () -> Unit,
) {
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(title = stringResource(R.string.app_menu_title))
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth().padding(vertical = OrbitSpacing.sm),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            ) {
                OrbitAvatar(
                    name = profile.displayName,
                    seed = profile.id,
                    size = OrbitSpacing.xxl * 2,
                )
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        profile.displayName,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.testTag("my-display-name"),
                    )
                    Text(
                        listOfNotNull(
                            profile.username.takeIf { it.isNotEmpty() }?.let { "@$it" },
                            roleLabel(profile.role),
                            serverName,
                        ).joinToString(" · "),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            OrbitGroup {
                MenuRow(
                    icon = Icons.Rounded.History,
                    title = stringResource(R.string.history_title),
                    enabled = !busy,
                    onClick = onOpenHistory,
                    tag = "open-history",
                )
                OrbitGroupDivider()
                MenuRow(
                    icon = Icons.Rounded.PhoneAndroid,
                    title = stringResource(R.string.location_device_title),
                    enabled = !busy,
                    onClick = onOpenDevices,
                    tag = "open-devices",
                )
                // UI hint only: the server re-checks invitation authority on every request.
                if (profile.canInviteUsers) {
                    OrbitGroupDivider()
                    MenuRow(
                        icon = Icons.Rounded.PersonAdd,
                        title = stringResource(R.string.invite_title),
                        enabled = !busy,
                        onClick = onOpenInvitations,
                        tag = "open-invitations",
                    )
                }
                if (adminEntryEnabled && (profile.role == "owner" || profile.role == "admin")) {
                    OrbitGroupDivider()
                    MenuRow(
                        icon = Icons.Rounded.AdminPanelSettings,
                        title = stringResource(R.string.admin_open),
                        enabled = !busy,
                        onClick = onOpenAdmin,
                        tag = "open-admin",
                    )
                }
            }
            OrbitGroup {
                val remaining = profile.recoveryCodesRemaining
                Box(modifier = Modifier.heightIn(min = OrbitSpacing.xxl + OrbitSpacing.lg)) {
                    OrbitListRow(
                        headline = stringResource(R.string.recovery_codes_menu),
                        supporting = remaining?.let { recoveryCodesStatus(it) },
                        onClick = if (busy) null else onOpenRecoveryCodes,
                        leading = {
                            Icon(
                                if (remaining != null && remaining <= LOW_RECOVERY_CODES) {
                                    Icons.Rounded.Warning
                                } else {
                                    Icons.Rounded.Key
                                },
                                contentDescription = null,
                                tint = if (remaining != null && remaining <= LOW_RECOVERY_CODES) {
                                    MaterialTheme.colorScheme.error
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                            )
                        },
                        trailing = { Icon(Icons.Rounded.ChevronRight, contentDescription = null) },
                        modifier = Modifier.testTag("open-recovery-codes"),
                    )
                }
                OrbitGroupDivider()
                MenuRow(
                    icon = Icons.Rounded.QrCode2,
                    title = stringResource(R.string.device_link_menu),
                    enabled = !busy,
                    onClick = onOpenDeviceLink,
                    tag = "open-device-link",
                )
                OrbitGroupDivider()
                MenuRow(
                    icon = Icons.Rounded.SwapHoriz,
                    title = stringResource(R.string.my_switch_server),
                    enabled = !busy,
                    onClick = onSwitchServer,
                    tag = "auth-back",
                )
                OrbitGroupDivider()
                MenuRow(
                    icon = Icons.Rounded.Info,
                    title = stringResource(R.string.about_title),
                    enabled = !busy,
                    onClick = onOpenAbout,
                    tag = "open-about",
                )
            }
            OrbitGroup {
                MenuRow(
                    icon = Icons.AutoMirrored.Rounded.Logout,
                    title = stringResource(R.string.logout),
                    enabled = !busy,
                    onClick = onLogout,
                    tag = "auth-logout",
                    tint = MaterialTheme.colorScheme.error,
                    showChevron = false,
                )
            }
        }
    }
}

@Composable
private fun MenuRow(
    icon: ImageVector,
    title: String,
    enabled: Boolean,
    onClick: () -> Unit,
    tag: String,
    tint: Color = MaterialTheme.colorScheme.onSurfaceVariant,
    showChevron: Boolean = true,
) {
    Box(modifier = Modifier.heightIn(min = OrbitSpacing.xxl + OrbitSpacing.lg)) {
        OrbitListRow(
            headline = title,
            onClick = if (enabled) onClick else null,
            leading = { Icon(icon, contentDescription = null, tint = tint) },
            trailing = if (showChevron) {
                { Icon(Icons.Rounded.ChevronRight, contentDescription = null) }
            } else {
                null
            },
            modifier = Modifier.testTag(tag),
        )
    }
}

@Composable
private fun roleLabel(role: String): String = stringResource(
    when (role) {
        "owner" -> R.string.role_owner
        "admin" -> R.string.role_admin
        else -> R.string.role_user
    },
)

private fun serverKey(server: AuthServerContext?): String =
    if (server == null) "no-server" else "${server.instanceId}|${server.baseUrl}|${server.apiBasePath}"

private val passwordResetTimeFormatter: java.time.format.DateTimeFormatter =
    java.time.format.DateTimeFormatter.ofLocalizedDateTime(java.time.format.FormatStyle.SHORT)
        .withZone(java.time.ZoneId.systemDefault())
