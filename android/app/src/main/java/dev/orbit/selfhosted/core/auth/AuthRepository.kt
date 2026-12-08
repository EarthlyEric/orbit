package dev.orbit.selfhosted.core.auth

import java.util.UUID
import java.util.concurrent.CancellationException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import dev.orbit.selfhosted.core.device.ServerDeviceIdentity
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

class AuthRepository(
    private val remote: AuthRemote,
    private val tokenStore: AuthTokenStore,
    private val installationId: InstallationIdProvider,
    private val nowMillis: () -> Long = System::currentTimeMillis,
    private val appVersion: String = "",
) {
    private val operationMutex = Mutex()
    /**
     * Password-reset revocations seen per server (ADR 0030 §5), shown once on
     * the login page after the local session was cleared. In memory only.
     */
    private val passwordResetNotices = ConcurrentHashMap<AuthServerContext, java.time.Instant>()
    private val operationGenerations = ConcurrentHashMap<AuthServerContext, AtomicLong>()

    fun cancelPendingOperations(context: AuthServerContext) {
        operationGenerations.computeIfAbsent(context) { AtomicLong() }.incrementAndGet()
        runCatching { remote.cancel(context) }
    }

    suspend fun register(
        context: AuthServerContext,
        username: String,
        password: String,
        displayName: String,
        inviteCode: String,
    ): AuthSessionState {
        val generation = currentGeneration(context)
        var recoveryCodes = emptyList<String>()
        val registrationState = withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                try {
                    recoveryCodes = remote.register(
                        remote.beginOperation(context),
                        username.trim(),
                        password,
                        displayName.trim(),
                        inviteCode,
                    )
                    ensureCurrent(context, generation)
                    null
                } catch (error: CancellationException) {
                    throw error
                } catch (_: AuthForbiddenException) {
                    AuthSessionState.RegistrationDenied
                } catch (_: AuthConflictException) {
                    AuthSessionState.RegistrationConflict
                } catch (_: Exception) {
                    AuthSessionState.Offline
                }
            }
        }
        if (registrationState != null) return registrationState
        val signedIn = login(context, username, password)
        // The one-time codes ride along with the first session so the UI can
        // block on "save these" before the app opens. If the follow-up login
        // fails, the account exists and the user regenerates codes later.
        return if (signedIn is AuthSessionState.SignedIn && recoveryCodes.isNotEmpty()) {
            signedIn.copy(recoveryCodes = recoveryCodes)
        } else {
            signedIn
        }
    }

    /** Replaces the caller's recovery codes after the server re-checks the password. */
    suspend fun regenerateRecoveryCodes(
        context: AuthServerContext,
        expectedUserId: String,
        currentPassword: String,
    ): RecoveryCodesResult {
        if (currentPassword.isEmpty()) return RecoveryCodesResult.WrongPassword
        return try {
            val codes = withAuthenticatedAccess(context, expectedUserId) { operation, accessToken ->
                remote.regenerateRecoveryCodes(operation, accessToken, currentPassword)
            }
            RecoveryCodesResult.Issued(codes)
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthForbiddenException) {
            if (error.isRecoveryCooldown) RecoveryCodesResult.RecoveryCooldown else RecoveryCodesResult.WrongPassword
        } catch (_: AuthRateLimitedException) {
            RecoveryCodesResult.RateLimited
        } catch (_: AuthUnauthorizedException) {
            RecoveryCodesResult.SessionExpired
        } catch (_: Exception) {
            RecoveryCodesResult.Failed
        }
    }

    /**
     * Resets a forgotten password with one recovery code. Unauthenticated and
     * independent of any stored session; the server revokes every session of
     * the account on success, so the caller signs in again afterwards.
     */
    suspend fun recover(
        context: AuthServerContext,
        username: String,
        recoveryCode: String,
        newPassword: String,
        method: RecoveryMethod = RecoveryMethod.RecoveryCode,
    ): AccountRecoveryResult {
        val normalizedUsername = username.trim().lowercase()
        val normalizedCode = normalizeRecoveryCode(recoveryCode) ?: return AccountRecoveryResult.Rejected
        if (!isValidUsername(normalizedUsername)) return AccountRecoveryResult.Rejected
        if (!isValidNewPassword(newPassword)) return AccountRecoveryResult.InvalidPassword
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                try {
                    val operation = remote.beginOperation(context)
                    when (method) {
                        RecoveryMethod.RecoveryCode ->
                            remote.recover(operation, normalizedUsername, normalizedCode, newPassword)
                        RecoveryMethod.AdminCode ->
                            remote.resetWithAdminCode(operation, normalizedUsername, normalizedCode, newPassword)
                    }
                    ensureCurrent(context, generation)
                    AccountRecoveryResult.Recovered
                } catch (error: CancellationException) {
                    throw error
                } catch (error: AuthBadRequestException) {
                    if (error.code == RECOVERY_FAILED) {
                        AccountRecoveryResult.Rejected
                    } else {
                        AccountRecoveryResult.InvalidPassword
                    }
                } catch (_: AuthRateLimitedException) {
                    AccountRecoveryResult.RateLimited
                } catch (_: Exception) {
                    AccountRecoveryResult.Offline
                }
            }
        }
    }

    suspend fun login(
        context: AuthServerContext,
        username: String,
        password: String,
    ): AuthSessionState {
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val operation = remote.beginOperation(context)
                ensureCurrent(context, generation)
                val pair = try {
                    remote.login(operation, username.trim(), password).validated().also {
                        ensureCurrent(context, generation)
                    }
                } catch (error: CancellationException) {
                    throw error
                } catch (error: AuthUnauthorizedException) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.InvalidCredentials
                } catch (error: AuthRateLimitedException) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.RateLimited
                } catch (error: AuthSecureStorageException) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.SecureStorageUnavailable
                } catch (error: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.Offline
                }

                completeSignIn(context, generation, operation, pair)
            }
        }
    }

    /**
     * Shared by password login and device-link claim: validates the profile,
     * binds this installation as a server device and stores the session in
     * the instance-scoped token store. Any failure revokes the new session.
     */
    private suspend fun completeSignIn(
        context: AuthServerContext,
        generation: Long,
        operation: AuthRemoteOperation,
        pair: AuthTokenPair,
    ): AuthSessionState {
        val profile = try {
            remote.currentUser(operation, pair.accessToken).validated().also {
                ensureCurrent(context, generation)
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            ensureCurrent(context, generation)
            revokeBestEffort(operation, pair.accessToken)
            return error.toSessionState()
        }
        ensureCurrent(context, generation)
        val deviceId = try {
            installationId.getOrCreate()
        } catch (error: Exception) {
            ensureCurrent(context, generation)
            revokeBestEffort(operation, pair.accessToken)
            return AuthSessionState.SecureStorageUnavailable
        }
        ensureCurrent(context, generation)
        try {
            registerServerDevice(context, profile, deviceId, operation, pair.accessToken)
            ensureCurrent(context, generation)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            ensureCurrent(context, generation)
            revokeBestEffort(operation, pair.accessToken)
            return error.toSessionState()
        }
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, deviceId)
        val now = nowMillis()
        val session = StoredAuthSession(
            accessToken = pair.accessToken,
            refreshToken = pair.refreshToken,
            accessExpiresAtMillis = now + pair.expiresInSeconds * MILLIS_PER_SECOND,
            refreshExpiresAtMillis = now + REFRESH_SESSION_MILLIS,
        )
        try {
            val oldUserId = tokenStore.activeUserId(context.instanceId, context.baseUrl, deviceId)
            ensureCurrent(context, generation)
            tokenStore.save(scope, session)
            ensureCurrent(context, generation)
            tokenStore.activate(scope)
            ensureCurrent(context, generation)
            if (oldUserId != null && oldUserId != profile.id) {
                tokenStore.clear(AuthScope(context.instanceId, context.baseUrl, oldUserId, deviceId))
            }
        } catch (error: CancellationException) {
            runCatching { tokenStore.clear(scope) }
            clearActiveIfCurrent(scope)
            throw error
        } catch (error: Exception) {
            runCatching { tokenStore.clear(scope) }
            clearActiveIfCurrent(scope)
            revokeBestEffort(operation, pair.accessToken)
            return AuthSessionState.SecureStorageUnavailable
        }
        return AuthSessionState.SignedIn(profile)
    }

    /** Starts a QR device link on this signed-out device (ADR 0030 §6). */
    suspend fun startDeviceLink(context: AuthServerContext, deviceName: String = DEVICE_NAME): DeviceLinkStart? {
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                try {
                    remote.startDeviceLink(remote.beginOperation(context), deviceName).also {
                        ensureCurrent(context, generation)
                    }
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    null
                }
            }
        }
    }

    /**
     * One claim poll. On approval the new session goes through the same
     * validation, device registration and storage as a password login.
     */
    suspend fun claimDeviceLink(context: AuthServerContext, link: DeviceLinkStart): DeviceLinkClaimState {
        if (link.expiresAtMillis <= nowMillis()) return DeviceLinkClaimState.Failed
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val operation = remote.beginOperation(context)
                val pair = try {
                    remote.claimDeviceLink(operation, link.claimToken)?.validated().also {
                        ensureCurrent(context, generation)
                    } ?: return@withLock DeviceLinkClaimState.Pending
                } catch (error: CancellationException) {
                    throw error
                } catch (_: AuthBadRequestException) {
                    return@withLock DeviceLinkClaimState.Failed
                } catch (_: IllegalArgumentException) {
                    // A malformed token pair: the one-time claim is spent, so do not retry.
                    return@withLock DeviceLinkClaimState.Failed
                } catch (_: Exception) {
                    return@withLock DeviceLinkClaimState.Offline
                }
                DeviceLinkClaimState.SignedIn(completeSignIn(context, generation, operation, pair))
            }
        }
    }

    /** Approves another device's pairing code for the signed-in account. */
    suspend fun approveDeviceLink(
        context: AuthServerContext,
        expectedUserId: String,
        code: String,
    ): DeviceLinkApproveResult {
        val normalized = normalizeRecoveryCode(code) ?: return DeviceLinkApproveResult.Rejected
        return try {
            val deviceName = withAuthenticatedAccess(context, expectedUserId) { operation, accessToken ->
                remote.approveDeviceLink(operation, accessToken, normalized)
            }
            DeviceLinkApproveResult.Approved(deviceName)
        } catch (error: CancellationException) {
            throw error
        } catch (_: AuthUnauthorizedException) {
            DeviceLinkApproveResult.SessionExpired
        } catch (error: AuthForbiddenException) {
            if (error.isRecoveryCooldown) DeviceLinkApproveResult.RecoveryCooldown else DeviceLinkApproveResult.Failed
        } catch (error: AuthBadRequestException) {
            if (error.code == DEVICE_LINK_FAILED) DeviceLinkApproveResult.Rejected else DeviceLinkApproveResult.Failed
        } catch (_: AuthRateLimitedException) {
            DeviceLinkApproveResult.RateLimited
        } catch (_: Exception) {
            DeviceLinkApproveResult.Failed
        }
    }

    suspend fun restore(context: AuthServerContext): AuthSessionState {
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val deviceId = try {
                    installationId.getOrCreate()
                } catch (error: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.SecureStorageUnavailable
                }
                val userId = try {
                    tokenStore.activeUserId(context.instanceId, context.baseUrl, deviceId)
                } catch (error: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock AuthSessionState.SecureStorageUnavailable
                } ?: run {
                    ensureCurrent(context, generation)
                    return@withLock passwordResetNotices.remove(context)
                        ?.let { AuthSessionState.PasswordReset(it) }
                        ?: AuthSessionState.SignedOut
                }
                ensureCurrent(context, generation)
                if (!validUserID(userId)) {
                    val cleared = runCatching {
                        tokenStore.clearActive(context.instanceId, context.baseUrl, deviceId)
                    }.isSuccess
                    ensureCurrent(context, generation)
                    return@withLock if (cleared) {
                        AuthSessionState.SessionExpired
                    } else {
                        AuthSessionState.SecureStorageUnavailable
                    }
                }

                val scope = AuthScope(context.instanceId, context.baseUrl, userId, deviceId)
                var session = try {
                    tokenStore.read(scope)
                } catch (error: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock if (clearLocal(scope)) {
                        AuthSessionState.SessionExpired
                    } else {
                        AuthSessionState.SecureStorageUnavailable
                    }
                } ?: run {
                    ensureCurrent(context, generation)
                    return@withLock if (clearLocal(scope)) {
                        AuthSessionState.SessionExpired
                    } else {
                        AuthSessionState.SecureStorageUnavailable
                    }
                }
                ensureCurrent(context, generation)
                if (session.refreshExpiresAtMillis <= nowMillis()) {
                    return@withLock if (clearLocal(scope)) {
                        AuthSessionState.SessionExpired
                    } else {
                        AuthSessionState.SecureStorageUnavailable
                    }
                }

                val operation = remote.beginOperation(context)
                ensureCurrent(context, generation)
                try {
                    if (session.accessExpiresAtMillis <= nowMillis()) {
                        session = rotate(operation, scope, session, generation)
                    }
                    val profile = try {
                        remote.currentUser(operation, session.accessToken).validated()
                    } catch (error: AuthUnauthorizedException) {
                        ensureCurrent(context, generation)
                        session = rotate(operation, scope, session, generation)
                        remote.currentUser(operation, session.accessToken).validated()
                    }
                    ensureCurrent(context, generation)
                    if (profile.id != scope.userId) {
                        return@withLock if (clearLocal(scope)) {
                            AuthSessionState.SessionExpired
                        } else {
                            AuthSessionState.SecureStorageUnavailable
                        }
                    }
                    registerServerDevice(context, profile, deviceId, operation, session.accessToken)
                    ensureCurrent(context, generation)
                    AuthSessionState.SignedIn(profile)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: AuthUnauthorizedException) {
                    ensureCurrent(context, generation)
                    val resetAt = error.passwordResetAt
                    if (!clearLocal(scope)) AuthSessionState.SecureStorageUnavailable
                    else if (resetAt != null) AuthSessionState.PasswordReset(resetAt)
                    else AuthSessionState.SessionExpired
                } catch (error: AuthSecureStorageException) {
                    ensureCurrent(context, generation)
                    clearLocal(scope)
                    AuthSessionState.SecureStorageUnavailable
                } catch (error: Exception) {
                    ensureCurrent(context, generation)
                    AuthSessionState.Offline
                }
            }
        }
    }

    suspend fun <T> withAuthenticatedAccess(
        context: AuthServerContext,
        expectedUserId: String,
        action: suspend (AuthRemoteOperation, String) -> T,
    ): T {
        require(validUserID(expectedUserId))
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val deviceId = try {
                    installationId.getOrCreate()
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    throw AuthSecureStorageException(error)
                }
                val activeUserId = try {
                    tokenStore.activeUserId(context.instanceId, context.baseUrl, deviceId)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    throw AuthSecureStorageException(error)
                }
                if (activeUserId != expectedUserId) throw AuthUnauthorizedException()

                val scope = AuthScope(context.instanceId, context.baseUrl, expectedUserId, deviceId)
                var session = try {
                    tokenStore.read(scope)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    throw AuthSecureStorageException(error)
                } ?: throw AuthUnauthorizedException()
                if (session.refreshExpiresAtMillis <= nowMillis()) {
                    clearLocal(scope)
                    throw AuthUnauthorizedException()
                }

                val operation = remote.beginOperation(context)
                ensureCurrent(context, generation)
                try {
                    if (session.accessExpiresAtMillis <= nowMillis()) {
                        session = rotate(operation, scope, session, generation)
                    }
                    val profile = try {
                        remote.currentUser(operation, session.accessToken).validated()
                    } catch (error: AuthUnauthorizedException) {
                        ensureCurrent(context, generation)
                        session = rotate(operation, scope, session, generation)
                        remote.currentUser(operation, session.accessToken).validated()
                    }
                    if (profile.id != expectedUserId) throw AuthUnauthorizedException()
                    ensureCurrent(context, generation)
                    action(operation, session.accessToken).also {
                        ensureCurrent(context, generation)
                    }
                } catch (error: CancellationException) {
                    throw error
                } catch (error: AuthUnauthorizedException) {
                    ensureCurrent(context, generation)
                    clearLocal(scope)
                    error.passwordResetAt?.let { passwordResetNotices[context] = it }
                    throw error
                }
            }
        }
    }

    suspend fun stepUpAdmin(
        context: AuthServerContext,
        expectedUserId: String,
        password: String,
        mfaCode: String,
    ): AdminElevationToken = withAuthenticatedAccess(context, expectedUserId) { operation, accessToken ->
        try {
            remote.stepUpAdmin(operation, accessToken, password, mfaCode)
        } catch (error: AuthUnauthorizedException) {
            // Rejected step-up credentials do not invalidate the normal bearer session.
            throw AuthStepUpRejectedException(error)
        }
    }

    suspend fun adminAccess(
        context: AuthServerContext,
        expectedUserId: String,
        elevationToken: String,
    ): AdminAccessInfo = withAuthenticatedAccess(context, expectedUserId) { operation, _ ->
        try {
            remote.adminAccess(operation, elevationToken).also { access ->
                if (access.instanceId != context.instanceId ||
                    access.role !in setOf("owner", "admin")
                ) {
                    throw AuthElevationRejectedException()
                }
            }
        } catch (error: AuthUnauthorizedException) {
            // An expired/revoked elevation locks management but does not log out the user.
            throw AuthElevationRejectedException(error)
        }
    }

    /**
     * Confirms or changes the caller's username (ADR 0030). The server re-checks
     * the password, availability and the 30-day interval; a wrong password is a
     * 403 and does not end the session.
     */
    suspend fun changeUsername(
        context: AuthServerContext,
        expectedUserId: String,
        username: String,
        currentPassword: String,
    ): UsernameChangeResult {
        val normalized = username.trim().lowercase()
        if (!isValidUsername(normalized)) return UsernameChangeResult.Unavailable
        if (currentPassword.isEmpty()) return UsernameChangeResult.WrongPassword
        return try {
            val profile = withAuthenticatedAccess(context, expectedUserId) { operation, accessToken ->
                remote.changeUsername(operation, accessToken, normalized, currentPassword).validated()
            }
            if (profile.id != expectedUserId) UsernameChangeResult.Failed else UsernameChangeResult.Changed(profile)
        } catch (error: CancellationException) {
            throw error
        } catch (error: AuthForbiddenException) {
            if (error.isRecoveryCooldown) UsernameChangeResult.RecoveryCooldown else UsernameChangeResult.WrongPassword
        } catch (error: AuthConflictException) {
            if (error.code == USERNAME_CHANGE_TOO_SOON) UsernameChangeResult.TooSoon else UsernameChangeResult.Unavailable
        } catch (_: AuthRateLimitedException) {
            UsernameChangeResult.RateLimited
        } catch (_: AuthUnauthorizedException) {
            UsernameChangeResult.SessionExpired
        } catch (_: Exception) {
            UsernameChangeResult.Failed
        }
    }

    suspend fun clearSavedSessionForFreshLogin(context: AuthServerContext): Boolean {
        cancelPendingOperations(context)
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val deviceId = try {
                    installationId.getOrCreate()
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock false
                }
                ensureCurrent(context, generation)
                val userId = try {
                    tokenStore.activeUserId(context.instanceId, context.baseUrl, deviceId)
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    ensureCurrent(context, generation)
                    return@withLock false
                } ?: return@withLock true
                ensureCurrent(context, generation)
                if (!validUserID(userId)) {
                    val cleared = runCatching {
                        tokenStore.clearActive(context.instanceId, context.baseUrl, deviceId)
                    }.isSuccess
                    ensureCurrent(context, generation)
                    return@withLock cleared
                }
                val scope = AuthScope(context.instanceId, context.baseUrl, userId, deviceId)
                val cleared = clearLocal(scope)
                ensureCurrent(context, generation)
                cleared
            }
        }
    }

    suspend fun logout(context: AuthServerContext): LogoutResult {
        val generation = currentGeneration(context)
        return withContext(Dispatchers.IO) {
            operationMutex.withLock {
                ensureCurrent(context, generation)
                val operation = remote.beginOperation(context)
                ensureCurrent(context, generation)
                var revoked = false
                val deviceId = runCatching { installationId.getOrCreate() }.getOrNull()
                val activeUser = deviceId?.let {
                    runCatching { tokenStore.activeUserId(context.instanceId, context.baseUrl, it) }
                }
                val userId = activeUser?.getOrNull()
                val scope = if (deviceId != null && userId != null && validUserID(userId)) {
                    AuthScope(context.instanceId, context.baseUrl, userId, deviceId)
                } else {
                    null
                }
                val session = scope?.let { runCatching { tokenStore.read(it) }.getOrNull() }
                if (session != null && session.refreshExpiresAtMillis > nowMillis()) {
                    try {
                        val current = if (session.accessExpiresAtMillis > nowMillis()) {
                            session
                        } else {
                            rotate(operation, scope, session, generation)
                        }
                        remote.logout(operation, current.accessToken)
                        ensureCurrent(context, generation)
                        revoked = true
                    } catch (error: AuthUnauthorizedException) {
                        ensureCurrent(context, generation)
                        revoked = true
                    } catch (error: CancellationException) {
                        throw error
                    } catch (error: Exception) {
                        ensureCurrent(context, generation)
                        revoked = false
                    }
                }
                ensureCurrent(context, generation)
                val localSecretsCleared = if (scope != null) {
                    clearLocal(scope)
                } else if (deviceId != null) {
                    val pointerCleared = runCatching {
                        tokenStore.clearActive(context.instanceId, context.baseUrl, deviceId)
                    }.isSuccess
                    pointerCleared && activeUser?.isSuccess == true
                } else {
                    false
                }
                LogoutResult(serverSessionRevoked = revoked, localSecretsCleared = localSecretsCleared)
            }
        }
    }

    private suspend fun rotate(
        operation: AuthRemoteOperation,
        scope: AuthScope,
        previous: StoredAuthSession,
        generation: Long,
    ): StoredAuthSession {
        if (previous.refreshExpiresAtMillis <= nowMillis()) {
            throw AuthUnauthorizedException()
        }
        val context = operation.context
        val pair = try {
            remote.refresh(operation, previous.refreshToken).validated()
                .also { ensureCurrent(context, generation) }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            ensureCurrent(context, generation)
            if (error is AuthUnauthorizedException) throw error
            throw error
        }
        val rotated = StoredAuthSession(
            accessToken = pair.accessToken,
            refreshToken = pair.refreshToken,
            accessExpiresAtMillis = nowMillis() + pair.expiresInSeconds * MILLIS_PER_SECOND,
            refreshExpiresAtMillis = previous.refreshExpiresAtMillis,
        )
        try {
            ensureCurrent(context, generation)
            tokenStore.save(scope, rotated)
            ensureCurrent(context, generation)
        } catch (error: Exception) {
            if (error is CancellationException) throw error
            revokeBestEffort(operation, pair.accessToken)
            clearLocal(scope)
            throw AuthSecureStorageException(error)
        }
        return rotated
    }

    private fun registerServerDevice(
        context: AuthServerContext,
        profile: AuthenticatedProfile,
        installationId: String,
        operation: AuthRemoteOperation,
        accessToken: String,
    ) {
        val deviceId = ServerDeviceIdentity.derive(context, profile.id, installationId)
        val registered = remote.registerDevice(
            operation,
            accessToken,
            DeviceRegistrationRequest(
                deviceId = deviceId,
                name = DEVICE_NAME,
                appVersion = appVersion,
            ),
        )
        if (registered.id != deviceId || registered.status != ACTIVE_DEVICE_STATUS) {
            throw AuthTransportException()
        }
    }

    private fun clearLocal(scope: AuthScope): Boolean {
        val sessionCleared = runCatching { tokenStore.clear(scope) }.isSuccess
        val activeCleared = runCatching {
            tokenStore.clearActive(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
        }.isSuccess
        return sessionCleared && activeCleared
    }

    private fun clearActiveIfCurrent(scope: AuthScope) {
        val activeUserId = runCatching {
            tokenStore.activeUserId(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
        }.getOrNull()
        if (activeUserId == scope.userId) {
            runCatching {
                tokenStore.clearActive(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)
            }
        }
    }

    private fun currentGeneration(context: AuthServerContext): Long =
        operationGenerations.computeIfAbsent(context) { AtomicLong() }.get()

    private suspend fun ensureCurrent(context: AuthServerContext, expectedGeneration: Long) {
        currentCoroutineContext().ensureActive()
        if (currentGeneration(context) != expectedGeneration) {
            throw CancellationException("Server context changed")
        }
    }

    private fun revokeBestEffort(operation: AuthRemoteOperation, accessToken: String) {
        runCatching { remote.logout(operation, accessToken) }
    }

    private fun Exception.toSessionState(): AuthSessionState = when (this) {
        is AuthUnauthorizedException -> AuthSessionState.InvalidCredentials
        is AuthRateLimitedException -> AuthSessionState.RateLimited
        is AuthSecureStorageException -> AuthSessionState.SecureStorageUnavailable
        else -> AuthSessionState.Offline
    }

    private fun AuthTokenPair.validated(): AuthTokenPair {
        require(OPAQUE_TOKEN.matches(accessToken))
        require(OPAQUE_TOKEN.matches(refreshToken))
        require(accessToken != refreshToken)
        require(expiresInSeconds in 1..MAX_ACCESS_TTL_SECONDS)
        return this
    }

    private fun AuthenticatedProfile.validated(): AuthenticatedProfile {
        require(validUserID(id))
        require(role in ALLOWED_ROLES)
        require(displayName.isNotBlank())
        return this
    }

    private fun validUserID(value: String): Boolean =
        runCatching { UUID.fromString(value) }.isSuccess

    private companion object {
        const val DEVICE_NAME = "Android device"
        const val USERNAME_CHANGE_TOO_SOON = "USERNAME_CHANGE_TOO_SOON"
        const val RECOVERY_FAILED = "RECOVERY_FAILED"
        const val DEVICE_LINK_FAILED = "DEVICE_LINK_FAILED"
        const val ACTIVE_DEVICE_STATUS = "active"
        const val MILLIS_PER_SECOND = 1_000L
        const val REFRESH_SESSION_MILLIS = 30L * 24 * 60 * 60 * 1_000
        const val MAX_ACCESS_TTL_SECONDS = 15 * 60L
        val OPAQUE_TOKEN = Regex("^[A-Za-z0-9_-]{43}$")
        val ALLOWED_ROLES = setOf("owner", "admin", "user")
    }
}
