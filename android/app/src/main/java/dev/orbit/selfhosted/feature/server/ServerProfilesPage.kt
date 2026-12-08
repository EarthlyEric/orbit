package dev.orbit.selfhosted.feature.server

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitLoadingState
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import dev.orbit.selfhosted.core.server.DiscoveryIncompatibility
import dev.orbit.selfhosted.core.server.ServerConnectionFailure
import dev.orbit.selfhosted.core.server.ServerProfile
import dev.orbit.selfhosted.core.server.ServerProfileRepository
import dev.orbit.selfhosted.core.server.ServerProfileTestResult
import dev.orbit.selfhosted.core.server.ServerProfilesSnapshot
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

internal data class OrbitInviteQrPayload(
    val server: String,
    val serverUri: Uri,
    val instanceId: String,
    val kind: OrbitQrKind,
    val code: String?,
)

internal enum class OrbitQrKind {
    PUBLIC_SERVER,
    PRIVATE_INVITE,
}

private val serverDateTimeFormatter: DateTimeFormatter =
    DateTimeFormatter.ofPattern("M/d HH:mm", Locale.TAIWAN).withZone(ZoneId.systemDefault())

private val canonicalUuid = Regex(
    "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$",
)
private val opaqueInviteCode = Regex("^[A-Za-z0-9_-]{22,512}$")

internal fun parseOrbitInviteQr(rawValue: String?): OrbitInviteQrPayload? {
    if (rawValue.isNullOrBlank()) return null
    val uri = runCatching { Uri.parse(rawValue) }.getOrNull() ?: return null
    if (uri.scheme != "orbit" || uri.host !in setOf("server", "invite")) return null
    val expectedFields = if (uri.host == "server") {
        setOf("server", "instance_id")
    } else {
        setOf("server", "instance_id", "code")
    }
    if (uri.queryParameterNames != expectedFields) return null
    val server = uri.getQueryParameter("server") ?: return null
    val instanceId = uri.getQueryParameter("instance_id") ?: return null
    val code = uri.getQueryParameter("code")
    val serverUri = runCatching { Uri.parse(server) }.getOrNull() ?: return null
    if (
        serverUri.scheme != "https" ||
        serverUri.host.isNullOrBlank() ||
        serverUri.userInfo != null ||
        serverUri.query != null ||
        serverUri.fragment != null ||
        serverUri.toString() != server
    ) {
        return null
    }
    if (!canonicalUuid.matches(instanceId)) return null
    if (uri.host == "invite" && (code == null || !opaqueInviteCode.matches(code))) return null
    return OrbitInviteQrPayload(
        server = server,
        serverUri = serverUri,
        instanceId = instanceId,
        kind = if (uri.host == "server") OrbitQrKind.PUBLIC_SERVER else OrbitQrKind.PRIVATE_INVITE,
        code = code,
    )
}

/** Users often type a bare host; the server contract is HTTPS-only, so assume it. */
internal fun normalizeServerUrlInput(input: String): String {
    val trimmed = input.trim()
    return if (trimmed.isEmpty() || trimmed.contains("://")) trimmed else "https://$trimmed"
}

