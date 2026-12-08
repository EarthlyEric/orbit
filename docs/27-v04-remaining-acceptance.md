# Orbit v0.4 Remaining Acceptance Evidence

Date: 2026-11-29  
Scope: OPS-01, OPS-02, M3-ACCEPT, INVITE-01..04, PUSH-01, MAP-01,
PERF-01, SEC-REVIEW-01, A11Y-01.

This report records software evidence and boundaries. A software PASS is not a
production, OEM, physical-device, live-provider, or off-site-operations claim.
No token, password, QR payload, VAPID private key, personal data, or precise
coordinate is recorded here.

## Evidence matrix

| ID | Current status | Evidence / boundary |
|---|---|---|
| INVITE-01 | PASS (backend software) | Migration 015, hash-only code storage, Instance binding and `FOR UPDATE` atomic consumption. `backend/internal/storage/postgres/invitation_repository_integration_test.go` covers valid one-use, replay, expiry, revoke, cross-Instance and concurrent race. Disposable Compose final-2 exited 0. |
| INVITE-02 | PASS (backend/Console software) | Capability `admin.invitations.manage`, `can_invite_users` default-off, audit mutation, bearer and Console MFA/Origin/CSRF paths. `AdminUsersPage.test.tsx` covers CSRF grant; Compose HTTP/PostGIS tests passed. |
| INVITE-03 | PASS (software/AVD) / `BLOCKED_EXTERNAL_LIVE_SERVER` | `ServerInviteQrTest`, transient code handling, Instance verification and Android registration UI are implemented. API37 `AuthLoginPageTest#inviteRegistrationSubmitsPrivateCodeAndDisplayName` passed on `emulator-5556`; the test uses a synthetic code and fake remote, so real Android-to-server/production registration is not claimed. |
| INVITE-04 | PASS (software/contracts) / `BLOCKED_EXTERNAL_LIVE_SERVER` | OpenAPI/docs, registration-mode service tests, Console create/list/revoke and capability controls are implemented and covered by Compose/Console tests. A real external Android-to-server registration session is not claimed. |
| PUSH-01 | PASS (software) / `BLOCKED_EXTERNAL_PROVIDER` | Opaque payload, subscription isolation, queue dedup/retry/expiry, endpoint cleanup, Android status/refetch/ACK and ACK endpoint have software and disposable integration tests. No real UnifiedPush distributor credential or live delivery is available; FCM/MQTT fallback is not used. |
| MAP-01 | PASS (software) / `BLOCKED_EXTERNAL_OPERATIONS` | MapLibre 6.20.0 preview validates credential-free HTTPS style URLs, has no markers/coordinates/Place data, and shows attribution. No tile assets are bundled; operator endpoint/license is unavailable. |
| PERF-01 | PASS (synthetic + disposable PostGIS) | Corrected Compose profile (n=400, 1,000 operations/sample) measured REST `0.739366/2.256876/5.928774 ms`, location `0.480157/0.853645/0.994868 ms`, notification `0.469677/0.688601/1.568401 ms`, invitations `1.69571/2.933472/4.729343 ms`, WS fan-out 128 `9.340929/17.041968/45.377764 ms`, and temporary 5,000-row PostGIS `0.365578/0.485907/0.517323 ms` (p50/p95/p99). `perf-1 exited with code 0`; cleanup exits are not benchmark failures. |
| SEC-REVIEW-01 | PASS (automated software review) | `backend/internal/storage/postgres/invitation_repository_integration_test.go`, auth/HTTP negative tests, push/notification tests, `AdminInvitationsPage.test.tsx`, `AdminMapPage.test.tsx`, `AdminUsersPage.test.tsx`, `scripts/test-caddy-security.sh` and `scripts/test-prometheus-runtime.sh` cover auth/session/Instance scope, IDOR, replay/race/revoke, capability/MFA/CSRF/Origin, opaque push, MapLibre SSRF policy, CORS, rate limits and privacy-safe logs. Admin tests assert no coordinates/Place. Independent human review and production monitoring are not claimed. |
| A11Y-01 | **BLOCKED** / `BLOCKED_AVD_SYSTEM` + live Web review unavailable | Full API37 `emulator-5556` connected suite completed 95 tests with one explicit Google Maps opt-in skip and zero failures; Android `AuthLoginPageTest`, `ServerProfilesPageTest`, `SafetyPageTest`, location/Places/History semantics and Console keyboard/focus/privacy tests exist. TalkBack was enabled and verified by `dumpsys accessibility`, but TalkBack's permission flow and system ANR dialogs (`Pixel Launcher isn't responding`, later `Orbit isn't responding`) caused `UiTestAutomationBridge` to return `ERROR: null root node returned by UiTestAutomationBridge`; no Orbit app-window TalkBack semantics dump was obtained. Chrome DevTools failed with `Could not find DevToolsActivePort`. |
| OPS-01 | IN_PROGRESS / `BLOCKED_EXTERNAL_OPERATIONS` | Caddy security and backup software/loopback drills exist. Production mount, off-site storage, key custody, MFA-row restore and production freshness are not verified. |
| OPS-02 | IN_PROGRESS / `BLOCKED_EXTERNAL_OPERATIONS` | `scripts/test-caddy-security.sh`, `scripts/test-prometheus-config.sh` and the corrected runtime script pass with private ports, bounded local logs and Prometheus `up{job="orbit-api"}=1`. The runtime script seeds only disposable syntactically valid UnifiedPush DB settings and an ephemeral private key; it does not test live delivery. Alertmanager/delivery, backup freshness and off-host collection are not configured. |
| M3-ACCEPT | BLOCKED_EXTERNAL_OPERATIONS | Admin no-location/Place boundary and software pages pass; production backup/monitoring/off-host/key-custody gates remain unavailable. |

