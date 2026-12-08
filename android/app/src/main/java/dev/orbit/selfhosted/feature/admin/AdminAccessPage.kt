package dev.orbit.selfhosted.feature.admin

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.LocationOff
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.ManageAccounts
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material.icons.rounded.Timer
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.TextButton
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.style.TextOverflow
import dev.orbit.selfhosted.core.design.OrbitAvatar
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitInlineMessage
import dev.orbit.selfhosted.core.design.OrbitSectionHeader
import dev.orbit.selfhosted.core.design.OrbitStatusColors
import dev.orbit.selfhosted.core.design.OrbitStatusDot
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Security
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.auth.AdminAccessInfo
import dev.orbit.selfhosted.core.auth.AdminElevationToken
import dev.orbit.selfhosted.core.auth.AuthElevationRejectedException
import dev.orbit.selfhosted.core.auth.AuthForbiddenException
import dev.orbit.selfhosted.core.auth.AuthRateLimitedException
import dev.orbit.selfhosted.core.auth.AuthRepository
import dev.orbit.selfhosted.core.auth.AuthServerContext
import dev.orbit.selfhosted.core.auth.AuthSessionState
import dev.orbit.selfhosted.core.auth.AuthStepUpRejectedException
import dev.orbit.selfhosted.core.auth.AuthUnauthorizedException
import dev.orbit.selfhosted.core.auth.AuthenticatedProfile
import dev.orbit.selfhosted.core.admin.AdminAuditException
import dev.orbit.selfhosted.core.admin.AdminAuditEvent
import dev.orbit.selfhosted.core.admin.AdminAuditReader
import dev.orbit.selfhosted.core.admin.AdminDeviceSummary
import dev.orbit.selfhosted.core.admin.AdminDevicesException
import dev.orbit.selfhosted.core.admin.AdminDevicesReader
import dev.orbit.selfhosted.core.admin.AdminOverviewException
import dev.orbit.selfhosted.core.admin.AdminOverviewReader
import dev.orbit.selfhosted.core.admin.AdminOverviewSnapshot
import dev.orbit.selfhosted.core.admin.AdminServicesException
import dev.orbit.selfhosted.core.admin.AdminServicesReader
import dev.orbit.selfhosted.core.admin.AdminServicesSnapshot
import dev.orbit.selfhosted.core.admin.AdminServiceStatus
import dev.orbit.selfhosted.core.admin.AdminPasswordResetClient
import dev.orbit.selfhosted.core.admin.AdminPasswordResetResult
import dev.orbit.selfhosted.core.admin.AdminUserSummary
import dev.orbit.selfhosted.core.admin.HttpAdminPasswordResetClient
import dev.orbit.selfhosted.core.admin.IssuedPasswordReset
import dev.orbit.selfhosted.core.admin.orbitResetLink
import dev.orbit.selfhosted.core.admin.AdminUsersException
import dev.orbit.selfhosted.core.admin.AdminUsersReader
import dev.orbit.selfhosted.core.design.OrbitButton
import dev.orbit.selfhosted.core.design.OrbitButtonStyle
import dev.orbit.selfhosted.core.design.OrbitCard
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitStatusPill
import dev.orbit.selfhosted.core.design.OrbitStatusTone
import dev.orbit.selfhosted.core.design.OrbitTopAppBar
import androidx.lifecycle.compose.LocalLifecycleOwner
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val ADMIN_ACCESS_RECHECK_MILLIS = 5_000L
private val adminDateFormatter = DateTimeFormatter
    .ofPattern("M/d HH:mm", Locale.TAIWAN)
    .withZone(ZoneId.systemDefault())