private fun hostLabel(url: String): String =
    runCatching { Uri.parse(url).host }.getOrNull()?.takeIf { it.isNotBlank() } ?: url

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun ServerProfilesPage(
    repository: ServerProfileRepository,
    selectedProfileId: String?,
    onUseForLogin: (ServerProfile) -> Unit,
    onAbout: () -> Unit,
    onUseForRegistration: (ServerProfile, String) -> Unit = { profile, _ -> onUseForLogin(profile) },
    incomingLink: String? = null,
    onIncomingLinkHandled: () -> Unit = {},
) {
    val snapshot by repository.snapshots.collectAsState(initial = ServerProfilesSnapshot.Loading)
    val profiles = (snapshot as? ServerProfilesSnapshot.Loaded)?.profiles.orEmpty()
    val selectedProfile = profiles.firstOrNull { it.profileId == selectedProfileId }
    var showSheet by remember { mutableStateOf(false) }
    var displayName by remember { mutableStateOf("") }
    var baseUrl by remember { mutableStateOf("") }
    var editingProfileId by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var connectingProfileId by remember { mutableStateOf<String?>(null) }
    var sheetMessage by remember { mutableStateOf<Int?>(null) }
    var statuses by remember { mutableStateOf<Map<String, Int>>(emptyMap()) }
    var pendingIdentity by remember { mutableStateOf<ServerProfileTestResult.IdentityChanged?>(null) }
    var pendingDelete by remember { mutableStateOf<ServerProfile?>(null) }
    var pendingServerSwitch by remember { mutableStateOf<ServerProfile?>(null) }
    var scanningQr by remember { mutableStateOf(false) }
    var scannedInstanceId by remember { mutableStateOf<String?>(null) }
    var scannedInviteKind by remember { mutableStateOf<OrbitQrKind?>(null) }
    var scannedInviteCode by remember { mutableStateOf<String?>(null) }
    var privateInviteCodes by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val snackbar = remember { SnackbarHostState() }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    fun showMessage(message: Int) {
        scope.launch { snackbar.showSnackbar(context.getString(message)) }
    }

    fun resetEditor() {
        displayName = ""
        baseUrl = ""
        editingProfileId = null
        scannedInstanceId = null
        scannedInviteKind = null
        scannedInviteCode = null
        sheetMessage = null
    }

    fun openEditor(profile: ServerProfile? = null) {
        resetEditor()
        if (profile != null) {
            editingProfileId = profile.profileId
            displayName = profile.displayName
            baseUrl = profile.baseUrl
        }
        showSheet = true
    }

    fun proceedToLogin(profile: ServerProfile) {
        val currentInstanceId = selectedProfile?.instanceId
        val targetInstanceId = profile.instanceId
        if (currentInstanceId != null && targetInstanceId != null && currentInstanceId != targetInstanceId) {
            pendingServerSwitch = profile
        } else {
            privateInviteCodes[profile.profileId]?.let { code ->
                onUseForRegistration(profile, code)
            } ?: onUseForLogin(profile)
        }
    }

    fun connect(profile: ServerProfile) {
        if (busy) return
        scope.launch {
            busy = true
            connectingProfileId = profile.profileId
            statuses = statuses - profile.profileId
            pendingIdentity = null
            try {
                when (val result = repository.testConnection(profile.profileId)) {
                    is ServerProfileTestResult.Connected -> proceedToLogin(result.profile)
                    is ServerProfileTestResult.IdentityChanged -> {
                        statuses = statuses + (profile.profileId to R.string.server_identity_changed_status)
                        pendingIdentity = result
                    }
                    is ServerProfileTestResult.Incompatible ->
                        statuses = statuses + (profile.profileId to incompatibilityMessage(result.reason))
                    is ServerProfileTestResult.Failed ->
                        statuses = statuses + (profile.profileId to connectionFailureMessage(result.reason))
                    ServerProfileTestResult.ProfileNotFound ->
                        statuses = statuses + (profile.profileId to R.string.server_profile_missing)
                }
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                statuses = statuses + (profile.profileId to R.string.server_profile_storage_error)
            } finally {
                busy = false
                connectingProfileId = null
            }
        }
    }

    fun saveFromSheet() {
        if (busy || baseUrl.isBlank()) return
        scope.launch {
            busy = true
            sheetMessage = null
            try {
                val url = normalizeServerUrlInput(baseUrl)
                val name = displayName.trim().ifEmpty { hostLabel(url) }
                val editing = editingProfileId
                val saved = repository.saveProfile(editing, name, url)
                if (editing != null) {
                    showSheet = false
                    resetEditor()
                    showMessage(R.string.server_profile_saved)
                    return@launch
                }
                when (val result = repository.testConnection(saved.profileId)) {
                    is ServerProfileTestResult.Connected -> {
                        val expectedInstanceId = scannedInstanceId
                        if (expectedInstanceId != null && result.profile.instanceId != expectedInstanceId) {
                            sheetMessage = R.string.server_qr_instance_mismatch
                            return@launch
                        }
                        if (scannedInviteKind == OrbitQrKind.PRIVATE_INVITE && scannedInviteCode != null) {
                            privateInviteCodes = privateInviteCodes +
                                (saved.profileId to scannedInviteCode.orEmpty())
                        }
                        showSheet = false
                        resetEditor()
                        proceedToLogin(result.profile)
                    }
                    is ServerProfileTestResult.IdentityChanged -> {
                        showSheet = false
                        resetEditor()
                        pendingIdentity = result
                    }
                    is ServerProfileTestResult.Incompatible ->
                        sheetMessage = if (scannedInstanceId != null) {
                            R.string.server_qr_verify_failed
                        } else {
                            incompatibilityMessage(result.reason)
                        }
                    is ServerProfileTestResult.Failed ->
                        sheetMessage = if (scannedInstanceId != null) {
                            R.string.server_qr_verify_failed
                        } else {
                            connectionFailureMessage(result.reason)
                        }
                    ServerProfileTestResult.ProfileNotFound ->
                        sheetMessage = R.string.server_profile_missing
                }
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                sheetMessage = R.string.server_invalid_profile
            } finally {
                busy = false
            }
        }
    }

    /** Applies an orbit:// server or invite link from a QR, a tapped link or a paste. */
    fun applyOrbitLink(raw: String?): Boolean {
        val payload = parseOrbitInviteQr(raw?.trim())
        showSheet = true
        if (payload == null) {
            sheetMessage = R.string.server_qr_invalid
            return false
        }
        displayName = payload.serverUri.host.orEmpty()
        baseUrl = payload.server
        scannedInstanceId = payload.instanceId
        scannedInviteKind = payload.kind
        scannedInviteCode = payload.code
        editingProfileId = null
        sheetMessage = null
        return true
    }

    LaunchedEffect(incomingLink) {
        if (incomingLink != null) {
            resetEditor()
            applyOrbitLink(incomingLink)
            onIncomingLinkHandled()
        }
    }

    fun scanQr() {
        val activity = context.findActivity()
        if (activity == null) {
            sheetMessage = R.string.server_qr_unavailable
            showSheet = true
            return
        }
        scanningQr = true
        GmsBarcodeScanning.getClient(activity)
            .startScan()
            .addOnSuccessListener { barcode -> applyOrbitLink(barcode.rawValue) }
            .addOnFailureListener {
                sheetMessage = R.string.server_qr_unavailable
                showSheet = true
            }
            .addOnCompleteListener { scanningQr = false }
    }

    Scaffold(
        snackbarHost = { SnackbarHost(snackbar, modifier = Modifier.testTag("server-feedback-host")) },
        containerColor = MaterialTheme.colorScheme.background,
        contentWindowInsets = androidx.compose.foundation.layout.WindowInsets(0),
    ) { padding ->
        Column(modifier = Modifier.fillMaxSize().padding(padding)) {
            when (snapshot) {
                ServerProfilesSnapshot.Loading -> OrbitLoadingState()
                ServerProfilesSnapshot.Unavailable -> Column(Modifier.padding(OrbitSpacing.lg)) {
                    OrbitInlineMessage(
                        stringResource(R.string.server_profiles_unavailable),
                        OrbitStatusTone.Error,
                    )
                }
                is ServerProfilesSnapshot.Loaded -> if (profiles.isEmpty()) {
                    ServerWelcome(
                        scanning = scanningQr,
                        onAdd = { openEditor() },
                        onScan = ::scanQr,
                        onAbout = onAbout,
                    )
                } else {
                    OrbitTopAppBar(
                        title = stringResource(R.string.server_profiles_title),
                        actions = {
                            IconButton(
                                onClick = ::scanQr,
                                enabled = !busy && !scanningQr,
                            ) {
                                Icon(Icons.Rounded.QrCodeScanner, stringResource(R.string.server_scan_qr))
                            }
                            IconButton(
                                onClick = { openEditor() },
                                enabled = !busy,
                                modifier = Modifier.testTag("server-open-selector"),
                            ) {
                                Icon(Icons.Rounded.Add, stringResource(R.string.server_add_first))
                            }
                        },
                    )
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState())
                            .padding(horizontal = OrbitSpacing.lg),
                        verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
                    ) {
                        OrbitGroup(modifier = Modifier.testTag("server-profile-list")) {
                            profiles.forEachIndexed { index, profile ->
                                if (index > 0) OrbitGroupDivider()
                                ServerProfileRow(
                                    profile = profile,
                                    selected = profile.profileId == selectedProfileId,
                                    connecting = connectingProfileId == profile.profileId,
                                    enabled = !busy,
                                    status = statuses[profile.profileId],
                                    onConnect = { connect(profile) },
                                    onSetDefault = {
                                        scope.launch {
                                            try {
                                                repository.setDefault(profile.profileId)
                                                showMessage(R.string.server_default_updated)
                                            } catch (error: CancellationException) {
                                                throw error
                                            } catch (_: Exception) {
                                                showMessage(R.string.server_profile_storage_error)
                                            }
                                        }
                                    },
                                    onEdit = { openEditor(profile) },
                                    onDelete = { pendingDelete = profile },
                                )
                            }
                        }
                        TextButton(
                            onClick = onAbout,
                            modifier = Modifier.align(Alignment.CenterHorizontally),
                        ) {
                            Text(stringResource(R.string.open_about))
                        }
                    }
                }
            }
        }
    }

    if (showSheet) {
        ModalBottomSheet(
            onDismissRequest = {
                if (!busy) {
                    showSheet = false
                    resetEditor()
                }
            },
            sheetState = sheetState,
            containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = OrbitSpacing.xl)
                    .padding(bottom = OrbitSpacing.xl),
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        stringResource(
                            if (editingProfileId == null) R.string.server_list_title else R.string.server_edit_title,
                        ),
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(
                        onClick = {
                            showSheet = false
                            resetEditor()
                        },
                        enabled = !busy,
                        modifier = Modifier.testTag("server-sheet-dismiss"),
                    ) {
                        Icon(Icons.Rounded.Close, stringResource(R.string.common_close))
                    }
                }
                if (scannedInviteKind != null) {
                    OrbitInlineMessage(
                        stringResource(
                            if (scannedInviteKind == OrbitQrKind.PUBLIC_SERVER) {
                                R.string.server_qr_public_scanned
                            } else {
                                R.string.server_qr_private_scanned
                            },
                        ),
                        OrbitStatusTone.Info,
                    )
                }
                OutlinedTextField(
                    value = baseUrl,
                    onValueChange = {
                        if (editingProfileId == null && it.trim().startsWith("orbit://")) {
                            applyOrbitLink(it)
                            return@OutlinedTextField
                        }
                        baseUrl = it
                        scannedInstanceId = null
                        scannedInviteKind = null
                        scannedInviteCode = null
                        sheetMessage = null
                    },
                    enabled = !busy,
                    label = { Text(stringResource(R.string.server_base_url)) },
                    placeholder = { Text(stringResource(R.string.server_base_url_hint)) },
                    singleLine = true,
                    isError = sheetMessage != null,
                    trailingIcon = if (editingProfileId == null) {
                        {
                            IconButton(
                                onClick = ::scanQr,
                                enabled = !busy && !scanningQr,
                                modifier = Modifier.testTag("server-scan-qr"),
                            ) {
                                Icon(Icons.Rounded.QrCodeScanner, stringResource(R.string.server_scan_qr))
                            }
                        }
                    } else {
                        null
                    },
                    keyboardOptions = KeyboardOptions(
                        autoCorrectEnabled = false,
                        keyboardType = KeyboardType.Uri,
                        imeAction = ImeAction.Next,
                    ),
                    modifier = Modifier.fillMaxWidth().testTag("server-base-url"),
                )
                OutlinedTextField(
                    value = displayName,
                    onValueChange = { displayName = it },
                    enabled = !busy,
                    label = { Text(stringResource(R.string.server_name)) },
                    placeholder = {
                        Text(hostLabel(normalizeServerUrlInput(baseUrl)).takeIf { baseUrl.isNotBlank() }.orEmpty())
                    },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { saveFromSheet() }),
                    modifier = Modifier.fillMaxWidth().testTag("server-name"),
                )
                sheetMessage?.let {
                    OrbitInlineMessage(
                        stringResource(it),
                        OrbitStatusTone.Error,
                        modifier = Modifier.testTag("server-feedback"),
                    )
                }
                OrbitButton(
                    text = stringResource(
                        when {
                            busy -> R.string.server_connecting
                            editingProfileId == null -> R.string.server_add
                            else -> R.string.server_save_changes
                        },
                    ),
                    onClick = ::saveFromSheet,
                    modifier = Modifier.fillMaxWidth().testTag("server-save"),
                    enabled = !busy && baseUrl.isNotBlank(),
                )
            }
        }
    }

    pendingIdentity?.let { identityChange ->
        AlertDialog(
            onDismissRequest = { pendingIdentity = null },
            title = { Text(stringResource(R.string.server_identity_changed_title)) },
            text = { Text(stringResource(R.string.server_identity_changed_message)) },
            confirmButton = {
                TextButton(
                    modifier = Modifier.testTag("server-identity-confirm"),
                    onClick = {
                        scope.launch {
                            busy = true
                            try {
                                val added = repository.confirmIdentityChange(
                                    identityChange.existing.profileId,
                                    identityChange.existing.baseUrl,
                                    identityChange.discovered,
                                )
                                if (added == null) {
                                    showMessage(R.string.server_profile_storage_error)
                                } else {
                                    statuses = statuses - identityChange.existing.profileId
                                    showMessage(R.string.server_identity_added)
                                }
                            } catch (error: CancellationException) {
                                throw error
                            } catch (_: Exception) {
                                showMessage(R.string.server_profile_storage_error)
                            } finally {
                                pendingIdentity = null
                                busy = false
                            }
                        }
                    },
                ) {
                    Text(stringResource(R.string.server_identity_confirm))
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingIdentity = null }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }

    pendingDelete?.let { profile ->
        AlertDialog(
            onDismissRequest = { pendingDelete = null },
            title = { Text(stringResource(R.string.server_delete_title, profile.displayName)) },
            text = { Text(stringResource(R.string.server_delete_confirm)) },
            confirmButton = {
                TextButton(
                    modifier = Modifier.testTag("server-delete-confirm"),
                    onClick = {
                        scope.launch {
                            busy = true
                            try {
                                repository.deleteProfile(profile.profileId)
                                statuses = statuses - profile.profileId
                                showMessage(R.string.server_profile_deleted)
                            } catch (error: CancellationException) {
                                throw error
                            } catch (_: Exception) {
                                showMessage(R.string.server_profile_storage_error)
                            } finally {
                                pendingDelete = null
                                busy = false
                            }
                        }
                    },
                ) {
                    Text(stringResource(R.string.server_delete), color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = { pendingDelete = null }) {
                    Text(stringResource(R.string.common_cancel))
                }
            },
        )
    }

    pendingServerSwitch?.let { profile ->
        val current = selectedProfile
        if (current != null) {
            AlertDialog(
                onDismissRequest = { pendingServerSwitch = null },
                title = { Text(stringResource(R.string.server_switch_confirm_title, profile.displayName)) },
                text = { Text(stringResource(R.string.server_switch_confirm_message)) },
                confirmButton = {
                    TextButton(
                        modifier = Modifier.testTag("server-switch-confirm"),
                        onClick = {
                            pendingServerSwitch = null
                            privateInviteCodes[profile.profileId]?.let { code ->
                                onUseForRegistration(profile, code)
                            } ?: onUseForLogin(profile)
                        },
                    ) {
                        Text(stringResource(R.string.server_switch_confirm))
                    }
                },
                dismissButton = {
                    TextButton(
                        modifier = Modifier.testTag("server-switch-cancel"),
                        onClick = { pendingServerSwitch = null },
                    ) {
                        Text(stringResource(R.string.server_switch_cancel))
                    }
                },
            )
        } else {
            LaunchedEffect(profile.profileId) {
                pendingServerSwitch = null
            }
        }
    }
}

@Composable
private fun ServerWelcome(
    scanning: Boolean,
    onAdd: () -> Unit,
    onScan: () -> Unit,
    onAbout: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = OrbitSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.weight(1f))
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xxl * 3)
                .clip(CircleShape)
                .background(MaterialTheme.colorScheme.surfaceContainer),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                Icons.Rounded.Dns,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.primary,
                modifier = Modifier.size(OrbitSpacing.xxl + OrbitSpacing.lg),
            )
        }
        Spacer(Modifier.height(OrbitSpacing.xl))
        Text(
            stringResource(R.string.server_no_profile),
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.SemiBold,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.height(OrbitSpacing.sm))
        Text(
            stringResource(R.string.server_empty_intro),
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 10),
        )
        Spacer(Modifier.weight(1f))
        Column(
            modifier = Modifier.widthIn(max = OrbitSpacing.xxl * 14).fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        ) {
            OrbitButton(
                text = stringResource(R.string.server_add_first),
                onClick = onAdd,
                modifier = Modifier.fillMaxWidth().testTag("server-open-selector"),
                leadingIcon = { Icon(Icons.Rounded.Add, contentDescription = null) },
            )
            OrbitButton(
                text = stringResource(if (scanning) R.string.server_qr_scanning else R.string.server_scan_qr),
                onClick = onScan,
                enabled = !scanning,
                modifier = Modifier.fillMaxWidth().testTag("server-scan-qr-welcome"),
                style = OrbitButtonStyle.Secondary,
                leadingIcon = { Icon(Icons.Rounded.QrCodeScanner, contentDescription = null) },
            )
            TextButton(onClick = onAbout, modifier = Modifier.align(Alignment.CenterHorizontally)) {
                Text(stringResource(R.string.open_about))
            }
        }
        Spacer(Modifier.height(OrbitSpacing.lg))
    }
}