## A11Y-01 manual checkpoint (2026-11-29)

The permitted API37 AVD was explicitly verified before the manual attempt:

```text
adb disconnect emulator-5554
adb devices -l                         # only emulator-5556
adb -s emulator-5556 shell getprop ro.build.version.sdk  # SDK=37
adb -s emulator-5556 shell settings put secure enabled_accessibility_services com.google.android.marvin.talkback/com.google.android.marvin.talkback.TalkBackService
adb -s emulator-5556 shell settings put secure accessibility_enabled 1
```

`dumpsys accessibility` reported `touchExplorationEnabled=true`,
`serviceHandlesDoubleTap=true`, and a bound TalkBack service with spoken,
haptic and audible feedback. This proves service activation on the AVD only.
For visual review, test-only synthetic authenticated sessions also captured
`orbit-signed-in-menu.png`, `orbit-location-home.png`,
`orbit-guidance-consent.png`, `orbit-friends.png`, `orbit-places.png`,
`orbit-safety.png`, `orbit-history.png` and `orbit-admin.png` under the
approved temporary directory
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens`. These
images are fake-session UI captures only; they are not real account or server
evidence and are not committed as fixtures.
It does not prove Orbit app semantics: after installing and launching only on
`emulator-5556`, UI Automator captured a system `Pixel Launcher isn't
responding` dialog and focused `Close app`/`Wait` controls. Repeated TalkBack
`PermissionRequestActivity` and Android `GrantPermissionsActivity` entries,
`ANR in com.google.android.marvin.talkback ... PermissionRequestActivity`,
`Input dispatching timed out`, and `ERROR: null root node returned by
UiTestAutomationBridge` prevented a clean Orbit-window dump. A reversible
cleanup attempt disabled the TalkBack setup, pre-granted the app's test
runtime permissions and relaunched only on `emulator-5556`; the AVD then showed
`Application Not Responding: dev.destinsoul.orbit` / `Orbit isn't responding`.
Therefore TalkBack app interaction is `BLOCKED_AVD_SYSTEM`; no physical/OEM-
device claim is made.

## Android UI/UX redesign checkpoint (2026-11-29)

The Android feature surfaces now use the fixed Catppuccin Mocha Material 3
scheme with an explicit token-backed root `Surface`. Friends/location sharing,
Places/geofence controls, Safety notifications/SOS, History and the Admin
dashboard use safe-drawing insets, grouped tonal cards and concise copy.
Existing consent, sharing scopes, retention, MFA/elevation, no-location and
explicit-action semantics were preserved; no API or repository behavior was
changed.

The following test-only synthetic authenticated screenshot captures were
refreshed after the redesign and visually checked:

```text
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-signed-in-menu.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-location-home.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-guidance-consent.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-friends.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-places.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-safety.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-history.png
C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens\orbit-admin.png
```

Targeted API37 AVD screenshot tests for Friends, Places, Safety, History,
Admin and location consent each completed `1/1` with `BUILD SUCCESSFUL`.
These are synthetic UI review artifacts, not real account/server evidence and
do not close the TalkBack checkpoint.

## Configuration provenance

