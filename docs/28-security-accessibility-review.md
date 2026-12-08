# Orbit v0.4 Security and Accessibility Review

Date: 2026-11-29  
Scope: `SEC-REVIEW-01`, `A11Y-01`  
Data policy: this review contains no token, password, QR payload, VAPID private
key, personal data, or precise coordinate.

## SEC-REVIEW-01

| Area | Result | Evidence |
|---|---|---|
| Authentication and session binding | PASS (software) | Go auth, refresh-reuse, device/session/Instance tests; every protected read rechecks the current principal. |
| Invitation replay/race/revoke/expiry | PASS | `backend/internal/storage/postgres/invitation_repository_integration_test.go`; disposable PostGIS run passed one-use, replay, expiry, revoke, cross-Instance and concurrent-consumer cases. |
| Capability, MFA, CSRF and Origin | PASS (software) | Invitation Console cookie fallback, `can_invite_users`, admin MFA/Origin/CSRF paths, and `AdminUsersPage.test.tsx`/HTTP negative tests. |
| Push confidentiality and cleanup | PASS (software) / `BLOCKED_EXTERNAL_PROVIDER` | Payload is exactly `{"notification_id":"<uuid>"}`; queue stores identifiers/timing only; 404/410 cleanup, retry/expiry/dedup and Android refetch+ACK are tested. No live UnifiedPush credential or delivery is claimed. |
| Map URL SSRF and attribution | PASS (software) / `BLOCKED_EXTERNAL_OPERATIONS` | `AdminMapPage.test.tsx` rejects HTTP, userinfo, query and fragment URLs; preview has synthetic `[0,0]`, no markers/coordinates/Place, and attribution. |
| CORS, headers, metrics and logs | PASS (disposable checks) | `scripts/test-caddy-security.sh`, `scripts/test-prometheus-config.sh` and `scripts/test-prometheus-runtime.sh`; runtime uses unpublished ports and bounded local logs. |
| Configuration provenance | PASS (software) | `backend/internal/config/config_test.go` proves Console origin, map style, registration, retention and geofence settings are not read from environment; `server_settings` supplies them. Database/Redis URLs, MFA key, bootstrap token and VAPID private key remain environment inputs. |
| Admin privacy boundary | PASS | Console admin API/page tests assert no coordinates, Place, email or QR payload leakage; admin has no precise-location capability. |
| Production operations | BLOCKED_EXTERNAL_OPERATIONS | Production backup mount, off-site storage, key custody, Alertmanager/delivery and off-host collection are unavailable. |

The automated review is not an independent human penetration test and does not
claim production capacity or production monitoring.

## A11Y-01

| Surface | Result | Evidence / limitation |
|---|---|---|
| Android semantics and focus | PASS (static + API37 AVD) | `contentDescription`, selected/error semantics and 48–60dp touch targets are covered by Android source/tests; the API37 `emulator-5556` suite completed with the explicit Google Maps tile opt-in skip. |
| Android registration/error states | PASS (API37 AVD) | `AuthLoginPageTest#inviteRegistrationSubmitsPrivateCodeAndDisplayName` and explicit denied/conflict/error UI states. |
| Console keyboard/focus/privacy | PASS (automated) | Console tests cover navigation/focus/privacy-sensitive rendering and the admin pages use visible focus styles and semantic controls. |
| TalkBack service activation | PASS (API37 AVD service only) | On only `emulator-5556` (`SDK=37`), `dumpsys accessibility` reported `touchExplorationEnabled=true`, `serviceHandlesDoubleTap=true`, and the bound TalkBack service with spoken/haptic/audible feedback. |
| Orbit app TalkBack semantics | `BLOCKED_AVD_SYSTEM` | TalkBack permission flow repeatedly opened `PermissionRequestActivity`/`GrantPermissionsActivity`; the AVD showed `Pixel Launcher isn't responding`, later `Application Not Responding: dev.destinsoul.orbit` / `Orbit isn't responding`, `ANR in com.google.android.marvin.talkback ... PermissionRequestActivity`, and `ERROR: null root node returned by UiTestAutomationBridge`. The UI dump contained system `Close app`/`Wait` controls rather than Orbit nodes. No manual app interaction PASS is claimed. |
| Live Web contrast/screen-reader audit | BLOCKED | Chrome remote debugging failed with `Could not find DevToolsActivePort`; no Lighthouse or live screen-reader PASS is claimed. |

The remaining manual checks require a functioning accessibility runtime and
browser session; they are not replaced by color-only or source-level
assertions. The API37 AVD connected suite and automated semantics tests remain
valid software evidence, but are not a manual TalkBack or live screen-reader
acceptance.