@Composable
fun AdminAccessPage(
    server: AuthServerContext,
    profile: AuthenticatedProfile,
    repository: AuthRepository,
    overviewReader: AdminOverviewReader,
    usersReader: AdminUsersReader,
    servicesReader: AdminServicesReader,
    auditReader: AdminAuditReader,
    devicesReader: AdminDevicesReader,
    onBack: () -> Unit,
    onSessionExpired: () -> Unit,
    passwordResetClient: AdminPasswordResetClient? = null,
) {
    val resetClient = passwordResetClient ?: remember { HttpAdminPasswordResetClient() }
    var resetTarget by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<AdminUserSummary?>(null)
    }
    var resetBusy by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf(false) }
    var resetError by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<Int?>(null) }
    var issuedReset by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Pair<String, IssuedPasswordReset>?>(null)
    }
    var resetNotice by remember(server.instanceId, server.baseUrl, profile.id) { mutableStateOf<Int?>(null) }
    var password by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf("")
    }
    var mfaCode by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf("")
    }
    var busy by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var errorMessage by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var elevation by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<AdminElevationToken?>(null)
    }
    var accessInfo by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<AdminAccessInfo?>(null)
    }
    var overview by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<AdminOverviewSnapshot?>(null)
    }
    var overviewAllowed by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var overviewLoading by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var overviewError by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var overviewRequestId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableIntStateOf(0)
    }
    var services by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<AdminServicesSnapshot?>(null)
    }
    var servicesAllowed by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var servicesLoading by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var servicesError by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var servicesRequestId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableIntStateOf(0)
    }
    var auditEvents by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<AdminAuditEvent>>(emptyList())
    }
    var auditNextCursor by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var auditAllowed by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var auditLoading by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var auditError by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var auditRequestId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableIntStateOf(0)
    }
    var devices by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<AdminDeviceSummary>>(emptyList())
    }
    var devicesNextCursor by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var devicesAllowed by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var devicesLoading by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var devicesError by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var devicesRequestId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableIntStateOf(0)
    }
    var users by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<List<AdminUserSummary>>(emptyList())
    }
    var usersNextCursor by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<String?>(null)
    }
    var usersAllowed by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var usersLoading by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf(false)
    }
    var usersError by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableStateOf<Int?>(null)
    }
    var usersRequestId by remember(server.instanceId, server.baseUrl, profile.id) {
        mutableIntStateOf(0)
    }
    var currentTimeMillis by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val scope = rememberCoroutineScope()

    fun clearElevation(message: Int? = null) {
        overviewReader.cancel(server)
        usersReader.cancel(server)
        servicesReader.cancel(server)
        auditReader.cancel(server)
        devicesReader.cancel(server)
        overviewRequestId += 1
        usersRequestId += 1
        servicesRequestId += 1
        auditRequestId += 1
        devicesRequestId += 1
        overview = null
        overviewAllowed = false
        overviewLoading = false
        overviewError = null
        users = emptyList()
        usersNextCursor = null
        usersAllowed = false
        usersLoading = false
        usersError = null
        services = null
        servicesAllowed = false
        servicesLoading = false
        servicesError = null
        auditEvents = emptyList()
        auditNextCursor = null
        auditAllowed = false
        auditLoading = false
        auditError = null
        devices = emptyList()
        devicesNextCursor = null
        devicesAllowed = false
        devicesLoading = false
        devicesError = null
        elevation = null
        accessInfo = null
        password = ""
        mfaCode = ""
        errorMessage = message
        busy = false
        // A one-time reset code never outlives the elevation that issued it.
        resetTarget = null
        resetBusy = false
        resetError = null
        issuedReset = null
        resetNotice = null
    }

    fun handleSessionExpired() {
        clearElevation(R.string.login_session_expired)
        onSessionExpired()
    }

    fun issueReset(token: String, target: AdminUserSummary, reason: String) {
        if (resetBusy) return
        resetBusy = true
        resetError = null
        scope.launch {
            try {
                when (val result = resetClient.issue(server, token, target.id, reason)) {
                    is AdminPasswordResetResult.Issued -> {
                        issuedReset = target.displayName to result.reset
                        resetNotice = null
                        resetTarget = null
                    }
                    AdminPasswordResetResult.Forbidden -> resetError = R.string.admin_reset_forbidden
                    AdminPasswordResetResult.InvalidReason -> resetError = R.string.admin_reset_reason_help
                    AdminPasswordResetResult.NotFound, AdminPasswordResetResult.Conflict ->
                        resetError = R.string.admin_reset_conflict
                    else -> resetError = R.string.admin_reset_failed
                }
            } catch (error: CancellationException) {
                throw error
            } catch (_: AuthElevationRejectedException) {
                clearElevation(R.string.admin_access_denied)
            } finally {
                resetBusy = false
            }
        }
    }

    fun revokeReset(token: String) {
        val current = issuedReset ?: return
        if (resetBusy) return
        resetBusy = true
        resetNotice = null
        scope.launch {
            try {
                when (resetClient.revoke(server, token, current.second.userId)) {
                    AdminPasswordResetResult.Revoked, AdminPasswordResetResult.NotFound -> issuedReset = null
                    AdminPasswordResetResult.Forbidden -> resetNotice = R.string.admin_reset_forbidden
                    else -> resetNotice = R.string.admin_reset_failed
                }
            } catch (error: CancellationException) {
                throw error
            } catch (_: AuthElevationRejectedException) {
                clearElevation(R.string.admin_access_denied)
            } finally {
                resetBusy = false
            }
        }
    }

    fun loadOverview(token: String) {
        if (!overviewAllowed || elevation?.token != token) return
        overviewReader.cancel(server)
        val requestId = ++overviewRequestId
        overview = null
        overviewError = null
        overviewLoading = true
        scope.launch {
            try {
                val snapshot = overviewReader.read(server, token)
                if (requestId == overviewRequestId && elevation?.token == token) {
                    overview = snapshot
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthElevationRejectedException) {
                if (elevation?.token == token) clearElevation(R.string.admin_access_denied)
            } catch (_: AuthForbiddenException) {
                if (requestId == overviewRequestId && elevation?.token == token) {
                    overviewAllowed = false
                    overviewError = R.string.admin_overview_forbidden
                }
            } catch (_: AdminOverviewException) {
                if (requestId == overviewRequestId && elevation?.token == token) {
                    overviewError = R.string.admin_overview_unavailable
                }
            } catch (_: Exception) {
                if (requestId == overviewRequestId && elevation?.token == token) {
                    overviewError = R.string.admin_overview_unavailable
                }
            } finally {
                if (requestId == overviewRequestId) overviewLoading = false
            }
        }
    }

    fun loadServices(token: String) {
        if (!servicesAllowed || elevation?.token != token) return
        servicesReader.cancel(server)
        val requestId = ++servicesRequestId
        services = null
        servicesError = null
        servicesLoading = true
        scope.launch {
            try {
                val snapshot = servicesReader.read(server, token)
                if (requestId == servicesRequestId && elevation?.token == token) {
                    services = snapshot
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthElevationRejectedException) {
                if (elevation?.token == token) clearElevation(R.string.admin_access_denied)
            } catch (_: AuthForbiddenException) {
                if (requestId == servicesRequestId && elevation?.token == token) {
                    servicesAllowed = false
                    servicesError = R.string.admin_services_forbidden
                    services = null
                }
            } catch (_: AdminServicesException) {
                if (requestId == servicesRequestId && elevation?.token == token) {
                    servicesError = R.string.admin_services_unavailable
                }
            } catch (_: Exception) {
                if (requestId == servicesRequestId && elevation?.token == token) {
                    servicesError = R.string.admin_services_unavailable
                }
            } finally {
                if (requestId == servicesRequestId) servicesLoading = false
            }
        }
    }

    fun loadAudit(token: String, cursor: String? = null) {
        if (!auditAllowed || elevation?.token != token) return
        auditReader.cancel(server)
        val requestId = ++auditRequestId
        if (cursor == null) {
            auditEvents = emptyList()
            auditNextCursor = null
        }
        auditError = null
        auditLoading = true
        scope.launch {
            try {
                val snapshot = auditReader.read(server, token, cursor)
                if (requestId == auditRequestId && elevation?.token == token) {
                    val previous = if (cursor == null) emptyList() else auditEvents
                    auditEvents = previous + snapshot.items
                    auditNextCursor = snapshot.nextCursor
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthElevationRejectedException) {
                if (elevation?.token == token) clearElevation(R.string.admin_access_denied)
            } catch (_: AuthForbiddenException) {
                if (requestId == auditRequestId && elevation?.token == token) {
                    auditAllowed = false
                    auditEvents = emptyList()
                    auditNextCursor = null
                    auditError = R.string.admin_audit_forbidden
                }
            } catch (_: AdminAuditException) {
                if (requestId == auditRequestId && elevation?.token == token) {
                    auditError = R.string.admin_audit_unavailable
                }
            } catch (_: Exception) {
                if (requestId == auditRequestId && elevation?.token == token) {
                    auditError = R.string.admin_audit_unavailable
                }
            } finally {
                if (requestId == auditRequestId) auditLoading = false
            }
        }
    }

    fun loadDevices(token: String, cursor: String? = null) {
        if (!devicesAllowed || elevation?.token != token) return
        devicesReader.cancel(server)
        val requestId = ++devicesRequestId
        if (cursor == null) {
            devices = emptyList()
            devicesNextCursor = null
        }
        devicesError = null
        devicesLoading = true
        scope.launch {
            try {
                val snapshot = devicesReader.read(server, token, cursor)
                if (requestId == devicesRequestId && elevation?.token == token) {
                    val previous = if (cursor == null) emptyList() else devices
                    devices = previous + snapshot.items
                    devicesNextCursor = snapshot.nextCursor
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthElevationRejectedException) {
                if (elevation?.token == token) clearElevation(R.string.admin_access_denied)
            } catch (_: AuthForbiddenException) {
                if (requestId == devicesRequestId && elevation?.token == token) {
                    devicesAllowed = false
                    devices = emptyList()
                    devicesNextCursor = null
                    devicesError = R.string.admin_devices_forbidden
                }
            } catch (_: AdminDevicesException) {
                if (requestId == devicesRequestId && elevation?.token == token) {
                    devicesError = R.string.admin_devices_unavailable
                }
            } catch (_: Exception) {
                if (requestId == devicesRequestId && elevation?.token == token) {
                    devicesError = R.string.admin_devices_unavailable
                }
            } finally {
                if (requestId == devicesRequestId) devicesLoading = false
            }
        }
    }

    fun loadUsers(token: String, cursor: String? = null) {
        if (!usersAllowed || elevation?.token != token) return
        usersReader.cancel(server)
        val requestId = ++usersRequestId
        if (cursor == null) {
            users = emptyList()
            usersNextCursor = null
        }
        usersError = null
        usersLoading = true
        scope.launch {
            try {
                val snapshot = usersReader.read(server, token, cursor)
                if (requestId == usersRequestId && elevation?.token == token) {
                    val previous = if (cursor == null) emptyList() else users
                    users = previous + snapshot.items
                    usersNextCursor = snapshot.nextCursor
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: AuthElevationRejectedException) {
                if (elevation?.token == token) clearElevation(R.string.admin_access_denied)
            } catch (_: AuthForbiddenException) {
                if (requestId == usersRequestId && elevation?.token == token) {
                    usersAllowed = false
                    users = emptyList()
                    usersNextCursor = null
                    usersError = R.string.admin_users_forbidden
                }
            } catch (_: AdminUsersException) {
                if (requestId == usersRequestId && elevation?.token == token) {
                    usersError = R.string.admin_users_unavailable
                }
            } catch (_: Exception) {
                if (requestId == usersRequestId && elevation?.token == token) {
                    usersError = R.string.admin_users_unavailable
                }
            } finally {
                if (requestId == usersRequestId) usersLoading = false
            }
        }
    }

    fun stepUp() {
        if (busy || password.isBlank() || !Regex("^[0-9]{6}$").matches(mfaCode)) return
        busy = true
        errorMessage = null
        scope.launch {
            try {
                val issued = repository.stepUpAdmin(server, profile.id, password, mfaCode)
                val verified = repository.adminAccess(server, profile.id, issued.token)
                if (issued.expiresAtMillis <= System.currentTimeMillis() ||
                    verified.instanceId != server.instanceId ||
                    verified.role !in ADMIN_ROLES
                ) {
                    throw AuthElevationRejectedException()
                }
                password = ""
                mfaCode = ""
                overview = null
                overviewError = null
                overviewAllowed =
                    ADMIN_OVERVIEW_CAPABILITY in verified.capabilities
                usersAllowed =
                    ADMIN_USERS_CAPABILITY in verified.capabilities
                servicesAllowed =
                    ADMIN_SERVICES_CAPABILITY in verified.capabilities
                auditAllowed = ADMIN_AUDIT_CAPABILITY in verified.capabilities
                devicesAllowed = ADMIN_DEVICES_CAPABILITY in verified.capabilities
                if (!overviewAllowed) {
                    overviewError = R.string.admin_overview_forbidden
                }
                auditEvents = emptyList()
                auditNextCursor = null
                auditError = if (auditAllowed) null else R.string.admin_audit_forbidden
                users = emptyList()
                usersNextCursor = null
                usersError = if (usersAllowed) null else R.string.admin_users_forbidden
                devices = emptyList()
                devicesNextCursor = null
                devicesError = if (devicesAllowed) null else R.string.admin_devices_forbidden
                elevation = issued
                accessInfo = verified
                currentTimeMillis = System.currentTimeMillis()
            } catch (error: CancellationException) {
                throw error
            } catch (error: AuthRateLimitedException) {
                errorMessage = R.string.login_rate_limited
            } catch (error: AuthStepUpRejectedException) {
                errorMessage = R.string.admin_step_up_error
            } catch (error: AuthElevationRejectedException) {
                errorMessage = R.string.admin_access_denied
            } catch (error: AuthForbiddenException) {
                errorMessage = R.string.admin_access_denied
            } catch (error: AuthUnauthorizedException) {
                handleSessionExpired()
            } catch (_: Exception) {
                errorMessage = R.string.admin_step_up_error
            } finally {
                busy = false
            }
        }
    }

    BackHandler {
        clearElevation()
        onBack()
    }

    DisposableEffect(server, repository, lifecycle) {
        val observer = androidx.lifecycle.LifecycleEventObserver { _, event ->
            if (event == androidx.lifecycle.Lifecycle.Event.ON_STOP) {
                repository.cancelPendingOperations(server)
                clearElevation(R.string.admin_background_lock)
            }
        }
        lifecycle?.addObserver(observer)
        onDispose {
            lifecycle?.removeObserver(observer)
            overviewReader.cancel(server)
            usersReader.cancel(server)
            servicesReader.cancel(server)
            auditReader.cancel(server)
            devicesReader.cancel(server)
            repository.cancelPendingOperations(server)
        }
    }

    LaunchedEffect(elevation?.token) {
        val activeElevation = elevation ?: return@LaunchedEffect
        try {
                if (overviewAllowed) {
                loadOverview(activeElevation.token)
            } else {
                overviewError = R.string.admin_overview_forbidden
            }
            if (usersAllowed) loadUsers(activeElevation.token)
            if (servicesAllowed) loadServices(activeElevation.token)
            if (auditAllowed) loadAudit(activeElevation.token)
            if (devicesAllowed) loadDevices(activeElevation.token)
            while (true) {
                val now = System.currentTimeMillis()
                currentTimeMillis = now
                val remaining = activeElevation.expiresAtMillis - now
                if (remaining <= 0) {
                    clearElevation(R.string.admin_expired)
                    break
                }
                delay(minOf(ADMIN_ACCESS_RECHECK_MILLIS, remaining))
                if (System.currentTimeMillis() >= activeElevation.expiresAtMillis) {
                    clearElevation(R.string.admin_expired)
                    break
                }
                val currentAccess =
                    repository.adminAccess(server, profile.id, activeElevation.token)
                if (currentAccess.instanceId != server.instanceId ||
                    currentAccess.role !in ADMIN_ROLES
                ) {
                    clearElevation(R.string.admin_access_denied)
                    break
                }
                if (ADMIN_OVERVIEW_CAPABILITY in currentAccess.capabilities) {
                    if (!overviewAllowed) {
                        overviewAllowed = true
                        loadOverview(activeElevation.token)
                    }
                } else {
                    overviewReader.cancel(server)
                    overviewRequestId += 1
                    overview = null
                    overviewLoading = false
                    overviewAllowed = false
                    overviewError = R.string.admin_overview_forbidden
                }
                if (ADMIN_USERS_CAPABILITY in currentAccess.capabilities) {
                    if (!usersAllowed) {
                        usersAllowed = true
                        loadUsers(activeElevation.token)
                    }
                } else {
                    usersReader.cancel(server)
                    usersRequestId += 1
                    users = emptyList()
                    usersNextCursor = null
                    usersLoading = false
                    usersAllowed = false
                    usersError = R.string.admin_users_forbidden
                }
                if (ADMIN_SERVICES_CAPABILITY in currentAccess.capabilities) {
                    if (!servicesAllowed) {
                        servicesAllowed = true
                        loadServices(activeElevation.token)
                    }
                } else {
                    servicesReader.cancel(server)
                    servicesRequestId += 1
                    services = null
                    servicesLoading = false
                    servicesAllowed = false
                    servicesError = R.string.admin_services_forbidden
                }
                if (ADMIN_AUDIT_CAPABILITY in currentAccess.capabilities) {
                    if (!auditAllowed) {
                        auditAllowed = true
                        loadAudit(activeElevation.token)
                    }
                } else {
                    auditReader.cancel(server)
                    auditRequestId += 1
                    auditEvents = emptyList()
                    auditNextCursor = null
                    auditLoading = false
                    auditAllowed = false
                    auditError = R.string.admin_audit_forbidden
                }
                if (ADMIN_DEVICES_CAPABILITY in currentAccess.capabilities) {
                    if (!devicesAllowed) {
                        devicesAllowed = true
                        loadDevices(activeElevation.token)
                    }
                } else {
                    devicesReader.cancel(server)
                    devicesRequestId += 1
                    devices = emptyList()
                    devicesNextCursor = null
                    devicesLoading = false
                    devicesAllowed = false
                    devicesError = R.string.admin_devices_forbidden
                }
                accessInfo = currentAccess
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthUnauthorizedException) {
            handleSessionExpired()
        } catch (error: AuthElevationRejectedException) {
            clearElevation(R.string.admin_access_denied)
        } catch (error: AuthForbiddenException) {
            clearElevation(R.string.admin_access_denied)
        } catch (_: Exception) {
            clearElevation(R.string.admin_step_up_error)
        }
    }

    val currentAccess = accessInfo
    val currentElevation = elevation
    val elevated = currentAccess != null && currentElevation != null

    fun refreshAll(token: String) {
        if (overviewAllowed) loadOverview(token)
        if (servicesAllowed) loadServices(token)
        if (devicesAllowed) loadDevices(token)
        if (usersAllowed) loadUsers(token)
        if (auditAllowed) loadAudit(token)
    }

    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.admin_title),
            modifier = Modifier.testTag("admin-back"),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = {
                clearElevation()
                onBack()
            },
            actions = {
                if (elevated) {
                    IconButton(
                        onClick = { currentElevation?.let { refreshAll(it.token) } },
                        modifier = Modifier.testTag("admin-refresh-all"),
                    ) {
                        Icon(Icons.Rounded.Refresh, contentDescription = stringResource(R.string.admin_refresh_all))
                    }
                    IconButton(
                        onClick = { clearElevation() },
                        modifier = Modifier.testTag("admin-lock"),
                    ) {
                        Icon(Icons.Rounded.Lock, contentDescription = stringResource(R.string.admin_lock_now))
                    }
                }
            },
        )
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .testTag("admin-access-content")
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
        ) {
            if (currentAccess != null && currentElevation != null) {
                val remainingSeconds =
                    ((currentElevation.expiresAtMillis - currentTimeMillis) / 1000L).coerceAtLeast(0L)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = OrbitSpacing.xs),
                    horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    OrbitStatusPill(
                        text = roleLabel(currentAccess.role),
                        tone = OrbitStatusTone.Info,
                        icon = Icons.Rounded.Security,
                    )
                    Spacer(Modifier.weight(1f))
                    Icon(
                        Icons.Rounded.Timer,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(OrbitSpacing.lg),
                    )
                    Text(
                        stringResource(
                            R.string.admin_expires_remaining,
                            remainingSeconds / 60,
                            remainingSeconds % 60,
                        ),
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }

                val deniedSections = listOfNotNull(
                    overviewError.takeIf { !overviewAllowed },
                    servicesError.takeIf { !servicesAllowed },
                    devicesError.takeIf { !devicesAllowed },
                    usersError.takeIf { !usersAllowed },
                    auditError.takeIf { !auditAllowed },
                )
                if (deniedSections.isNotEmpty()) {
                    OrbitGroup(modifier = Modifier.testTag("admin-denied-sections")) {
                        deniedSections.forEachIndexed { index, message ->
                            if (index > 0) OrbitGroupDivider()
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.md),
                                horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Icon(
                                    Icons.Rounded.Lock,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.xs),
                                )
                                Text(
                                    stringResource(message),
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }

                if (overviewAllowed) {
                    overviewError?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                    ) {
                        val snapshot = overview
                        StatTile(
                            label = stringResource(R.string.admin_tile_active_devices),
                            value = snapshot?.activeDevices,
                            caption = stringResource(R.string.admin_tile_active_devices_window),
                            loading = overviewLoading,
                            modifier = Modifier.weight(1f),
                        )
                        StatTile(
                            label = stringResource(R.string.admin_tile_connections),
                            value = snapshot?.webSocketConnections,
                            caption = null,
                            loading = overviewLoading,
                            modifier = Modifier.weight(1f),
                        )
                        StatTile(
                            label = stringResource(R.string.admin_tile_ingest),
                            value = snapshot?.locationIngestLastFiveMinutes,
                            caption = stringResource(R.string.admin_tile_ingest_window),
                            loading = overviewLoading,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    overview?.let { snapshot ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                stringResource(
                                    R.string.admin_overview_generated_at,
                                    adminDateFormatter.format(snapshot.generatedAt),
                                ),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier
                                    .weight(1f)
                                    .padding(horizontal = OrbitSpacing.xs),
                            )
                            TextButton(
                                onClick = { loadOverview(currentElevation.token) },
                                enabled = !overviewLoading,
                                modifier = Modifier.testTag("admin-overview-refresh"),
                            ) { Text(stringResource(R.string.admin_overview_refresh)) }
                        }
                    }
                }

                if (servicesAllowed) {
                    AdminSectionHeader(
                        title = stringResource(R.string.admin_services_title),
                        loading = servicesLoading,
                        onRefresh = { loadServices(currentElevation.token) },
                        refreshTag = "admin-services-refresh",
                        refreshLabel = stringResource(R.string.admin_services_refresh),
                    )
                    servicesError?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
                    services?.items?.takeIf { it.isNotEmpty() }?.let { items ->
                        OrbitGroup {
                            items.forEachIndexed { index, item ->
                                if (index > 0) OrbitGroupDivider()
                                val healthy = item.status == "healthy"
                                AdminRow(
                                    headline = serviceDisplayName(item),
                                    supporting = stringResource(
                                        R.string.admin_service_updated_at,
                                        adminDateFormatter.format(item.updatedAt),
                                    ),
                                    leading = {
                                        OrbitStatusDot(
                                            color = if (healthy) OrbitStatusColors.success else MaterialTheme.colorScheme.error,
                                        )
                                    },
                                    trailing = {
                                        Text(
                                            serviceStatusLabel(item),
                                            style = MaterialTheme.typography.labelLarge,
                                            color = if (healthy) OrbitStatusColors.success else MaterialTheme.colorScheme.error,
                                        )
                                    },
                                )
                            }
                        }
                    }
                }

                if (devicesAllowed) {
                    AdminSectionHeader(
                        title = stringResource(R.string.admin_devices_title),
                        loading = devicesLoading,
                        onRefresh = { loadDevices(currentElevation.token) },
                        refreshTag = "admin-devices-refresh",
                        refreshLabel = stringResource(R.string.admin_devices_refresh),
                    )
                    devicesError?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
                    AdminList(
                        empty = !devicesLoading && devicesError == null && devices.isEmpty(),
                        emptyText = stringResource(R.string.admin_devices_empty),
                        items = devices,
                    ) { device ->
                        val details = listOfNotNull(
                            stringResource(
                                R.string.admin_device_app_version,
                                device.appVersion?.takeIf(String::isNotBlank)
                                    ?: stringResource(R.string.admin_device_unknown),
                            ),
                            device.lastSeenAt?.let {
                                stringResource(R.string.admin_device_last_seen, adminDateFormatter.format(it))
                            } ?: stringResource(R.string.admin_device_never_seen),
                            device.batteryPct?.let { stringResource(R.string.admin_device_battery, "$it%") },
                        ).joinToString(" · ")
                        AdminRow(
                            headline = stringResource(R.string.admin_device_ref, device.deviceRef.take(8)),
                            supporting = details,
                            leading = {
                                Icon(
                                    Icons.Rounded.PhoneAndroid,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            },
                            trailing = if (device.status != "active") {
                                {
                                    Text(
                                        deviceStatusLabel(device),
                                        style = MaterialTheme.typography.labelMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    )
                                }
                            } else {
                                null
                            },
                        )
                    }
                    devicesNextCursor?.let { nextCursor ->
                        OrbitButton(
                            text = stringResource(R.string.admin_devices_next_page),
                            onClick = { loadDevices(currentElevation.token, nextCursor) },
                            enabled = !devicesLoading,
                            style = OrbitButtonStyle.Text,
                            modifier = Modifier.fillMaxWidth().testTag("admin-devices-next-page"),
                        )
                    }
                }

                if (usersAllowed) {
                    AdminSectionHeader(
                        title = stringResource(R.string.admin_users_title),
                        loading = usersLoading,
                        onRefresh = { loadUsers(currentElevation.token) },
                        refreshTag = "admin-users-refresh",
                        refreshLabel = stringResource(R.string.admin_users_refresh),
                    )
                    usersError?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
                    val resetAllowed = ADMIN_PASSWORD_RESET_CAPABILITY in currentAccess.capabilities
                    issuedReset?.let { (displayName, reset) ->
                        IssuedPasswordResetCard(
                            displayName = displayName,
                            link = orbitResetLink(server.baseUrl, server.instanceId, reset.code),
                            code = reset.code,
                            expiresAt = reset.expiresAt,
                            busy = resetBusy,
                            message = resetNotice,
                            onRevoke = { revokeReset(currentElevation.token) },
                            onDone = {
                                issuedReset = null
                                resetNotice = null
                            },
                        )
                    }
                    resetTarget?.let { target ->
                        AdminPasswordResetDialog(
                            displayName = target.displayName,
                            busy = resetBusy,
                            error = resetError,
                            onConfirm = { reason -> issueReset(currentElevation.token, target, reason) },
                            onDismiss = {
                                resetTarget = null
                                resetError = null
                            },
                        )
                    }
                    AdminList(
                        empty = !usersLoading && usersError == null && users.isEmpty(),
                        emptyText = stringResource(R.string.admin_users_empty),
                        items = users,
                    ) { user ->
                        AdminRow(
                            headline = stringResource(R.string.admin_user_display_name, user.displayName),
                            supporting = stringResource(
                                R.string.admin_user_created_at,
                                adminDateFormatter.format(user.createdAt),
                            ),
                            leading = { OrbitAvatar(name = user.displayName, seed = user.id, size = OrbitSpacing.xl + OrbitSpacing.xs) },
                            trailing = {
                                Text(
                                    userStatusLabel(user),
                                    style = MaterialTheme.typography.labelMedium,
                                    color = if (user.status == "active") {
                                        MaterialTheme.colorScheme.onSurfaceVariant
                                    } else {
                                        MaterialTheme.colorScheme.error
                                    },
                                )
                                if (resetAllowed && user.status == "active") {
                                    val resetDescription = stringResource(R.string.admin_reset_open, user.displayName)
                                    TextButton(
                                        onClick = {
                                            resetError = null
                                            resetTarget = user
                                        },
                                        enabled = !resetBusy,
                                        modifier = Modifier
                                            .semantics { contentDescription = resetDescription }
                                            .testTag("admin-reset-open-${user.id}"),
                                    ) {
                                        Text(stringResource(R.string.admin_reset_action))
                                    }
                                }
                            },
                        )
                    }
                    usersNextCursor?.let { nextCursor ->
                        OrbitButton(
                            text = stringResource(R.string.admin_users_next_page),
                            onClick = { loadUsers(currentElevation.token, nextCursor) },
                            enabled = !usersLoading,
                            style = OrbitButtonStyle.Text,
                            modifier = Modifier.fillMaxWidth().testTag("admin-users-next-page"),
                        )
                    }
                }

                if (auditAllowed) {
                    AdminSectionHeader(
                        title = stringResource(R.string.admin_audit_title),
                        loading = auditLoading,
                        onRefresh = { loadAudit(currentElevation.token) },
                        refreshTag = "admin-audit-refresh",
                        refreshLabel = stringResource(R.string.admin_audit_refresh),
                    )
                    auditError?.let { OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error) }
                    AdminList(
                        empty = !auditLoading && auditError == null && auditEvents.isEmpty(),
                        emptyText = stringResource(R.string.admin_audit_empty),
                        items = auditEvents,
                    ) { event ->
                        val ok = event.result == "success"
                        AdminRow(
                            headline = stringResource(R.string.admin_audit_action, auditActionLabel(event)),
                            supporting = adminDateFormatter.format(event.occurredAt),
                            leading = {
                                Icon(
                                    Icons.Rounded.ManageAccounts,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            },
                            trailing = {
                                Text(
                                    auditResultLabel(event),
                                    style = MaterialTheme.typography.labelMedium,
                                    color = if (ok) OrbitStatusColors.success else MaterialTheme.colorScheme.error,
                                )
                            },
                        )
                    }
                    auditNextCursor?.let { nextCursor ->
                        OrbitButton(
                            text = stringResource(R.string.admin_audit_next_page),
                            onClick = { loadAudit(currentElevation.token, nextCursor) },
                            enabled = !auditLoading,
                            style = OrbitButtonStyle.Text,
                            modifier = Modifier.fillMaxWidth().testTag("admin-audit-next-page"),
                        )
                    }
                }

                Row(
                    modifier = Modifier.padding(horizontal = OrbitSpacing.xs, vertical = OrbitSpacing.md),
                    horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(
                        Icons.Rounded.LocationOff,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(OrbitSpacing.lg),
                    )
                    Text(
                        stringResource(R.string.admin_no_location_access),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }

                if (currentTimeMillis >= currentElevation.expiresAtMillis) {
                    LaunchedEffect(currentElevation.token) {
                        clearElevation(R.string.admin_expired)
                    }
                }
            } else {
                val canSubmit = !busy && password.isNotBlank() && Regex("^[0-9]{6}$").matches(mfaCode)
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = OrbitSpacing.xl),
                    verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
                ) {
                    Box(
                        modifier = Modifier
                            .size(OrbitSpacing.xxl + OrbitSpacing.lg)
                            .clip(CircleShape)
                            .background(MaterialTheme.colorScheme.surfaceContainerHigh),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(Icons.Rounded.Security, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
                    }
                    Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs)) {
                        Text(stringResource(R.string.admin_step_up_title), style = MaterialTheme.typography.headlineSmall)
                        Text(
                            stringResource(R.string.admin_step_up_body),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    errorMessage?.let {
                        OrbitInlineMessage(stringResource(it), OrbitStatusTone.Error, Modifier.testTag("admin-error"))
                    }
                    OutlinedTextField(
                        value = password,
                        onValueChange = { password = it },
                        label = { Text(stringResource(R.string.admin_password)) },
                        modifier = Modifier.fillMaxWidth().testTag("admin-password"),
                        enabled = !busy,
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.Password,
                            imeAction = ImeAction.Next,
                        ),
                    )
                    OutlinedTextField(
                        value = mfaCode,
                        onValueChange = { value ->
                            if (value.length <= 6 && value.all(Char::isDigit)) mfaCode = value
                        },
                        label = { Text(stringResource(R.string.admin_mfa_code)) },
                        modifier = Modifier.fillMaxWidth().testTag("admin-mfa-code"),
                        enabled = !busy,
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(
                            keyboardType = KeyboardType.NumberPassword,
                            imeAction = ImeAction.Done,
                        ),
                        keyboardActions = KeyboardActions(onDone = { if (canSubmit) stepUp() }),
                    )
                    OrbitButton(
                        text = stringResource(R.string.admin_step_up),
                        onClick = ::stepUp,
                        enabled = canSubmit,
                        modifier = Modifier.fillMaxWidth().testTag("admin-step-up"),
                        leadingIcon = if (busy) {
                            {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(OrbitSpacing.lg + OrbitSpacing.unit / 2),
                                    strokeWidth = OrbitSpacing.unit / 2,
                                )
                            }
                        } else {
                            null
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun StatTile(
    label: String,
    value: Long?,
    caption: String?,
    loading: Boolean,
    modifier: Modifier = Modifier,
) {
    OrbitCard(modifier = modifier) {
        Column(
            modifier = Modifier.padding(OrbitSpacing.md),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.unit / 2),
        ) {
            Text(
                label,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
            )
            Text(
                when {
                    value != null -> value.toString()
                    loading -> "…"
                    else -> "—"
                },
                style = MaterialTheme.typography.headlineMedium,
            )
            Text(
                caption.orEmpty(),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun AdminSectionHeader(
    title: String,
    loading: Boolean,
    onRefresh: () -> Unit,
    refreshTag: String,
    refreshLabel: String,
) {
    OrbitSectionHeader(
        text = title,
        action = {
            if (loading) {
                CircularProgressIndicator(
                    modifier = Modifier
                        .padding(OrbitSpacing.md)
                        .size(OrbitSpacing.lg),
                    strokeWidth = OrbitSpacing.unit / 2,
                )
            } else {
                IconButton(onClick = onRefresh, modifier = Modifier.testTag(refreshTag)) {
                    Icon(Icons.Rounded.Refresh, contentDescription = refreshLabel)
                }
            }
        },
    )
}

@Composable
private fun <T> AdminList(
    empty: Boolean,
    emptyText: String,
    items: List<T>,
    row: @Composable (T) -> Unit,
) {
    if (empty) {
        Text(
            emptyText,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = OrbitSpacing.xs, vertical = OrbitSpacing.sm),
        )
    } else if (items.isNotEmpty()) {
        OrbitGroup {
            items.forEachIndexed { index, item ->
                if (index > 0) OrbitGroupDivider()
                row(item)
            }
        }
    }
}

@Composable
private fun AdminRow(
    headline: String,
    supporting: String?,
    leading: @Composable () -> Unit,
    trailing: (@Composable () -> Unit)?,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = OrbitSpacing.xxl + OrbitSpacing.lg)
            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.sm),
        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(modifier = Modifier.size(OrbitSpacing.xl + OrbitSpacing.xs), contentAlignment = Alignment.Center) {
            leading()
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(headline, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            supporting?.let {
                Text(
                    it,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        trailing?.invoke()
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

private val ADMIN_ROLES = setOf("owner", "admin")
private const val ADMIN_OVERVIEW_CAPABILITY = "admin.overview.read"
private const val ADMIN_SERVICES_CAPABILITY = "admin.services.read"
private const val ADMIN_AUDIT_CAPABILITY = "admin.audit.read"
private const val ADMIN_DEVICES_CAPABILITY = "admin.devices.read"
private const val ADMIN_USERS_CAPABILITY = "admin.users.status"
private const val ADMIN_PASSWORD_RESET_CAPABILITY = "admin.users.password_reset"

@Composable
private fun auditActionLabel(event: AdminAuditEvent): String =
    stringResource(
        when (event.action) {
            "admin.user.role_changed" -> R.string.admin_audit_role_changed
            "admin.owner.transferred" -> R.string.admin_audit_owner_transferred
            "admin.user.suspended" -> R.string.admin_audit_user_suspended
            "admin.user.reactivated" -> R.string.admin_audit_user_reactivated
            "admin.user.invitation_permission_changed" -> R.string.admin_audit_invitation_permission_changed
            "admin.registration_policy.changed" -> R.string.admin_audit_registration_policy_changed
            "auth.recovery_codes.regenerated" -> R.string.admin_audit_recovery_codes_regenerated
            "auth.password_recovered" -> R.string.admin_audit_password_recovered
            "admin.user.password_reset_issued" -> R.string.admin_audit_password_reset_issued
            "admin.user.password_reset_revoked" -> R.string.admin_audit_password_reset_revoked
            "auth.device_link.approved" -> R.string.admin_audit_device_link_approved
            else -> R.string.admin_audit_mfa_reset
        },
    )

@Composable
private fun auditResultLabel(event: AdminAuditEvent): String =
    stringResource(
        when (event.result) {
            "success" -> R.string.admin_audit_success
            "denied" -> R.string.admin_audit_denied
            else -> R.string.admin_audit_failed
        },
    )

@Composable
private fun serviceDisplayName(service: AdminServiceStatus): String =
    stringResource(
        when (service.name) {
            "api" -> R.string.admin_service_api
            "postgres" -> R.string.admin_service_postgres
            else -> R.string.admin_service_redis
        },
    )

@Composable
private fun serviceStatusLabel(service: AdminServiceStatus): String =
    stringResource(
        if (service.status == "healthy") {
            R.string.admin_service_healthy
        } else {
            R.string.admin_service_down
        },
    )

@Composable
private fun deviceStatusLabel(device: AdminDeviceSummary): String =
    stringResource(
        if (device.status == "active") {
            R.string.admin_device_registered
        } else {
            R.string.admin_device_revoked
        },
    )

@Composable
private fun userStatusLabel(user: AdminUserSummary): String =
    stringResource(
        if (user.status == "active") {
            R.string.admin_user_active
        } else {
            R.string.admin_user_suspended
        },
    )
