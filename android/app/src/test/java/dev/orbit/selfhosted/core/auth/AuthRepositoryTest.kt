package dev.orbit.selfhosted.core.auth

import dev.orbit.selfhosted.core.device.ServerDeviceIdentity
import java.util.UUID
import java.util.concurrent.CancellationException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.supervisorScope
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AuthRepositoryTest {
    private val context = AuthServerContext(
        instanceId = "c72afe01-00b0-4000-8000-000000000001",
        baseUrl = "https://orbit.example.invalid/orbit",
        apiBasePath = "/api/v1",
    )
    private val profile = AuthenticatedProfile(
        id = "7b0be5c7-2818-44e2-8e35-84cd0bdcae5b",
        displayName = "Synthetic Person",
        role = "user",
    )

    @Test
    fun loginUsesMeIdentityAndScopesEncryptedStore() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)

        val state = repository.login(context, " person@example.invalid ", "synthetic password")

        assertEquals(AuthSessionState.SignedIn(profile), state)
        assertEquals("person@example.invalid", remote.loginUsername)
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        assertEquals("access-${1}".padEnd(43, 'a'), store.read(scope)?.accessToken)
        assertEquals(1, remote.profileCalls)
        assertEquals(1, remote.registeredDevices.size)
        val registration = remote.registeredDevices.single()
        assertEquals(
            ServerDeviceIdentity.derive(context, profile.id, DEVICE_ID),
            registration.deviceId,
        )
        assertEquals("test-version", registration.appVersion)
    }

    @Test
    fun expiredAccessRotatesRefreshAndPreservesFixedSessionDeadline() = runBlocking {
        var now = 1_000_000L
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store) { now }
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        val originalExpiry = store.read(scope)!!.refreshExpiresAtMillis
        now = store.read(scope)!!.accessExpiresAtMillis + 1

        val restored = repository.restore(context)

        assertEquals(AuthSessionState.SignedIn(profile), restored)
        assertEquals(1, remote.refreshCalls)
        assertEquals(originalExpiry, store.read(scope)?.refreshExpiresAtMillis)
        assertEquals("rotated-access".padEnd(43, 'c'), store.read(scope)?.accessToken)
        assertEquals(2, remote.registeredDevices.size)
        assertEquals(remote.registeredDevices[0].deviceId, remote.registeredDevices[1].deviceId)
    }

    @Test
    fun failedDeviceRegistrationDoesNotPersistSessionAndRevokesLoginToken() = runBlocking {
        val remote = FakeRemote(profile).apply {
            registerDeviceError = AuthTransportException()
        }
        val store = FakeTokenStore()
        val repository = repository(remote, store)

        assertEquals(
            AuthSessionState.Offline,
            repository.login(context, "person@example.invalid", "synthetic password"),
        )

        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        assertFalse(store.contains(scope))
        assertEquals(1, remote.logoutCalls)
    }

    @Test
    fun rejectedRefreshClearsTokensAndReportsExpiredSession() = runBlocking {
        var now = 1_000_000L
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store) { now }
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        now = store.read(scope)!!.accessExpiresAtMillis + 1
        remote.refreshError = AuthUnauthorizedException()

        assertEquals(AuthSessionState.SessionExpired, repository.restore(context))
        assertEquals(null, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        assertEquals(null, store.read(scope))
    }

    @Test
    fun transientRestoreFailurePreservesEncryptedSession() = runBlocking {
        var now = 1_000_000L
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store) { now }
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        val previous = store.read(scope)
        remote.profileError = AuthTransportException()

        assertEquals(AuthSessionState.Offline, repository.restore(context))
        assertEquals(previous, store.read(scope))
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
    }

    @Test
    fun logoutClearsLocalSecretsEvenWhenServerIsUnavailable() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        remote.logoutError = AuthTransportException()

        val result = repository.logout(context)

        assertFalse(result.serverSessionRevoked)
        assertTrue(result.localSecretsCleared)
        assertEquals(null, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        assertEquals(null, store.read(scope))
    }

    @Test
    fun logoutDoesNotClaimLocalClearWhenSecureStoreFails() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        store.clearError = AuthSecureStorageException()

        val result = repository.logout(context)

        assertFalse(result.localSecretsCleared)
        assertTrue(store.contains(scope))
    }

    @Test
    fun logoutDoesNotClaimLocalClearWhenActiveAccountCannotBeRead() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        store.activeLookupError = AuthSecureStorageException()

        val result = repository.logout(context)

        assertFalse(result.localSecretsCleared)
        assertTrue(store.contains(scope))
    }

    @Test
    fun serverAndAccountScopesDoNotShareAnActiveIdentity() = runBlocking {
        val secondProfile = profile.copy(id = UUID.randomUUID().toString())
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        remote.profile = secondProfile
        val secondContext = context.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            baseUrl = "https://other.example.invalid/prefix",
        )

        assertEquals(AuthSessionState.SignedOut, repository.restore(secondContext))
        assertTrue(repository.login(secondContext, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)

        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        assertEquals(secondProfile.id, store.activeUserId(secondContext.instanceId, secondContext.baseUrl, DEVICE_ID))
        assertEquals(null, store.read(AuthScope(secondContext.instanceId, secondContext.baseUrl, profile.id, DEVICE_ID)))
        remote.profile = profile
        assertEquals(AuthSessionState.SignedIn(profile), repository.restore(context))
        remote.profile = secondProfile
        assertEquals(AuthSessionState.SignedIn(secondProfile), repository.restore(secondContext))
    }

    @Test
    fun switchingToNewInstanceClearsOnlyThatInstancesSavedSession() = runBlocking {
        val secondProfile = profile.copy(id = UUID.randomUUID().toString())
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val secondContext = context.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            baseUrl = "https://other.example.invalid/prefix",
        )
        remote.profile = secondProfile
        assertTrue(
            repository.login(secondContext, "person@example.invalid", "synthetic password") is
                AuthSessionState.SignedIn,
        )
        val firstScope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        val secondScope = AuthScope(
            secondContext.instanceId,
            secondContext.baseUrl,
            secondProfile.id,
            DEVICE_ID,
        )

        assertTrue(repository.clearSavedSessionForFreshLogin(secondContext))

        assertEquals(null, store.activeUserId(secondContext.instanceId, secondContext.baseUrl, DEVICE_ID))
        assertFalse(store.contains(secondScope))
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        assertTrue(store.contains(firstScope))
        assertEquals(listOf(secondContext), remote.cancelledContexts)
        assertEquals(AuthSessionState.SignedOut, repository.restore(secondContext))
    }

    @Test
    fun freshLoginFailsClosedWhenTargetSessionCannotBeRead() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        store.activeLookupError = AuthSecureStorageException()

        assertFalse(repository.clearSavedSessionForFreshLogin(context))

        assertTrue(store.contains(scope))
        assertEquals(listOf(context), remote.cancelledContexts)
    }

    @Test
    fun authenticatedAccessIsScopedToActiveUserAndKeepsTokenInsideRequestClosure() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        val expectedToken = store.read(scope)!!.accessToken
        var receivedToken: String? = null

        val result = repository.withAuthenticatedAccess(context, profile.id) { operation, token ->
            assertEquals(context, operation.context)
            receivedToken = token
            "request-complete"
        }

        assertEquals("request-complete", result)
        assertEquals(expectedToken, receivedToken)
        assertEquals(2, remote.profileCalls)
        val otherUser = UUID.randomUUID().toString()
        var unauthorizedActionCalled = false
        val failure = runCatching {
            repository.withAuthenticatedAccess(context, otherUser) { _, _ ->
                unauthorizedActionCalled = true
            }
        }.exceptionOrNull()
        assertTrue(failure is AuthUnauthorizedException)
        assertFalse(unauthorizedActionCalled)
    }

    @Test
    fun authenticatedAccessClearsOnlyCurrentScopeAfterUnauthorizedResponse() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)

        val failure = runCatching {
            repository.withAuthenticatedAccess(context, profile.id) { _, _ ->
                throw AuthUnauthorizedException()
            }
        }.exceptionOrNull()

        assertTrue(failure is AuthUnauthorizedException)
        assertFalse(store.contains(scope))
        assertEquals(null, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
    }

    @Test
    fun stepUpAndAdminAccessDoNotPersistElevationToken() = runBlocking {
        val ownerProfile = profile.copy(role = "owner")
        val remote = FakeRemote(ownerProfile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)

        val elevation = repository.stepUpAdmin(
            context,
            ownerProfile.id,
            "synthetic password",
            "123456",
        )
        val info = repository.adminAccess(context, ownerProfile.id, elevation.token)

        assertEquals("elevation-token".padEnd(43, 'e'), elevation.token)
        assertEquals(ownerProfile.id, remote.stepUpPrincipalId)
        assertEquals(elevation.token, remote.adminAccessToken)
        assertEquals(ownerProfile.role, info.role)
        assertEquals("access-1".padEnd(43, 'a'), store.read(AuthScope(
            context.instanceId,
            context.baseUrl,
            ownerProfile.id,
            DEVICE_ID,
        ))?.accessToken)
    }

    @Test
    fun rejectedStepUpAndElevationKeepTheNormalSessionButRejectManagementAccess() = runBlocking {
        val ownerProfile = profile.copy(role = "owner")
        val remote = FakeRemote(ownerProfile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)
        val scope = AuthScope(context.instanceId, context.baseUrl, ownerProfile.id, DEVICE_ID)

        remote.stepUpError = AuthUnauthorizedException()
        val stepUpError = runCatching {
            repository.stepUpAdmin(context, ownerProfile.id, "wrong password", "000000")
        }.exceptionOrNull()
        assertTrue(stepUpError is AuthStepUpRejectedException)
        assertTrue(store.contains(scope))
        assertEquals(ownerProfile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))

        remote.stepUpError = null
        remote.adminAccessError = AuthUnauthorizedException()
        val accessError = runCatching {
            repository.adminAccess(context, ownerProfile.id, "expired-elevation")
        }.exceptionOrNull()
        assertTrue(accessError is AuthElevationRejectedException)
        assertTrue(store.contains(scope))
        assertEquals(ownerProfile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
    }

    @Test
    fun adminAccessRejectsAnUnexpectedInstanceOrNonAdminRole() = runBlocking {
        val ownerProfile = profile.copy(role = "owner")
        val remote = FakeRemote(ownerProfile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person@example.invalid", "synthetic password") is AuthSessionState.SignedIn)

        remote.adminAccessInstanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2" // gitleaks:allow synthetic instance id
        assertTrue(
            runCatching {
                repository.adminAccess(context, ownerProfile.id, "elevation-token")
            }.exceptionOrNull() is AuthElevationRejectedException,
        )

        remote.adminAccessInstanceId = context.instanceId
        remote.adminAccessRole = "user"
        assertTrue(
            runCatching {
                repository.adminAccess(context, ownerProfile.id, "elevation-token")
            }.exceptionOrNull() is AuthElevationRejectedException,
        )
    }

    @Test
    fun cancellingInFlightLoginDiscardsLateCredentialsAndOnlyCancelsThatInstance() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        val requestStarted = CountDownLatch(1)
        val finishRequest = CountDownLatch(1)
        remote.loginStarted = requestStarted
        remote.loginRelease = finishRequest

        supervisorScope {
            val pendingLogin = async(Dispatchers.IO) {
                repository.login(context, "person@example.invalid", "synthetic password")
            }
            assertTrue(requestStarted.await(5, TimeUnit.SECONDS))

            repository.cancelPendingOperations(context)

            val failure = runCatching { pendingLogin.await() }.exceptionOrNull()
            assertTrue(failure is CancellationException)
        }

        val firstScope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        assertEquals(listOf(context), remote.cancelledContexts)
        assertEquals(0, remote.profileCalls)
        assertFalse(store.contains(firstScope))
        assertEquals(null, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))

        val otherContext = context.copy(
            instanceId = "e07ee0b4-c4db-46d5-b744-903b71a703d2",
            baseUrl = "https://other.example.invalid/prefix",
        )
        assertEquals(
            AuthSessionState.SignedIn(profile),
            repository.login(otherContext, "person@example.invalid", "synthetic password"),
        )
        assertEquals(1, remote.cancelledContexts.size)
    }

    @Test
    fun deviceLinkClaimPollsThenSignsInThroughTheLoginPath() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        val link = repository.startDeviceLink(context)!!
        val pair = AuthTokenPair("linked-access".padEnd(43, 'a'), "linked-refresh".padEnd(43, 'b'), 900)
        remote.claimResponses.addAll(listOf(null, pair))

        assertEquals(DeviceLinkClaimState.Pending, repository.claimDeviceLink(context, link))
        assertEquals(0, remote.registeredDevices.size)
        assertEquals(
            DeviceLinkClaimState.SignedIn(AuthSessionState.SignedIn(profile)),
            repository.claimDeviceLink(context, link),
        )
        val scope = AuthScope(context.instanceId, context.baseUrl, profile.id, DEVICE_ID)
        assertEquals(pair.accessToken, store.read(scope)?.accessToken)
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        assertEquals(1, remote.registeredDevices.size)
        assertFalse("claim token must not leak via toString", link.toString().contains(CLAIM_TOKEN))
    }

    @Test
    fun deviceLinkClaimMapsFailuresAndNeverPollsAfterExpiry() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        var now = 1_000_000L
        val repository = repository(remote, store) { now }
        val link = repository.startDeviceLink(context)!!
        remote.claimResponses.addAll(
            listOf(
                AuthBadRequestException("DEVICE_LINK_FAILED"),
                AuthTransportException(),
                AuthTokenPair("short", "short-refresh", 900),
            ),
        )
        assertEquals(DeviceLinkClaimState.Failed, repository.claimDeviceLink(context, link))
        assertEquals(DeviceLinkClaimState.Offline, repository.claimDeviceLink(context, link))
        assertEquals(DeviceLinkClaimState.Failed, repository.claimDeviceLink(context, link))
        assertEquals(null, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
        now = link.expiresAtMillis
        val calls = remote.claimCalls
        assertEquals(DeviceLinkClaimState.Failed, repository.claimDeviceLink(context, link))
        assertEquals(calls, remote.claimCalls)
    }

    @Test
    fun deviceLinkApprovalNormalizesCodeAndMapsServerErrors() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person", "synthetic password") is AuthSessionState.SignedIn)

        assertEquals(DeviceLinkApproveResult.Rejected, repository.approveDeviceLink(context, profile.id, "nope"))
        assertEquals(null, remote.approvedCode)
        assertEquals(
            DeviceLinkApproveResult.Approved("Synthetic Tablet"),
            repository.approveDeviceLink(context, profile.id, "abcd-efgh-jkmn-pqrs"),
        )
        assertEquals("ABCDEFGHJKMNPQRS", remote.approvedCode)

        remote.approveError = AuthBadRequestException("DEVICE_LINK_FAILED")
        assertEquals(DeviceLinkApproveResult.Rejected, repository.approveDeviceLink(context, profile.id, "ABCDEFGHJKMNPQRS"))
        remote.approveError = AuthForbiddenException(ERROR_ACCOUNT_RECOVERY_COOLDOWN, 60)
        assertEquals(
            DeviceLinkApproveResult.RecoveryCooldown,
            repository.approveDeviceLink(context, profile.id, "ABCDEFGHJKMNPQRS"),
        )
        remote.approveError = AuthRateLimitedException()
        assertEquals(DeviceLinkApproveResult.RateLimited, repository.approveDeviceLink(context, profile.id, "ABCDEFGHJKMNPQRS"))
        remote.approveError = AuthUnauthorizedException()
        assertEquals(
            DeviceLinkApproveResult.SessionExpired,
            repository.approveDeviceLink(context, profile.id, "ABCDEFGHJKMNPQRS"),
        )
    }

    private fun repository(
        remote: FakeRemote,
        store: FakeTokenStore,
        now: () -> Long = { 1_000_000L },
    ) = AuthRepository(
        remote,
        store,
        InstallationIdProvider { DEVICE_ID },
        now,
        appVersion = "test-version",
    )

    @Test
    fun changeUsernameReturnsServerProfileAndKeepsSession() = runBlocking {
        val remote = FakeRemote(profile.copy(username = "person", usernameConfirmed = false))
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person", "synthetic password") is AuthSessionState.SignedIn)

        val result = repository.changeUsername(context, profile.id, "  New.Name ", "synthetic password")

        assertTrue(result is UsernameChangeResult.Changed)
        val changed = (result as UsernameChangeResult.Changed).profile
        assertEquals("new.name", changed.username)
        assertTrue(changed.usernameConfirmed)
        assertEquals("new.name", remote.changedUsername)
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))
    }

    @Test
    fun changeUsernameMapsServerRejectionsWithoutClearingSession() = runBlocking {
        val remote = FakeRemote(profile.copy(username = "person", usernameConfirmed = false))
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person", "synthetic password") is AuthSessionState.SignedIn)

        remote.changeUsernameError = AuthForbiddenException()
        assertEquals(UsernameChangeResult.WrongPassword, repository.changeUsername(context, profile.id, "person", "wrong"))
        remote.changeUsernameError = AuthConflictException("USERNAME_CHANGE_TOO_SOON")
        assertEquals(UsernameChangeResult.TooSoon, repository.changeUsername(context, profile.id, "other", "pw"))
        remote.changeUsernameError = AuthConflictException("USERNAME_UNAVAILABLE")
        assertEquals(UsernameChangeResult.Unavailable, repository.changeUsername(context, profile.id, "other", "pw"))
        remote.changeUsernameError = AuthRateLimitedException()
        assertEquals(UsernameChangeResult.RateLimited, repository.changeUsername(context, profile.id, "other", "pw"))
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))

        // Invalid format and empty password never reach the server.
        remote.changeUsernameError = null
        val calls = remote.changeUsernameCalls
        assertEquals(UsernameChangeResult.Unavailable, repository.changeUsername(context, profile.id, "a..b", "pw"))
        assertEquals(UsernameChangeResult.WrongPassword, repository.changeUsername(context, profile.id, "other", ""))
        assertEquals(calls, remote.changeUsernameCalls)
    }

    @Test
    fun changeUsernameForAnotherActiveUserIsRejectedLocally() = runBlocking {
        val remote = FakeRemote(profile)
        val repository = repository(remote, FakeTokenStore())
        assertTrue(repository.login(context, "person", "synthetic password") is AuthSessionState.SignedIn)

        val result = repository.changeUsername(
            context,
            "00000000-0000-4000-8000-0000000000ff",
            "other",
            "synthetic password",
        )

        assertEquals(UsernameChangeResult.SessionExpired, result)
        assertEquals(0, remote.changeUsernameCalls)
    }

    @Test
    fun registrationCarriesOneTimeRecoveryCodesIntoFirstSession() = runBlocking {
        val codes = List(10) { "ABCD-EFGH-JKMN-PQR$it" }
        val remote = FakeRemote(profile).apply { registerCodes = codes }
        val repository = repository(remote, FakeTokenStore())

        val state = repository.register(context, "person", "synthetic password", "Person", "")

        assertEquals(AuthSessionState.SignedIn(profile, codes), state)
        // A later restore never brings the plaintext codes back.
        assertEquals(AuthSessionState.SignedIn(profile), repository.restore(context))
    }

    @Test
    fun recoverMapsServerOutcomesAndValidatesLocally() = runBlocking {
        val remote = FakeRemote(profile)
        val repository = repository(remote, FakeTokenStore())

        assertEquals(
            AccountRecoveryResult.Recovered,
            repository.recover(context, " Person ", "abcd-efgh-jkmn-pqrs", "a new synthetic password"),
        )
        assertEquals("person", remote.recoverUsername)
        assertEquals("ABCDEFGHJKMNPQRS", remote.recoverCode)

        remote.recoverError = AuthBadRequestException("RECOVERY_FAILED")
        assertEquals(AccountRecoveryResult.Rejected, repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "a new synthetic password"))
        remote.recoverError = AuthRateLimitedException()
        assertEquals(AccountRecoveryResult.RateLimited, repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "a new synthetic password"))
        remote.recoverError = AuthTransportException()
        assertEquals(AccountRecoveryResult.Offline, repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "a new synthetic password"))

        val calls = remote.recoverCalls
        assertEquals(AccountRecoveryResult.Rejected, repository.recover(context, "person", "bad", "a new synthetic password"))
        assertEquals(AccountRecoveryResult.InvalidPassword, repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "short"))
        assertEquals(calls, remote.recoverCalls)
    }

    @Test
    fun adminCodeRecoveryUsesTheAdminResetEndpointOnly() = runBlocking {
        val remote = FakeRemote(profile)
        val repository = repository(remote, FakeTokenStore())

        assertEquals(
            AccountRecoveryResult.Recovered,
            repository.recover(
                context, " Person ", "abcd-efgh-jkmn-pqrs", "a new synthetic password", RecoveryMethod.AdminCode,
            ),
        )
        assertEquals(1, remote.adminResetCalls)
        assertEquals(0, remote.recoverCalls)
        assertEquals("person", remote.recoverUsername)
        assertEquals("ABCDEFGHJKMNPQRS", remote.recoverCode)

        remote.recoverError = AuthBadRequestException("RECOVERY_FAILED")
        assertEquals(
            AccountRecoveryResult.Rejected,
            repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "a new synthetic password", RecoveryMethod.AdminCode),
        )
        val calls = remote.adminResetCalls
        assertEquals(
            AccountRecoveryResult.InvalidPassword,
            repository.recover(context, "person", "ABCDEFGHJKMNPQRS", "short", RecoveryMethod.AdminCode),
        )
        assertEquals(calls, remote.adminResetCalls)
    }

    @Test
    fun regenerateRecoveryCodesMapsWrongPasswordWithoutClearingSession() = runBlocking {
        val remote = FakeRemote(profile)
        val store = FakeTokenStore()
        val repository = repository(remote, store)
        assertTrue(repository.login(context, "person", "synthetic password") is AuthSessionState.SignedIn)

        remote.regenerateError = AuthForbiddenException()
        assertEquals(RecoveryCodesResult.WrongPassword, repository.regenerateRecoveryCodes(context, profile.id, "wrong"))
        assertEquals(profile.id, store.activeUserId(context.instanceId, context.baseUrl, DEVICE_ID))

        remote.regenerateError = null
        val result = repository.regenerateRecoveryCodes(context, profile.id, "synthetic password")
        assertTrue(result is RecoveryCodesResult.Issued && result.codes.size == 10)
    }

    private class FakeRemote(var profile: AuthenticatedProfile) : AuthRemote {
        var loginUsername: String? = null
        var profileCalls = 0
        var refreshCalls = 0
        var profileError: Exception? = null
        var refreshError: Exception? = null
        var logoutError: Exception? = null
        var registerDeviceError: Exception? = null
        var logoutCalls = 0
        var stepUpError: Exception? = null
        var adminAccessError: Exception? = null
        var changeUsernameError: Exception? = null
        var registerCodes: List<String> = emptyList()
        var recoverError: Exception? = null
        var recoverUsername: String? = null
        var recoverCode: String? = null
        var recoverCalls = 0
        var adminResetCalls = 0
        var regenerateError: Exception? = null
        var changedUsername: String? = null
        var changeUsernameCalls = 0
        var adminAccessInstanceId: String? = null
        var adminAccessRole: String? = null
        var stepUpPrincipalId: String? = null
        var adminAccessToken: String? = null
        var loginStarted: CountDownLatch? = null
        var claimResponses = ArrayDeque<Any?>()
        var claimCalls = 0
        var approveError: Exception? = null
        var approvedCode: String? = null
        var loginRelease: CountDownLatch? = null
        val cancelledContexts = CopyOnWriteArrayList<AuthServerContext>()
        val registeredDevices = CopyOnWriteArrayList<DeviceRegistrationRequest>()
        private var pairIndex = 0

        override fun login(context: AuthServerContext, username: String, password: String): AuthTokenPair {
            loginUsername = username
            loginStarted?.countDown()
            loginRelease?.await(5, TimeUnit.SECONDS)
            pairIndex++
            return AuthTokenPair("access-$pairIndex".padEnd(43, 'a'), "refresh-$pairIndex".padEnd(43, 'b'), 900)
        }

        override fun currentUser(context: AuthServerContext, accessToken: String): AuthenticatedProfile {
            profileCalls++
            profileError?.let { throw it }
            return profile
        }

        override fun currentUser(operation: AuthRemoteOperation, accessToken: String): AuthenticatedProfile {
            profileCalls++
            profileError?.let { throw it }
            return profile
        }

        override fun refresh(context: AuthServerContext, refreshToken: String): AuthTokenPair {
            refreshCalls++
            refreshError?.let { throw it }
            return AuthTokenPair("rotated-access".padEnd(43, 'c'), "rotated-refresh".padEnd(43, 'd'), 900)
        }

        override fun logout(context: AuthServerContext, accessToken: String) {
            logoutCalls++
            logoutError?.let { throw it }
        }

        override fun registerDevice(
            operation: AuthRemoteOperation,
            accessToken: String,
            request: DeviceRegistrationRequest,
        ): RegisteredDevice {
            registerDeviceError?.let { throw it }
            registeredDevices.add(request)
            return RegisteredDevice(request.deviceId, "active")
        }

        override fun register(
            operation: AuthRemoteOperation,
            username: String,
            password: String,
            displayName: String,
            inviteCode: String,
        ): List<String> = registerCodes

        override fun recover(
            operation: AuthRemoteOperation,
            username: String,
            recoveryCode: String,
            newPassword: String,
        ) {
            recoverCalls++
            recoverError?.let { throw it }
            recoverUsername = username
            recoverCode = recoveryCode
        }

        override fun resetWithAdminCode(
            operation: AuthRemoteOperation,
            username: String,
            code: String,
            newPassword: String,
        ) {
            adminResetCalls++
            recoverError?.let { throw it }
            recoverUsername = username
            recoverCode = code
        }

        override fun regenerateRecoveryCodes(
            operation: AuthRemoteOperation,
            accessToken: String,
            currentPassword: String,
        ): List<String> {
            regenerateError?.let { throw it }
            return List(10) { "ABCD-EFGH-JKMN-PQR$it" }
        }

        override fun changeUsername(
            operation: AuthRemoteOperation,
            accessToken: String,
            username: String,
            currentPassword: String,
        ): AuthenticatedProfile {
            changeUsernameCalls++
            changeUsernameError?.let { throw it }
            changedUsername = username
            profile = profile.copy(username = username, usernameConfirmed = true)
            return profile
        }

        override fun stepUpAdmin(
            operation: AuthRemoteOperation,
            accessToken: String,
            password: String,
            mfaCode: String,
        ): AdminElevationToken {
            stepUpError?.let { throw it }
            stepUpPrincipalId = profile.id
            return AdminElevationToken("elevation-token".padEnd(43, 'e'), 1_200_000L)
        }

        override fun adminAccess(
            operation: AuthRemoteOperation,
            elevationToken: String,
        ): AdminAccessInfo {
            adminAccessError?.let { throw it }
            adminAccessToken = elevationToken
            return AdminAccessInfo(
                adminAccessInstanceId ?: operation.context.instanceId,
                adminAccessRole ?: profile.role,
                listOf("console.login"),
            )
        }

        override fun startDeviceLink(operation: AuthRemoteOperation, deviceName: String): DeviceLinkStart =
            DeviceLinkStart("ABCD-EFGH-JKMN-PQRS", CLAIM_TOKEN, 1_180_000L, 2)

        override fun claimDeviceLink(operation: AuthRemoteOperation, claimToken: String): AuthTokenPair? {
            claimCalls++
            return when (val next = claimResponses.removeFirst()) {
                is Exception -> throw next
                is AuthTokenPair -> next
                else -> null
            }
        }

        override fun approveDeviceLink(operation: AuthRemoteOperation, accessToken: String, code: String): String? {
            approveError?.let { throw it }
            approvedCode = code
            return "Synthetic Tablet"
        }

        override fun cancel(context: AuthServerContext) {
            cancelledContexts.add(context)
            loginRelease?.countDown()
        }
    }

    private class FakeTokenStore : AuthTokenStore {
        private val sessions = mutableMapOf<AuthScope, StoredAuthSession>()
        private val active = mutableMapOf<Triple<String, String, String>, String>()
        var clearError: Exception? = null
        var activeLookupError: Exception? = null

        fun contains(scope: AuthScope): Boolean = sessions.containsKey(scope)

        override fun activeUserId(instanceId: String, canonicalBaseUrl: String, deviceId: String): String? {
            activeLookupError?.let { throw it }
            return active[Triple(instanceId, canonicalBaseUrl, deviceId)]
        }

        override fun read(scope: AuthScope): StoredAuthSession? = sessions[scope]

        override fun save(scope: AuthScope, session: StoredAuthSession) {
            sessions[scope] = session
        }

        override fun activate(scope: AuthScope) {
            active[Triple(scope.instanceId, scope.canonicalBaseUrl, scope.deviceId)] = scope.userId
        }

        override fun clear(scope: AuthScope) {
            clearError?.let { throw it }
            sessions.remove(scope)
        }

        override fun clearActive(instanceId: String, canonicalBaseUrl: String, deviceId: String) {
            active.remove(Triple(instanceId, canonicalBaseUrl, deviceId))
        }
    }

    private companion object {
        const val CLAIM_TOKEN = "ClaimTokenClaimTokenClaimTokenClaimToken123"
        const val DEVICE_ID = "a72ccf79-3f0f-457c-8a9a-19a5093d74b3"
    }
}