@Composable
private fun ServerProfileRow(
    profile: ServerProfile,
    selected: Boolean,
    connecting: Boolean,
    enabled: Boolean,
    status: Int?,
    onConnect: () -> Unit,
    onSetDefault: () -> Unit,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
) {
    var menuOpen by remember { mutableStateOf(false) }
    val details = buildList {
        add(hostLabel(profile.baseUrl))
        if (profile.isDefault) add(stringResource(R.string.server_default_profile))
        profile.lastConnectedAtMillis?.let {
            add(stringResource(R.string.server_last_connected, serverDateTimeFormatter.format(Instant.ofEpochMilli(it))))
        }
    }.joinToString(" · ")
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = OrbitSpacing.xxl * 2 + OrbitSpacing.sm)
            .clickable(enabled = enabled, role = Role.Button, onClick = onConnect)
            .testTag("server-use-${profile.profileId}")
            .padding(start = OrbitSpacing.lg, end = OrbitSpacing.xs, top = OrbitSpacing.md, bottom = OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
    ) {
        Box(
            modifier = Modifier
                .size(OrbitSpacing.xl + OrbitSpacing.md + OrbitSpacing.xs)
                .clip(CircleShape)
                .background(
                    if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.2f)
                    else MaterialTheme.colorScheme.surfaceContainerHigh,
                ),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                Icons.Rounded.Dns,
                contentDescription = null,
                tint = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(OrbitSpacing.unit / 2)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm)) {
                Text(
                    profile.displayName,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (selected) {
                    Text(
                        stringResource(R.string.server_current_profile),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.primary,
                    )
                }
            }
            Text(
                details,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (status != null) {
                Text(
                    stringResource(status),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.testTag("server-status-${profile.profileId}"),
                )
            }
        }
        if (connecting) {
            Box(Modifier.size(OrbitSpacing.minTouchTarget), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(
                    modifier = Modifier.size(OrbitSpacing.xl),
                    strokeWidth = OrbitSpacing.unit / 2,
                )
            }
        } else {
            Box {
                IconButton(
                    onClick = { menuOpen = true },
                    enabled = enabled,
                    modifier = Modifier.testTag("server-menu-${profile.profileId}"),
                ) {
                    Icon(Icons.Rounded.MoreVert, stringResource(R.string.common_more))
                }
                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                    if (!profile.isDefault) {
                        DropdownMenuItem(
                            text = { Text(stringResource(R.string.server_set_default)) },
                            onClick = {
                                menuOpen = false
                                onSetDefault()
                            },
                            modifier = Modifier.testTag("server-set-default-${profile.profileId}"),
                        )
                    }
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.server_edit)) },
                        onClick = {
                            menuOpen = false
                            onEdit()
                        },
                        modifier = Modifier.testTag("server-edit-${profile.profileId}"),
                    )
                    DropdownMenuItem(
                        text = { Text(stringResource(R.string.server_delete), color = MaterialTheme.colorScheme.error) },
                        onClick = {
                            menuOpen = false
                            onDelete()
                        },
                        modifier = Modifier.testTag("server-delete-${profile.profileId}"),
                    )
                }
            }
        }
    }
}