`backend/internal/config/config_test.go` verifies that Console origin, map style,
registration mode/invitation code, retention and geofence values supplied through
environment variables are ignored. The API reads those ordinary settings from
PostgreSQL `server_settings`; only deployment/secrets inputs remain in the
environment: database/Redis URLs, MFA encryption key, bootstrap token and
UnifiedPush VAPID private key.

## Commands and non-claims

Latest Windows Go checks after the PERF harness fix:

```text
C:\Program Files\Go\bin\go.exe test ./... -count=1  # exit 0
C:\Program Files\Go\bin\go.exe vet ./...            # exit 0
C:\Program Files\Go\bin\go build ./...              # exit 0
```

Root web checks after MAP-01:

```text
npm test -- --run   # PASS, 13 files / 69 tests
npm run lint        # PASS
npm run build       # PASS, Vite 42 modules
npm run contract-check
```

`contract-check` validates OpenAPI and all custom assertions but retains 44
pre-existing Redocly warnings (operation IDs/tag descriptions, WebSocket 101
response documentation and admin settings 2xx documentation). It is not a
zero-warning result.

Android API37 AVD evidence:

```text
adb disconnect emulator-5554
adb -s emulator-5556 shell getprop ro.build.version.sdk  # SDK=37
:app:connectedDebugAndroidTest --no-daemon --stacktrace
# 95 tests, 1 explicit Google Maps tiles opt-in skip, 0 failures,
# BUILD SUCCESSFUL in 26m 21s
```

The targeted Android registration test
`AuthLoginPageTest#inviteRegistrationSubmitsPrivateCodeAndDisplayName` also
completed 1/1 with `BUILD SUCCESSFUL in 1m 5s`. These tests use synthetic data
and an AVD only; they do not prove a physical device, OEM, battery, or
production-server acceptance.

Android static evidence after the final API-level resource split:

```text
:app:compileDebugKotlin :app:testDebugUnitTest
:app:compileDebugAndroidTestKotlin :app:lintDebug --no-daemon --stacktrace
# BUILD SUCCESSFUL in 44s; 43 actionable tasks
```

The disposable full Compose suite is independently recorded in
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-compose-final-2.log`
with exit 0. The final disposable observability chain also exits 0 after
seeding ephemeral test-only UnifiedPush settings; the latest output is
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-ops-security-final-3.log`.
It is not live-provider delivery evidence. Android connected evidence must be taken only from a fresh run
that lists only `emulator-5556` and reports exit 0; AVD evidence is not OEM,
hardware battery, physical-device, or production evidence.
The first fresh 95-test run including the new Android registration test reached
88/95 with zero reported failures but hit its 1,500-second shell timeout
(exit 143), so it is not a full-suite PASS. A longer API37-only rerun recorded
separately in
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-android-connected-final-3.log`
did not execute tests because the stale timed-out Gradle process held a
generated logcat file (exit 1). That stale process was stopped and a clean
API37-only rerun is now recorded in
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-android-connected-final-4.log`;
it ran only on `emulator-5556` (`SDK=37`) and reached test 63/95 before
`freshLoginStorageReadFailureBlocksRestoreAndShowsError` failed and
instrumentation crashed (exit 1). A quoted targeted rerun of that test passed
in 41s, so the full suite remains unconfirmed. A fresh full rerun recorded in
`C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-android-connected-final-5.log`
completed a clean run with only `emulator-5556` (`SDK=37`): 95/95 tests,
one explicit Google Maps tiles opt-in skip, zero failures and
`BUILD SUCCESSFUL in 26m 21s`. The recurring 5554 emulator-console warning
was tooling noise; 5554 was absent from the pre-run device list. This remains
API37 AVD/synthetic evidence only and is not physical, OEM, battery or
production evidence.

## Public HTTPS smoke boundary

On 2026-11-29, read-only requests to
`https://orbit.destinysoul.xyz/.well-known/orbit` and
`https://orbit.destinysoul.xyz/health/live` returned HTTP 200. No credential,
token, account data or response payload was recorded. An unauthenticated
`GET https://orbit.destinysoul.xyz/api/v1/me` returned 401, and an unauthenticated
WebSocket upgrade probe to `/api/v1/ws` returned 400 (the endpoint is reachable
but no authenticated ticket/first frame was supplied). Authentication and
authenticated WebSocket acceptance remain limited to the previously recorded
synthetic account smoke; this read-only check does not claim live push delivery
or production operations.