private fun incompatibilityMessage(reason: DiscoveryIncompatibility): Int = when (reason) {
    DiscoveryIncompatibility.WRONG_PRODUCT -> R.string.server_wrong_product
    DiscoveryIncompatibility.UNSUPPORTED_API_VERSION -> R.string.server_unsupported_api
    DiscoveryIncompatibility.INVALID_API_BASE_PATH -> R.string.server_invalid_api_path
    DiscoveryIncompatibility.PASSWORD_AUTH_UNAVAILABLE -> R.string.server_password_auth_unavailable
    DiscoveryIncompatibility.BUILD_MISMATCH -> R.string.server_build_mismatch
}

private fun connectionFailureMessage(reason: ServerConnectionFailure): Int = when (reason) {
    ServerConnectionFailure.INVALID_URL -> R.string.server_invalid_profile
    ServerConnectionFailure.REDIRECT_REJECTED -> R.string.server_redirect_rejected
    ServerConnectionFailure.TLS_ERROR -> R.string.server_tls_error
    ServerConnectionFailure.TIMEOUT -> R.string.server_timeout
    ServerConnectionFailure.OFFLINE -> R.string.server_offline
    ServerConnectionFailure.INVALID_DISCOVERY -> R.string.server_invalid_discovery
    ServerConnectionFailure.PROFILE_STORAGE -> R.string.server_profile_storage_error
}
