# Goal Progress — 執行與驗收紀錄

> 只記錄實際執行結果；SKIP、工具缺失與未執行不等於 PASS。

## 2026-12-08 ACCOUNT-06 QR 裝置連結登入 checkpoint

- **PASS — Go（WSL 臨時 `postgis/postgis:17-3.5`，`127.0.0.1:55432`）：** `go test -count=1 -p 1 -v ./...`
  exit 0，259 PASS／0 FAIL／1 SKIP（Redis broker：未提供 Redis URL）；`go vet ./...`、`go build ./...`、
  `gofmt -l` 無輸出。新增 `TestDeviceLinkIntegration`（pending→approve→claim、重複核准／領取、核准端登出、
  `auth_revision` 變更、停權、過期、cooldown、retention、DB 不含明文、audit）、`TestDeviceLinkOutstandingCapIntegration`、
  `TestMigration023RollbackIntegration`（連結建立的 session 在 rollback 後仍有效）、`TestDeviceLinkHTTPPostgresIntegration`
  （201/202/200/400 `DEVICE_LINK_FAILED`/401/403 cooldown、`no-store`、log 不含代碼／claim token／token／裝置名稱／帳號名稱）與
  auth 單元測試（秘密分離、limiter、cooldown、上限）；`TestInstanceMigrationPersistenceIntegration` 補 023 rollback 斷言。
- **PASS — 契約／Console：** `npm run contract-check` exit 0（OpenAPI valid，44 warnings 皆為既有）；`npm run lint`、
  `npm run build` exit 0；`npm test` Console 14 files／89 tests（稽核頁新 action 標籤）。
- **PASS — Android：** `testDebugUnitTest` 150/150、`lintDebug` 0 errors（新增僅 1 個與既有 `orbit://` host 同類的
  `IntentFilterUniqueDataAttributes` warning）、`compileDebugAndroidTestKotlin` exit 0；`Orbit(AVD) - 17`（emulator-5556）
  `AuthLoginPageTest` 13/13 PASS。emulator-5554（API 30）上同一測試在 `migratedAccountMustConfirmUsernameBeforeEnteringTheApp`
  卡住超過 10 分鐘未回報結果（console 無法啟動），已中止，不計入。
- **未驗收：** 無新增 Compose UI 測試覆蓋 QR 頁／核准頁；兩台實機（或兩個模擬器）實際配對與系統相機掃描
  `orbit://device-link` 未人工走過。

## 2026-12-08 ACCOUNT-05 重設後保護 checkpoint

- **PASS — Go（WSL 臨時 `postgis/postgis:17-3.5`，`127.0.0.1:55432`）：** `go test -count=1 -p 1 -v ./...`
  exit 0，205 PASS／0 FAIL／1 SKIP（Redis broker：未提供 Redis URL）；`go vet ./...`、`gofmt -l` 無輸出。
  首次全套有 2 個既有測試失敗，皆為行為變更所致、已修正測試而非放寬程式：
  `TestRecoveryCodesIntegration` 在復原後立即重新產生復原碼（現被 cooldown 擋下 → 改為先斷言
  403 cooldown、時間前進 24h 後再重新產生）；`TestInstanceMigrationPersistenceIntegration` 的
  rollback 鏈假設 021 為最新（補上 022 rollback 斷言）。新增 `TestRecoveryProtectionsAfterRecoveryCodeIntegration`、
  `TestResumePausedGrantIntegration`、`TestMigration022RollbackIntegration`、
  `TestRecoveryProtectionsHTTPPostgresIntegration`（401 `SESSION_REVOKED` 形狀、403
  `ACCOUNT_RECOVERY_COOLDOWN`＋`Retry-After`、resume 授權、log 不含碼／密碼／token／帳號名稱）、
  `recoveryguard` 單元測試；ACCOUNT-03／04 整合測試加上 `SESSION_REVOKED`、paused 通知與 `recovered_at` 斷言。
- **PASS — 契約／Console：** `npm run contract-check` exit 0（OpenAPI valid，44 warnings 皆為既有）；
  `npm run lint` exit 0；`npm test` Console 14 files／89 tests。
- **PASS — Android：** `testDebugUnitTest` 145/145、`lintDebug` 0 errors（變更檔無新 warning）、
  `assembleDebugAndroidTest` exit 0。首次 `SocialRepositoryTest.resumingAPausedGrantRestoresTheOwnersScopes`
  失敗（暫停的 grant 改走 resume endpoint，不再送 PUT），已依新行為改寫。
- **未驗收：** 未在 emulator 跑 connected test 或實機走過「重設 → 舊裝置看到提示 → 好友一鍵停止／恢復」；
  UnifiedPush 實際送達未測（只驗證 push queue 列）；Console admin session 被撤銷仍為一般 401。

## 2026-12-08 ACCOUNT-04 Owner 主機 CLI checkpoint

- **PASS — Go（WSL 臨時 `postgis/postgis:17-3.5`，`127.0.0.1:55432`）：** pinned Go
  `go test -count=1 -p 1 -v ./...` exit 0，199 PASS／0 FAIL／1 SKIP（Redis broker：未提供 Redis URL）。
  第一次只跑新測試時 `TestOwnerHostRecoveryResetsPasswordAndMFAAndRevokesSessionsIntegration`
  FAIL（`admin_audit_events_action_check`）：migration 021 檔案已建立但未登錄到 `store.go`
  的 `migrationFiles`；登錄後通過。新增該整合測試（非 Owner／不存在帳號拒絕、舊 access/refresh／
  Console session／舊密碼失效、舊驗證器失效新驗證器可用、stale `auth_revision` 拒絕、audit
  reason 不含密碼與 username）、migration 021 rollback 斷言、`orbitctl` 參數／非 TTY 測試。
  `go vet ./...`、`gofmt -l` 無輸出。
- **PASS — 契約／Console：** `npm run contract-check` exit 0（OpenAPI valid，44 warnings 皆為既有）；
  `npm run lint`、`npm run build` exit 0；Console vitest 14 files／89 tests。
- **PASS — Android：** `testDebugUnitTest` 138/138、`lintDebug` exit 0（需在 PowerShell 設
  `ANDROID_HOME`；Git Bash sandbox 下 Gradle 因 loopback socket 被擋而失敗，非測試失敗）。
- **未驗收：** 未在 Docker pseudo-TTY 實際互動執行兩個指令（只測儲存層交易與 CLI 參數閘門）；
  `recovered_at`／cooldown／通知屬 ACCOUNT-05。

## 2026-12-08 ACCOUNT-03 管理員一次性重設碼 checkpoint

- **PASS — Go（WSL 臨時 `postgis/postgis:17-3.5`，`127.0.0.1:55432`）：** pinned Go
  `go test -count=1 -p 1 ./...` 首次全套 `internal/auth` FAIL：
  `TestRoleCapabilityMatrixAndPrivateLocationDenial` 的預期清單未含新 capability
  `admin.users.password_reset`；補進 Owner/Admin 預期後重跑 `./internal/auth ./internal/transport/http`
  ok，其他 package（含 `internal/storage/postgres` 45s）首次即 ok。新增
  `TestAdminPasswordResetCodesIntegration`、`TestMigration020RollbackRevokesPausedGrantsIntegration`、
  `TestAdminPasswordResetHTTPPostgresIntegration` 與 auth 單元測試（先驗碼再雜湊、共用 limiter）。
  `go vet ./...` ok；`gofmt -l` 首次列出 1 個測試檔，`gofmt -w` 後無輸出。
- **PASS — 契約／Console：** `npm run contract-check` exit 0（OpenAPI valid，44 warnings 皆為既有，新路徑無 warning）；
  `npm run lint`、`npm run build` exit 0；`npm test` Console 14 files／89 tests。
- **PASS — Android：** `testDebugUnitTest` 138/138、`lintDebug`（0 errors；新檔無 warning）、
  `assembleDebugAndroidTest` exit 0。首次執行 `AdminAuditReaderTest` 因新測試 `runBlocking` 未宣告
  `: Unit` 被 JUnit 判為非 void 而失敗，修正後通過。
- **未驗收：** 未在 emulator 跑 connected test 或手動走過 QR 掃描；分享者通知、cooldown（ACCOUNT-05）。

## 2026-12-08 ACCOUNT-01 確認畫面 + ACCOUNT-02 復原碼 checkpoint

- **PASS — ACCOUNT-01 確認畫面（Android）：** `username_confirmed=false` 的帳號登入／restore 後先顯示
  「確認你的帳號名稱」（`PUT /me/username`，需目前密碼），完成前不開地圖、不註冊推播。
  Console 不顯示（docs/13）。
- **PASS — Go（WSL 臨時 `postgis/postgis:17-3.5`，`127.0.0.1:55432`）：** pinned Go
  `go test -count=1 -p 1 -v ./...` 236 PASS／0 FAIL／1 SKIP
  （`TestRedisBrokerIsInstanceScopedAndCarriesOnlyOutboxMetadataIntegration`：未提供 Redis URL）。
  `go vet ./...`、`go build ./...`、`gofmt -l` 無輸出。首次全套曾因
  `TestMigration018BackfillsLegacyEmailAccountsIntegration` 假設 018 為最新版而失敗（019 存在後
  `Migrate(down)` 先回退 019）；改為先 `migrateTo(18)` 後重跑通過，失敗未隱去。
- **PASS — 契約／Console：** `npm run contract-check` exit 0（OpenAPI valid，新增
  `/auth/recover`、`/me/recovery-codes` 無 warning）；`npm run lint` exit 0；Console vitest 14 files／86 tests。
- **PASS — Android：** `testDebugUnitTest` 127/127、`lintDebug`、`assembleDebugAndroidTest` exit 0；
  emulator-5554 `AuthLoginPageTest`＋`HttpAuthRemoteProtocolTest` 21/21（含註冊後強制保存、
  忘記密碼、重新產生、遷移帳號確認）。第一次執行 `signedInUserCanRegenerateRecoveryCodesWithPassword`
  因測試未捲動到「繼續」按鈕而逾時，補 `performScrollTo()` 後通過。
- **PASS — Android 完整 connected suite：** emulator-5554 `connectedDebugAndroidTest` exit 0，103 cases／0 failures／1 skipped（既有 opt-in 測試）。
- **未驗收：** 實體裝置、production 部署；Owner 首次安裝復原碼、cooldown／通知（ACCOUNT-05）。

## 2026-12-02 m00615 Android 全 App UI migration checkpoint

- **PASS — source migration:** Android pre-auth and authenticated pages now use
  the shared Orbit token primitives and five-tab shell. This includes
  `MainActivity.kt`/`BootstrapPage`, `feature/server/ServerProfilesPage.kt`,
  `feature/auth/AuthLoginPage.kt`, `feature/location/LocationHomePage.kt`,
  `feature/friends/FriendsPage.kt`, `feature/places/PlacesPage.kt`,
  `feature/notification/SafetyPage.kt`, `feature/history/HistoryPage.kt`,
  `feature/location/DeviceSettingsPage.kt`, `feature/admin/AdminAccessPage.kt`
  and `feature/about/AboutPage.kt`. Privacy, sharing-scope dependencies,
  instance isolation, MFA/capability checks, consent, revocation and existing
  test tags were preserved. `OrbitComponents.kt` now supports token-driven
  card shape and container/content colors for alert and map surfaces.
- **PASS — Android static checks:** with process-local
  `ANDROID_HOME=ANDROID_SDK_ROOT=C:\Users\EarthlyEric6\AppData\Local\Android\Sdk`,
  `:app:testDebugUnitTest :app:compileDebugKotlin
  :app:compileDebugAndroidTestKotlin :app:lintDebug` completed
  `BUILD SUCCESSFUL`; final `:app:assembleDebug :app:assembleDebugAndroidTest`
  also completed `BUILD SUCCESSFUL`. Root `npm test` passed 13 files/69 tests,
  `npm run lint`, `npm run build` and `npm run tokens:check` passed. The Vite
  build retains its existing >500 kB chunk warning.
- **PASS — final API37 instrumentation:** final APKs were installed on
  `emulator-5556` (SDK 37). Auth passed 10/10; the UI group passed 41/41;
  protocol/repository/component tests passed 45/45. Combined final evidence
  is **96/96 with no assertion failures**. The earlier instrumentation abort
  was an AVD `system_server` reboot and is excluded from the pass count.
- **PASS — screenshot evidence:** screenshot capture runs passed 25/25 and
  18/18, and the final map capture passed 2/2. Fresh final Compose PNGs are
  under
  `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-real-final-20261202`
  (server home/about/manager, login/signed-in menu, friends, places, safety,
  history, admin, three guidance states, and
  `orbit-map-background.png`, `orbit-map-first.png`,
  `orbit-map-details.png`). The map files were refreshed after the final APK
  install. `orbit-devices.png`, `orbit-location-home.png`,
  `orbit-history-clear-dialog.png` and `orbit-safety-sos-dialog.png` in that
  directory are older captures and are not claimed as final freshness
  evidence; no dedicated device screenshot hook exists.
- **Scope boundary:** data is synthetic and tests run on an API37 AVD only;
  no physical-device, production-server, live push delivery or TalkBack
  acceptance is claimed. `A11Y-01` remains `BLOCKED_AVD_SYSTEM`. Native
  `OutlinedTextField`, `AlertDialog` and `TextButton` remain only where the
  shared design system has no equivalent field/dialog primitive; feature
  sources have no residual raw Card/Button/Surface calls or numeric `.dp`
  layout literals.
- **Next backlog:** `OPS-01` (production operations/backup acceptance), not
  started by this UI goal.

## 2026-11-29 v0.4 remaining-goal evidence

This section supersedes neither the historical checkpoints below nor their
scope. It records the current implementation/evidence boundary for the active
goal:

- **PASS — 2026-12-01 shared design-token pipeline:** `design/mocha.tokens.json`
  v0.3.0 is schema-validated and generates complete Compose Material3 1.3.2
  colors/shapes/type, custom fixed/status/state roles, Console CSS variables,
  Android XML, and token-traceable local Google Maps style + resolution
  manifest. `npm test` passed 13 files / 69 tests; root lint and build exited 0.
  Android compile/unit/AndroidTest compile/lint completed `BUILD SUCCESSFUL`
  (43 tasks), and the targeted API37 `OrbitComponentsTest` completed 1/1 on
  `emulator-5556`. This is shared-component/software evidence, not a full
  app visual regression, physical-device, or TalkBack acceptance.
- **PASS — invitation backend transaction and disposable integration:** migration
  015 is hash-only and Instance-bound; `invitation_repository_integration_test.go`
  covers valid one-use, replay, expiry, revoke, cross-Instance and concurrent
  consumption. The corrected disposable Compose run in
  `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-compose-final-2.log`
  exited 0 (`tests-1 exited with code 0`, `PASS`) and included
  `TestRegistrationInvitationLifecycleIsAtomicAndInstanceBoundIntegration` and
  `TestRegistrationInvitationIsBoundToInstanceAndConcurrentConsumptionIsOneUseIntegration`.
- **PASS — invitation Console/Android software:** `AdminInvitationsPage` and its tests
  cover capability gating, metadata-only list, one-time opaque-code display,
  revoke and cookie CSRF; `AdminUsersPage` covers `can_invite_users` grant/revoke.
  Android QR parsing and registration wiring are implemented; API37 targeted
  `AuthLoginPageTest#inviteRegistrationSubmitsPrivateCodeAndDisplayName`
  passed on `emulator-5556`. A real Android-to-production-server registration
   acceptance is not claimed, so the boundary is
   **BLOCKED_EXTERNAL_LIVE_SERVER**.
- **PASS — MAP-01 software:** `AdminMapPage` uses MapLibre with a synthetic
  `[0,0]` center, no markers/location/Place data, strict credential-free HTTPS
  style URL validation and OSM attribution. Console tests and `maplibre-gl`
  6.20.0 audit pass. A live operator tile/style endpoint and license remain
  **BLOCKED_EXTERNAL_OPERATIONS**.
- **PASS — push software contract:** queue migration 016, `FOR UPDATE SKIP
  LOCKED`, dedup, bounded retry/expiry, opaque payload, Android refetch+ACK and
  404/410 cleanup are covered by Go/Compose tests. Real UnifiedPush distributor
  credentials and delivery remain **BLOCKED_EXTERNAL_PROVIDER**; no delivery
  PASS is claimed.
- **PASS — disposable PostGIS invitation/location/HTTP integration:** the
  corrected `orbit-compose-final-2.log` run exited 0 after restoring all five
  audit actions in migration 015. Negative constraint logs in that run belong
  to passing negative tests.
- **PASS — PERF-01:** local synthetic and disposable PostGIS harness exit 0
  produced batch p50/p95/p99 (n=400, 1,000 operations/sample):
  `rest_json` `0.739366/2.256876/5.928774 ms`,
  `location_latest` `0.480157/0.853645/0.994868 ms`,
  `notification_list` `0.469677/0.688601/1.568401 ms`,
  `invitation_create` `1.69571/2.933472/4.729343 ms`,
  `ws_fanout_128` `9.340929/17.041968/45.377764 ms`, and disposable
  PostGIS `postgis_latest_spatial_query`
  `0.365578/0.485907/0.517323 ms`. The query used a temporary synthetic
  5,000-row table and emitted no application data/coordinates. Evidence:
  `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-perf-final-2.log`,
  `perf-1 exited with code 0`; tests/testdb termination is Compose cleanup.
  Earlier local-only values remain historical below.
  The harness fix changed `ON COMMIT DROP` to `ON COMMIT PRESERVE ROWS`.
  Synthetic and disposable results are not production capacity claims.
- **Historical local-only PERF-01 detail:** local synthetic harness exit 0 produced
  `rest_json` p50/p95/p99 `0.524/1.516/1.7389 ms`,
  `location_latest` `0.5036/1.5177/1.5991 ms`,
  `notification_list` `0/1.5158/1.5786 ms`,
  `invitation_create` `0.5883/1.5742/2.0219 ms`, and
  `ws_fanout_128` `6.4154/9.5578/12.644 ms` (n=400, 1,000 operations/sample).
  The first Compose profile run exposed and fixed `ON COMMIT DROP` removing its
  temporary PostGIS table; the corrected disposable result is recorded above.
- **PASS — API37 AVD software evidence:** pre-run device list contained only
  `emulator-5556`, `adb -s emulator-5556 shell getprop ro.build.version.sdk`
  returned `37`, and
  `orbit-android-connected-pass.log` records the full `:app:connectedDebugAndroidTest`
  suite completing `94` tests with one explicit Google Maps tiles opt-in skip,
  zero failures and `BUILD SUCCESSFUL in 32m 45s`. The targeted invitation
  registration test also completed `1/1` with `BUILD SUCCESSFUL in 1m 5s`.
  This is API37 AVD/synthetic evidence only, not OEM, hardware battery,
  physical-device or production evidence.
- **IN_PROGRESS — OPS-01/02 and M3-ACCEPT:** Caddy and Prometheus config/rule
  checks passed. The corrected runtime script now creates a private temporary
  `ORBIT_BACKUP_DIR`, seeds only disposable syntactically valid UnifiedPush
  settings in PostgreSQL and an ephemeral private key, and the runtime chain
  passed the private `up{job="orbit-api"}=1` scrape with unpublished ports and
  bounded local logs. This is configuration/observability evidence, not live
  UnifiedPush delivery. Production mount/off-site storage, key custody,
  Alertmanager/delivery and off-host collection remain
  **BLOCKED_EXTERNAL_OPERATIONS**; live provider configuration is
  **BLOCKED_EXTERNAL_PROVIDER**.
- **BLOCKED — A11Y-01 (`BLOCKED_AVD_SYSTEM`):** Android semantics/touch-target and Console
  keyboard/static tests exist, and the API37 `emulator-5556` suite completed
  95/95 with one explicit Google Maps opt-in skip and zero failures. TalkBack
  was enabled on that AVD and `dumpsys accessibility` reported
  `touchExplorationEnabled=true`, `serviceHandlesDoubleTap=true`, and a bound
  spoken/haptic/audible TalkBack service. The manual Orbit-window check is
  `BLOCKED_AVD_SYSTEM`: TalkBack permission activities and a `Pixel Launcher
  isn't responding` dialog caused `ANR in com.google.android.marvin.talkback
  ... PermissionRequestActivity` and
  `ERROR: null root node returned by UiTestAutomationBridge`; a reversible
  cleanup/relaunch then showed `Application Not Responding:
  dev.destinsoul.orbit` / `Orbit isn't responding`. The dump contained
  system `Close app`/`Wait` controls, not Orbit semantics. Chrome remote
  debugging also failed with `Could not find DevToolsActivePort`, so no live Web
   screen-reader/contrast or Lighthouse PASS is claimed. This is not a physical,
   OEM or production-device claim.
   Separately, eight test-only synthetic authenticated UI screenshots were
   captured for visual review under
   `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-screens`; they do
   not contain real account/server evidence and do not close the TalkBack
   checkpoint.
- **PASS — current local toolchain checks:** after the perf harness fix,
  `C:\Program Files\Go\bin\go.exe test ./... -count=1`,
  `go vet ./...`, and `go build ./...` all exited 0. Root npm evidence is
  recorded below; `npm run contract-check` remains valid with 44 pre-existing
  Redocly warnings and must not be reported as warning-free.
- **PASS — final Android static checks:** after moving API 27/29 platform theme
  attributes into `values-v27`/`values-v29`, `:app:compileDebugKotlin`,
  `:app:testDebugUnitTest`, `:app:compileDebugAndroidTestKotlin` and
  `:app:lintDebug` completed `BUILD SUCCESSFUL` in 44s. No NewApi errors
  remained.
- **PASS — Android Material 3 UI/UX checkpoint:** after the final static
  verification, the fixed dark-only Mocha root `Surface`, safe-drawing page
  insets, grouped Friends/Places/Safety/History/Admin cards and concise
  privacy-preserving copy compiled and passed the six targeted API37
  screenshot tests (`1/1` each). Refreshed synthetic authenticated captures
  are in the approved temporary `orbit-screens` directory. These captures do
  not represent real accounts and do not close the TalkBack
  `BLOCKED_AVD_SYSTEM` boundary.
 - **PASS — final API37 AVD suite after registration test:** the first
  95-test run reached 88/95 with zero reported failures but hit the
  1,500-second shell timeout (exit 143), so it is not a full-suite PASS. A
  second attempt did not execute tests because a stale Gradle process held a
  generated logcat file (exit 1); that process was stopped. The clean
  API37-only `emulator-5556` rerun reached test 63/95 before
  `freshLoginStorageReadFailureBlocksRestoreAndShowsError` failed and
  instrumentation crashed (exit 1). A quoted targeted rerun of that test
  passed in 41s. The subsequent clean run in
  `orbit-android-connected-final-5.log` used only `emulator-5556` (`SDK=37`),
  completed 95/95 with one explicit Google Maps tiles opt-in skip and zero
  failures, and ended `BUILD SUCCESSFUL in 26m 21s`. This is API37
  AVD/synthetic evidence only, not OEM, physical-device, battery or
  production evidence. Reopen this checkpoint only when a functioning
  accessibility runtime is available.
- **PASS — configuration provenance:** `backend/internal/config/config_test.go`
  proves database-backed Console origin, map style, registration/invitation,
  retention and geofence settings are ignored when supplied through environment
  variables. Runtime Compose and backup/restore scripts now pass only deployment
  or secret inputs; ordinary values come from PostgreSQL `server_settings`.
- **PASS — public HTTPS boundary smoke:** `https://orbit.destinysoul.xyz/.well-known/orbit`
  and `/health/live` returned 200; unauthenticated `/api/v1/me` returned 401;
  an unauthenticated `/api/v1/ws` upgrade probe returned 400 because no
  authenticated ticket/first frame was supplied. No credential, token, payload
  or location data was recorded; this is not authenticated live WebSocket or
  push-provider acceptance.

## 歷史 Goal 狀態（截至 2026-11-27）

- Goal：Orbit v0.4 OPS-01 Console first-install Owner bootstrap software slice；M5 custom Places/notifications/SOS and PLACE-VIEW-01..03、M4 location history are complete；OPS-01 production operations and M3 operational acceptance remain open.
- 範圍：M0/M1/M2 軟體驗收與 RBAC-05 已完成（M2 實體裝置仍 BLOCKED）。ADMIN-02/03/04 APIs、Console/Android 摘要頁、自動測試與 2026-11-25 隔離 Owner/Admin live-local acceptance 均 PASS。M4 default-off history preferences、retention cap/cleanup、trip/route aggregation、per-read ownership/sharing checks、Android UI、OpenAPI/docs/negative tests 完成。M5 backend migration/routes/services、Google Maps SDK Place overlay、Places/Safety/Friends scopes、OpenAPI/WS/docs 與 Android remotes/UI 已實作；Google SDK compile/lint pass；API37 connected UI suite 87/87 PASS、opt-in Google Maps tile-runtime test 1/1 PASS after disclosure; physical-device acceptance remains unverified; Push provider remains `not_configured`.
- 狀態：**PASS（M5 軟體驗收；外部／實體驗收限制已記錄）**。Google Maps SDK correction 與明確資料流確認 gate 後，最新 `--rerun-tasks :app:compileDebugKotlin :app:testDebugUnitTest :app:compileDebugAndroidTestKotlin :app:lintDebug` **BUILD SUCCESSFUL in 1m10s**（43/43 tasks executed）；API37 connected suite 87/87 PASS；opt-in runtime test 收到 GoogleMap.setOnMapLoadedCallback（1/1，明確同意後使用合成 Marker）；這是 AVD 軟體證據，不代表實體裝置驗收。Root `npm test`（10 files/57 tests）、`npm run lint`、`npm run build`、`npm run contract-check` 均 exit0，OpenAPI valid with42 Redocly warnings；pinned Go 1.27.4 `go test ./... -count=1`、`go vet ./...`、`go build ./...` 均 exit0。完整隔離式 WSL PostGIS/Redis suite 已通過：`TestPlacePrivacyGeofenceHysteresisAndRecipientNotificationsIntegration` 與 `TestPlaceFreshnessSuppressesCurrentPlaceAndDisabledPlaceResetsMembershipIntegration` 均 PASS，tests container exit0；`docker compose down` 後 testdb exit137 是 `--abort-on-container-exit` 的預期清理。此輪涵蓋全部 backend/PostGIS/HTTP 套件。Connected Android UI suite 87/87 與 opt-in Google Maps tile runtime 1/1 已在 API37 AVD PASS；未宣稱 live-server、physical-device、production 或 remote-CI acceptance。`LocationPresentationUiTest` 的 freshness/no-key/disclosure 與 Place tests 已在 API37 connected suite 執行；JVM `LocationSnapshotSecurityTest` verifies removing currentPlace and a revoked owner from the cached snapshot and rejecting an in-flight pre-invalidation revision; `RealtimeClientProtocolTest` validates exact owner-removal/revocation payloads. API37 Compose `LocationHomePageRevocationTest` validates both `sharing.revoked` and `location.removed` during an in-flight snapshot via the production event dispatcher and fake realtime connection: owner/card/selected Place disappear before stale response, the revision guard rejects that response, and a held retry cannot restore them. Backend revocation authorization is covered. M5 backlog software acceptance items are complete; physical-device/production and live WebSocket transport are not claimed, and push remains not_configured.
- M5 PostGIS/Redis command：`wsl -d Ubuntu -- bash -lc 'cd /mnt/c/Users/EarthlyEric6/Codes/orbit && DOCKER_BUILDKIT=0 COMPOSE_DOCKER_CLI_BUILD=0 docker compose -f infrastructure/compose.test.yaml build --no-cache tests && docker compose -f infrastructure/compose.test.yaml up --no-build --abort-on-container-exit --exit-code-from tests; status=$?; docker compose -f infrastructure/compose.test.yaml down; exit $status'`；tests container exit0。`TestPlacePrivacyGeofenceHysteresisAndRecipientNotificationsIntegration`、`TestPlaceFreshnessSuppressesCurrentPlaceAndDisabledPlaceResetsMembershipIntegration` PASS；PostgreSQL container exit137 occurs during expected Compose shutdown.
- 2026-11-27 Cloudflare custom-domain live acceptance（僅合成帳號）：
  `https://orbit.destinysoul.xyz` DNS、HTTPS discovery、`/health/live`、Console static page
  均成功；匿名 `/api/v1/me` 回 401。User login/me/friends/sharing/latest/device registration/
  realtime ticket/logout 均成功，`wss://orbit.destinysoul.xyz/api/v1/ws` 收到
  `session.ready`。User 嘗試 Console password 被拒絕；Owner/Admin password + MFA、access、
  overview/services/users 與 logout 均成功。使用既有 primary synthetic device 綁定 session 後，
  location ingest 回 202，授權 viewer 可讀 1 筆 latest；撤銷 grant 回 204 後 viewer latest
  立即為 0 筆。未輸出 credential/token/座標；此為 Cloudflare public-origin live evidence，
  不代表 production backup/off-site/key custody、實體裝置或外部 push 已驗收，OPS-01 仍開啟。
- 最後更新：2026-11-27

## M4 驗證 checkpoint（2026-11-25）

- Android command：在 `android/` 設定 process-local `ANDROID_HOME=C:\\Users\\EarthlyEric6\\AppData\\Local\\Android\\Sdk` 後執行 `.\gradlew.bat :app:testDebugUnitTest :app:connectedDebugAndroidTest '-Pandroid.testInstrumentationRunnerArguments.class=dev.orbit.selfhosted.feature.history.HistoryPageTest'`；exit 0，`BUILD SUCCESSFUL in 37s`。JVM tests 包含 route gap segmentation/date range；`HistoryPageTest` 3/3 在 `Orbit_API37_0(AVD) - 17` 與 `Orbit_API37_1(AVD) - 17` 均通過，測 default-off/consent、gap/replay/clear、authorization denial wipe。
- Root checks：`npm test` exit 0（10 files/57 tests；GPL/token checks pass）；`npm run lint` exit 0（TypeScript）；`npm run build` exit 0（Vite 8.3.8，36 modules）；`npm run contract-check` exit 0（OpenAPI valid、M4 assertions PASS、46 Redocly warnings）。
- Go：使用 `C:\\Users\\EarthlyEric6\\AppData\\Local\\Temp\\opencode\\orbit-tools\\go\\bin` 的 Go 1.27.4 執行 changed Go files `gofmt -w`、backend `go test ./... -count=1`、`go vet ./...`、`go build ./cmd/...`；各 exit 0。
- PostGIS：首次 disposable WSL suite 曾失敗：`ERROR: inconsistent types deduced for parameter $7 (SQLSTATE 42P08)`，及 `migration004 rollback retained admin session table: missing=false err=<nil>`。已將 `$7` 明確 cast 為 `timestamptz`，並將 rollback fixture 調整為 down migrations 011–005；完整 rerun exit 0。PASS 包含 `TestLocationHistoryRequiresOptInAndRechecksSharingForTripsAndRoutesIntegration`、`TestLocationHistoryRetentionCleanupUsesServerCapIntegration`、`TestLocationHistoryReadsApplyCurrentPerUserRetentionBeforeCleanupIntegration`、`TestOwnerBootstrapIsOneTimeAndProtectsTheLastActiveOwnerIntegration`、HTTP `TestHistorySettingsBindOwnerAndDeniedFriendRouteReturnsNoLocationOrPlace`。
- Root checks：`npm test` exit 0（10 files/57 tests；GPL/token checks pass）；`npm run lint`、`npm run build`、`npm run contract-check` exit 0。OpenAPI valid、M4 assertions PASS、46 existing Redocly warnings。
- 驗收界線：`docs/20-test-cases.md` 已提供 live-server manual acceptance steps；本次只跑 synthetic repository UI instrumentation，沒有連接 live server/production 或實體 Android 手動驗收。

## Checkpoints

| ID | 狀態（TODO / IN_PROGRESS / PASS / FAIL / BLOCKED） | 變更檔案或 commit | 執行的驗證指令 | 實際結果／證據 |
|---|---|---|---|---|
| M5 / PLACE-VIEW-01..03 | PASS | Backend Place/geofence/notification/storage/routes; Android Google Maps SDK/Places/Safety/Friends/realtime; OpenAPI, WS schema and ADR 0017 | Android `:app:compileDebugKotlin :app:testDebugUnitTest :app:compileDebugAndroidTestKotlin :app:lintDebug`; connected `:app:connectedDebugAndroidTest -Pandroid.testInstrumentationRunnerArguments.googleMapsTiles=true`; root `npm test`, `npm run lint`, `npm run build`, `npm run contract-check`; Go `go test ./... -count=1`, `go vet ./...`, `go build ./...`; disposable WSL `infrastructure/compose.test.yaml` suite | Google Maps SDK correction forced rerun: Android compile/JVM/AndroidTest compile/lint BUILD SUCCESSFUL in1m10s (43/43 tasks executed); after the disclosure assertion fix, `:app:compileDebugAndroidTestKotlin` BUILD SUCCESSFUL in15s. Root npm 10 files/57 tests and lint/build exit0; Go test/vet/build exit0; contract-check exit0 with42 warnings and custom assertions PASS. Latest full disposable PostGIS/Redis suite tests container exit0; `TestPlacePrivacyGeofenceHysteresisAndRecipientNotificationsIntegration`, Place freshness, migration, PostGIS and HTTP tests all PASS. Fixture asserts no data + `place.ErrNotFound` while geofence consent is revoked, explicitly regrants consent, then confirms subscription remains disabled; synthetic baseline +301s keeps expected exit outside default300s cooldown. Compose cleanup testdb exit137 is expected after `--abort-on-container-exit`. API37 connected suite 87/87 PASS; opt-in Google Maps tile-runtime test 1/1 PASS after disclosure. Physical-device and production runtime remain unverified. Location Compose tests cover freshness/no-key/disclosure; JVM `LocationSnapshotSecurityTest` tests immediate Place stripping, owner removal and rejection of an in-flight pre-invalidation revision; `RealtimeClientProtocolTest` checks exact event payloads. API37 Compose `LocationHomePageRevocationTest` validates both `sharing.revoked` and `location.removed` during an in-flight snapshot via the production event dispatcher and fake realtime connection: owner/card/selected Place disappear before stale response, the revision guard rejects that response, and a held retry cannot restore them. Backend authorization/revocation is also covered. Push is `not_configured`; no provider delivery claimed. M5 remains IN_PROGRESS pending full revoke-event-to-screen acceptance and remaining backlog checks. |
| BOOT-01 | PASS | `.gitignore`, `.env.example`, `Makefile`, `LICENSE`, npm metadata/lock、README、ADR 0005 | `git init -b main`；`node scripts/check-license.mjs`；官方全文比對；`npm test` | 各 exit 0；原規格保留，使用者選定 GPL-3.0-only；官方全文（LF 正規化）完全一致、metadata/lock/OpenAPI 一致；Git 已初始化，未提交／未設定 remote |
| BOOT-02 | PASS | `backend/cmd`, `backend/internal/config`, `backend/internal/transport/http` | `go test -v ./...`, `go vet ./...`, `go build ./cmd/...` | 2026-11-22：三項 exit 0；設定、health、discovery prefix、未實作敏感端點拒絕、日誌最小化測試通過 |
| BOOT-03 | PASS | `infrastructure/`, Dockerfiles, postgres migrations/runner | WSL Compose config/up --build -d --wait；獨立 compose.test 整合測試 | exit 0：五服務 healthy；migration integration PASS 1.75s，再跑 PASS 3.18s；修復初始化 pg_isready 誤判 |
| BOOT-04 | PASS | `android/`, ADR 0002..0004 | Gradle assembleDebug/lintDebug/testDebugUnitTest/connectedDebugAndroidTest；aapt2/adb | target37/AGP9.1.1 BUILD SUCCESSFUL in 23s、exit 0；API37.0 AVD UI 1 test/0 failures；實際 APK 與已安裝 package 均確認 targetSdk37；啟動 Status ok |
| BOOT-05 | PASS | `console/src`, Vite/TS config, lockfile | `npm test`, `npm run lint`, `npm run build` | 最終各 exit 0；7 UI tests passed；TypeScript strict；hash Router、login placeholder 不收憑證、health prefix/拒絕/故障、skip-link 焦點測試通過 |
| BOOT-06 | PASS | `scripts/generate-tokens.mjs`, `scripts/test-tokens.mjs`, 兩端 generated tokens | `npm run tokens:check`；`npm test` | exit 0；實測 clean、CSS drift 拒絕、regenerate、Kotlin 缺檔拒絕；Android 實際編譯 generated ColorScheme/Shapes/Typography |
| BOOT-07 | PASS（設定／靜態驗證） | `.github/workflows/ci.yaml`, ADR 0006 | `actionlint v1.7.7 .github/workflows/ci.yaml`；本機各項證據見下文 | workflow 設定完整且 actionlint exit 0；遠端 run 未執行，不能等同 CI green；不再強加遠端執行作為建 CI 的必要前提 |
| BOOT-08 | PASS | Compose、Console health、smoke | WSL up --wait；Node smoke；Edge headless dump-dom；Gradle/ADB | exit 0：部署、前綴、ready 公開拒絕、真實瀏覽器顯示 Orbit Server 正在運行；target37 Android build/UI/install/launch PASS |
| BOOT-09 | PASS | postgres storage、discovery、OpenAPI | 獨立 PostGIS integration；restart api/up --wait；相同 state 的 Node smoke | 各 exit 0：up/up、reconnect、singleton 拒絕、down/down/up；重啟前後公開 instance ID 一致；完整 discovery/prefix/no-store 契約通過 |
| AUTH-01 | PASS | `backend/internal/auth`, `backend/internal/storage/postgres/migrations/002_auth.*.sql`, `backend/internal/storage/postgres/auth_repository.go`, `backend/internal/transport/http`, `contracts/openapi.yaml`, API/DB/test docs | `go test -v ./...`, `go vet ./...`, `go build ./cmd/...`; WSL `docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests`; `npm test`, `npm run contract-check`, `npm run lint`, `npm run build` | 2026-11-22 22:10 final post-hardening run: Go unit/HTTP, vet/build exit 0; WSL disposable PostGIS command exit 0, all repository/device/migration/HTTP integration PASS; npm commands exit 0, Vitest 7/7, OpenAPI valid with 55 existing warnings. 本機無 DB 的 SKIP 不作 integration 證據；完整結果見下節 |
| AUTH-02 | PASS | `android/app/src/main/java/dev/orbit/selfhosted/core/auth/`, `android/app/src/main/java/dev/orbit/selfhosted/feature/auth/`, backend `/me`, OpenAPI | Android full Gradle/lint/unit/API37 instrumentation; portable Go test/vet/build; WSL isolated PostGIS; npm checks | 2026-11-22: Android BUILD SUCCESSFUL; 9 instrumentation tests, 0 failures/errors/skips; Go vet/build exit 0; local Go DB skips plus actual WSL `/me` PostGIS HTTP integration PASS; npm checks exit 0. At this checkpoint no server profile existed; no live Android-to-server connection claimed. |
| SERVER-01 | PASS | Android server selector/repository/UI/tests; `docs/06-android-app.md`, `docs/20-test-cases.md`, README, CHANGELOG, backlog | `.\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`; `npm test`, `npm run contract-check`, `npm run lint`, `npm run build`; API37 AVD 手動 CS-02 | 2026-11-23：Gradle BUILD SUCCESSFUL in 59s, 81 tasks (20 executed); API37 connected XML tests=22, failures=0, errors=0, skipped=0; `ServerProfileRepositoryTest` 8/8。真實 AVD trusted HTTPS path-prefix discovery 成功；self-signed TLS、cross-origin HTTPS redirect、cleartext HTTP 均在 UI fail-closed。臨時 Quick Tunnel/隔離 stack 已停止，停後 endpoint 回 530。實際明細見下節。 |
| SERVER-02 | PASS（ADR 0010 定義的 M1 現存資源範圍） | `MainActivity.kt`, `feature/auth/AuthLoginPage.kt`, `feature/server/ServerProfilesPage.kt`, `core/auth/`, Android server/auth tests, `docs/adr/0010-m1-server-switch-resource-boundary.md`, acceptance docs | Android `assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`; root `npm test`, `npm run contract-check`, `npm run lint`, `npm run build`; API37 AVD 手動 CS-01/05/06 | 2026-11-23：完整 Android BUILD SUCCESSFUL in 3m9s，81 tasks；API37 connected 27/27、JVM 24/24，均 0 failures/errors/skips。root checks exit 0（Vitest 7/7、OpenAPI valid/55 既有 warnings、strict TS、Vite build）。隔離合成帳號 A/B 實際登入及雙向切換 fresh-login 通過；同 URL 換 Instance 顯示舊／新 ID 並要求重新登入；離線 profile 保存但未驗證、登入停用。CS-04 未通過/未豁免，依 ADR 0010 phase-gate 至資源引入 milestone。 |
| SERVER-03 | PASS | `android/app/src/androidTest/java/dev/orbit/selfhosted/feature/server/ServerProfilesPageTest.kt`, `docs/20-test-cases.md`, `docs/06-android-app.md`, README, CHANGELOG, backlog | `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`; `npm test`; `npm run contract-check`; `npm run lint`; `npm run build`; API37 AVD live CS-03 | 2026-11-23：完整 Gradle rerun exit 0、BUILD SUCCESSFUL in 2m24s，API37 connected 28/28、JVM 24/24，XML failures/errors/skips=0；`unsupportedApiVersionIsVisibleAndNeverEnablesLogin` included. 真實 API37 App 連到隔離 HTTPS discovery `api_versions=[99]`，顯示「伺服器不支援此 App 的 API 版本。」且登入停用；profile 已刪、專用 tunnel/project/temp config 已清理。跨 prefix login、offline、TLS/redirect/HTTP evidence 見 SERVER-01/02。Root checks after docs sync 各 exit 0。 |
| RBAC-01 | PASS | `backend/cmd/orbitctl/`, `backend/internal/auth/mfa*`, `backend/internal/storage/postgres/migrations/003_owner_bootstrap.*.sql`, Go/config/PostGIS tests, ADR0011/0012 | cached Go image `go test -count=1 -v ./...` + isolated PostGIS; `go vet ./...`; `go build ./cmd/...`; `gofmt -l`; Docker pseudo-TTY `orbitctl owner init`; root npm checks | 2026-11-23：Go/HTTP/PostGIS suite、vet/build/gofmt passed；actual TTY init exit0, TOTP entered, password not echoed, duplicate init exit1/rejected. SQL: initialized=t, active Owners=1, MFA rows=1, ciphertext=48 bytes. Details below. MFA login/Console/role APIs remain future work; M1 still IN_PROGRESS. |
| RBAC-02 | PASS | `backend/internal/auth/rbac.go`, `service.go`, `backend/internal/storage/postgres/auth_repository.go`, Android auth profile/parser/tests, OpenAPI `Capability`, RBAC docs | isolated PostGIS `go test -count=1 -v ./...`; `go vet ./...`; `go build ./cmd/...`; Android full Gradle/API37; root npm checks | 2026-11-23：Go/PostGIS suites PASS；Owner session-gated user/admin promotion/demotion increments revision and revokes old sessions; User/Admin denied, Owner immutable. API37 connected 29/29、JVM 24/24；`/me` capabilities parser/schema checks pass. Root npm checks exit 0. Local `go test -race` unavailable: cached Alpine image has `CGO_ENABLED=0`, no gcc; CI race command remains configured, no remote run claimed. Details below. |
| RBAC-03 | PASS | `backend/internal/auth/`, `backend/internal/storage/postgres/`, `backend/internal/transport/http/`, `backend/cmd/orbitctl/`, `console/src/features/auth/`, OpenAPI and ADR0013 | isolated PostGIS Compose; Go vet/build; Android API37; Console `npm test`/`npm run build`; `npm run contract-check`; synthetic TTY Owner/Admin; live Chrome DevTools UI | 2026-11-24：Go/PostGIS HTTP/admin MFA/social/elevation suite PASS；Console Vitest 10/10、strict TS/Vite build PASS；contract-check valid/56 existing warnings；isolated TTY Owner/Admin provisioning exit0, secrets not echoed, DB 3 synthetic users/1 Owner/1 Admin/bootstrap=true. 可視 Chrome DevTools 使用合成 User/Admin：User generic denial 為預期 HTTP 401；Admin login 200、MFA verify 204、elevation access-me 200；session cookie Secure/HttpOnly/SameSite=Strict，CSRF 可讀但 session 不可讀；logout 204 後 access-me 401。所有 `/api/v1` 請求僅 admin auth/access；另實際瀏覽 `/login#/403` 確認可及性文案及沒有私人資料。測試未記錄或輸出憑證／response body。M3 data/admin routes deferred. |
| RBAC-04 | PASS | `backend/internal/auth/`, `backend/internal/storage/postgres/`, Android `core/auth/`, `feature/admin/`, `MainActivity.kt`, Android tests | `.\gradlew.bat lintDebug testDebugUnitTest --rerun-tasks`; `.\gradlew.bat connectedDebugAndroidTest`; isolated PostGIS elevation suite | 2026-11-24：Android lint + JVM unit tests exit 0；API37 connected instrumentation 42/42、0 failures/skips，BUILD SUCCESSFUL in 1m11s. Owner step-up/manual lock, User direct denial/session preservation, role-revocation recheck, background clear, expiry lock and Owner entry passed; backend separately tests ≤5m and Instance/session/revision binding plus logout/demotion revocation. |
| RBAC-05 | PASS (backend/API) | `backend/internal/auth/service.go`, `backend/internal/storage/postgres/admin_management_repository.go`, migration `009_admin_audit.*`, `backend/internal/transport/http/router.go`, OpenAPI, RBAC docs | `wsl -d Ubuntu -- docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests`; `go vet ./...`; `npm run contract-check` | 2026-11-24：Compose tests container exit 0；Postgres PASS 34.853s、HTTP PASS 17.974s；Go vet exit 0；OpenAPI valid/custom contracts PASS (56 existing Redocly warnings). Owner recent-MFA role mutation, stale-MFA rejection, Admin/wrong-Origin/revoked-session denial, CSRF-protected Owner HTTP role change, audit, target Admin password+TOTP transfer and atomic single-Owner invariant passed. Role demotion was verified to invalidate target bearer session, Console session, Android elevation and pending MFA challenge. ADMIN-02/03/04 checkpoints follow; Android data pages and Ops remain TODO. |
| ADMIN-02 | PASS (API/UI/automated + isolated latest-code browser acceptance) | `backend/internal/admin/overview.go`, `backend/internal/storage/postgres/admin_overview_repository.go`, `backend/internal/realtime/hub.go`, `backend/internal/transport/http/router.go`, `console/src/features/admin/AdminOverviewPage.tsx`, OpenAPI/docs | isolated Compose PostGIS/HTTP suite; `npm --prefix console test`; `npm --prefix console run build`; isolated browser at `https://localhost:18443` | 2026-11-24 Compose tests PASS (Postgres 32.055s, HTTP 15.192s), Console 17/17 and strict Vite build PASS. 2026-11-25 isolated latest-code Owner/Admin browser acceptance: overview/API loaded successfully for both roles; User Console login denied before MFA. Dashboard verifies capability before fetch and renders only aggregate counts/time. M3 still has separate Android/OPS acceptance remaining. |
| ADMIN-03 | PASS (API/UI/automated + isolated latest-code browser and Android AVD acceptance) | `backend/internal/auth/service.go`, `backend/internal/storage/postgres/admin_users_repository.go`, `backend/internal/storage/postgres/admin_devices_repository.go`, migration `010_admin_user_status_audit.*`, `backend/internal/transport/http/router.go`, `console/src/features/admin/{AdminUsersPage.tsx,AdminDevicesPage.tsx}`, `android/app/src/main/java/dev/orbit/selfhosted/feature/admin/AdminAccessPage.kt`, OpenAPI/docs | isolated Compose PostGIS/HTTP suite; Console test/typecheck/build; `go vet ./...`; isolated browser at `https://localhost:18443`; API37 `emulator-5556` at `https://localhost:18443/admin-avd` | 2026-11-24 user/device integration tests and Console 38/38 PASS; device fields remain pseudonymous/opt-in. 2026-11-25 browser showed ordinary User only (Admin hidden); synthetic User suspend and reactivate succeeded with reason, and both minimal audit rows appeared without reason/metadata. Owner/Admin loaded `/devices`; User Console login denied. Android synthetic Admin completed password+TOTP step-up; `/admin/users` showed one general-user summary and `/admin/devices` one pseudonymous Android device summary. UI rendered no email, role, or location/coordinates; battery was not shared. |
| ADMIN-04 audit + services + settings + backup + notifications + safe logs | PASS (API/Console tests + isolated latest-code browser acceptance) | `backend/internal/admin/{logs.go,services.go,backups.go,notifications.go}`, `backend/internal/auth/{rbac.go,service.go,admin_settings.go}`, `backend/internal/transport/http/{router.go,admin_logs_routes_test.go,admin_backups_routes_test.go,admin_notifications_routes_test.go}`, `contracts/openapi.yaml`, `console/src/features/admin/{AdminLogsPage.tsx,AdminAuditPage.tsx,AdminServicesPage.tsx,AdminSettingsPage.tsx,AdminBackupsPage.tsx,AdminNotificationsPage.tsx}`, `docs/adr/0019-admin-logs-feed.md`, docs | `go test ./... -count=1`; `go vet ./...`; Console Vitest/typecheck/build; root `npm run lint`; `npm run contract-check`; isolated Owner/Admin browser at `https://localhost:18443` | 2026-11-25: all 9 Console pages/APIs returned HTTP 200 for Owner and Admin; capability differences verified. Audit omits reason/metadata; settings show no secrets and require redeploy; backup is `not_configured` with no verifiable timestamps; notifications report only absent internal queue; logs show allowlisted event/duration, no raw messages. These honest unconfigured/ephemeral states do not claim backup, push or durable-log integrations. Full automated Go/Console/OpenAPI checks pass. |
| OPS-01 | IN_PROGRESS (synthetic hybrid E2E + WSL loopback install PASS; production operations pending) | `infrastructure/backup/`, `infrastructure/compose.yaml`, `infrastructure/systemd/`, `scripts/backup/`, `.env.example`, `Makefile`, docs | `make backup-script-test`; `make backup-test`; `bash -n scripts/backup/*.sh`; `docker compose config --quiet`; WSL root `make backup-install`; `systemd-analyze verify` | 2026-11-25: `make backup-script-test` PASS; `make backup-test` PASS using the pinned utility image (age 1.2.1-r10, PostgreSQL client 17.12-r0): encrypted archive 77,639 bytes, latest selection, isolated decrypt/restore, schema 10, readiness 200, unauthenticated friend-location GET 401; no host `age` dependency. Selected hybrid deploy: daily 02:15 UTC backup in private Compose; host systemd boot service starts it and monthly restore timer remains host-side. Daily job has no Docker socket/private age/MFA key; restore-only age utility has `--network none` and read-only archive/identity. A WSL-only install test used a 512 MiB loopback ext4 image mounted at `/mnt/orbit-backups`; `make backup-install` started the scheduler, created a 5,845-byte encrypted archive, completed the systemd restore drill and enabled the monthly timer; `systemd-analyze verify` and `make backup-script-test` passed. First attempt exposed Docker CLI writing `/root/.docker` under the strict sandbox; fixed with transient private `DOCKER_CONFIG` RuntimeDirectories. The loopback installation was removed after testing and is synthetic local evidence only. No production external mount, key custody, off-site copy, monthly production drill or encrypted MFA-row restore verified. OPS-01 remains IN_PROGRESS. |
| OPS-02 | IN_PROGRESS (privacy-safe telemetry/config and private API scrape validated; production operation pending) | `backend/internal/observability/`, `backend/cmd/server/`, `backend/internal/transport/http/`, `infrastructure/prometheus/`, Compose profile, `scripts/test-prometheus-config.sh`, `scripts/test-prometheus-runtime.sh`, docs | Docker Go 1.27.4 `go test ./internal/observability ./cmd/server`; focused HTTP metrics/location/CORS tests; `wsl -d Ubuntu -- docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests`; `bash scripts/test-prometheus-config.sh`; `TMPDIR=<approved temp> bash scripts/test-prometheus-runtime.sh`; Compose config | 2026-11-25: Go observability/cmd-server/HTTP focused tests PASS; full disposable backend Compose suite PASS (PostGIS 46.229s, HTTP 17.640s, tests container exit 0). Route/HTTP logs omit `.well-known` and query/email/user/coordinate data; location ingest accepted=1/rejected=3 counters verified. Six Prometheus rules/config validate. New isolated Compose runtime test scraped API successfully (`up{job="orbit-api"}=1`) with API/Prometheus host ports unpublished and asserted local log driver `local`, `max-size=10m`, `max-file=5`; generated secrets and test resources removed. Alertmanager/delivery, backup freshness, off-host stdout collection and deployment-level alert operation remain unverified; OPS-02 remains IN_PROGRESS. |
| FRIEND-01 | PASS | `backend/internal/social/`, `backend/internal/storage/postgres/social_repository.go`, migration 005, HTTP router/OpenAPI, Android `core/social/` and `feature/friends/` | isolated PostGIS Compose; Android unit + API37 instrumentation; `npm run contract-check` | Social lifecycle, nonparticipant denial, blocked re-invite denial and minimal audit tests pass; Android invitation/friend lifecycle protocol/UI present. Invitations use UUID only; no directory endpoint. |
| SHARE-01/02 | PASS | migration 005, `backend/internal/social/`, PostgreSQL repository/tests, Android social repository/Friends UI, OpenAPI/docs | isolated PostGIS Compose; `testDebugUnitTest`; full `connectedDebugAndroidTest` API37 42/42; contract-check | Friendship creates no grant; grant is directional/latest explicit opt-in; optional scopes false; DELETE/revoke/remove/block revoke immediately and increment revision/audit. Android defaults off and never displays coordinates. |
| ADMIN-01 | PASS | Console `/403`, Console auth shell/MFA, backend admin auth and tests | Console `npm test` 10/10 + build; isolated PostGIS; live Chrome DevTools UI | Static accessible `/403` route and auth/MFA/session/RBAC protections implemented; live Chrome verified User generic 401, Admin password+MFA, cookie flags, logout/revocation and `/403` region/status/links. Owner same-account Console login+MFA is covered by `TestOwnerCanCompleteConsoleLoginWithSameAccountAndMFAIntegration`. Console has no admin data/location API. |
| M1-ACCEPT | PASS | `backend/internal/location`, PostGIS grant/revocation integration | WSL Compose PostGIS suite | `TestLatestLocationReadsRequireCurrentFriendGrantAndBatteryOptInsIntegration` PASS: no location before accepted friendship + explicit latest grant; friendship alone reveals nothing; after grant location is visible, revoke/block immediately return empty. This M2 LOC-02 server test completes M1 policy acceptance; does not claim physical-device E2E. |
| LOC-01 | PASS | migration 007, `internal/location`, PostgreSQL repository, ADR 0014 | `go test ./... -count=1`; WSL PostGIS Compose | Latest-only PostGIS sample, time/accuracy/speed validation, drift/physical jump, dedup, old-sample non-overwrite, one/device/sec, motion window, 24h cleanup, ownership/session/primary device tests PASS. |
| LOC-02 | PASS | location service/query repo, HTTP router, OpenAPI | WSL PostGIS Compose + HTTP suite | POST requires bearer principal’s bound device; own/friends latest rechecks active users, active primary device, accepted unblocked friendship and current grant per request. Battery/charging require both device and grant opt-in. Revoke/block immediately return empty; `current_place=null`. |
| WS-01 | PASS | migration 008, `internal/realtime`, HTTP routes, hub, Android client | Go unit/HTTP/PostGIS; Android JVM/API37 | Hash-only ≤30s one-use ticket bound session/device/Instance/revision; first-frame auth, fixed friends.latest subscription, heartbeat/reconnect snapshot; no credentials in URL/header. |
| WS-02 | PASS | PostgreSQL outbox, RedisBroker/worker, WebSocket hub | WSL PostGIS+Redis integration | Transactional metadata-only outbox, Instance-namespaced Redis, leased/retry delivery, current authorization before each send, targeted coordinate-free revoke; Redis isolation/outbox lease/revoke tests PASS. |
| ANDROID-LOC-01 | PASS | `core/location`, encrypted queue, foreground service, consent scope | Android JVM/lint + API37 instrumentation | Trusted platform speed+accuracy only; bounded AES-GCM queue scoped by Instance/base/user/device; consent isolation, foreground notification/permission, no stale resend; API37 tests PASS. No hardware claim. |
| ANDROID-MAP-01 | PASS (API37 AVD software acceptance; physical device BLOCKED) | `feature/location/LocationHomePage.kt`, Google Maps SDK 20.1.0, ADR 0017 | Android JVM + API37 UI instrumentation; `emulator-5556` and `emulator-5560` | Authorized REST markers, freshness/motion sheet, explicit third-party disclosure gate, no-key state; no Map ID. Google Maps tiles rendered in Orbit app on both AVDs; no physical-device result claimed. |
| ANDROID-DEVICE-01 | PASS | `core/device`, device settings, `LocationTrackingService` | Android JVM/API37 + PostGIS integration | Session-bound registration, primary selection, battery/charging opt-in; device opt-out clears stored latest battery/charging and rejects later values; revocation clears latest/dedup and sessions; non-primary device cannot upload. Background permission is not a prerequisite. |
| MOTION-01 | PASS | `internal/location`, migration 007, ADR 0014 | Go unit + PostGIS | Speed pair bounds/trust, GPS drift, old overwrite, moving/stationary/unknown thresholds, freshness and server-received last_reported_at tested. |
| MOTION-02 | PASS | OpenAPI, `VisibleLocation`, WS schema/hub | contract-check + Go HTTP/WS tests | REST/WS share motion, speed, battery/charging and last_reported fields; stale state suppresses speed/moving; grant/device visibility is current per query/send; Place remains null. |
| MOTION-03 | PASS | Android `LocationPresentation`, Map/Home, design tokens | JVM + API37 Compose UI | Speed only for moving+fresh; stationary/stale shows capture-time last report; delayed/offline never appears current; null Place slot. UI tests pass. |
| M2-ACCEPT | PASS (API37 AVD software) / BLOCKED (physical device) | Two API37 AVDs (`emulator-5556`, `emulator-5560`) | Android app + live synthetic grant/revoke/Google tiles | AVD software acceptance and Google Maps tile rendering PASS. Physical devices unavailable, so hardware/physical acceptance remains BLOCKED and is not claimed. |
| HIST-01 | PASS | `backend/internal/location/`, `backend/internal/storage/postgres/{migrations/011_location_history.*,history_repository.go,location_repository.go}`, HTTP/OpenAPI/docs | `go test ./... -count=1`; `go vet ./...`; `go build ./cmd/...`; disposable WSL PostGIS suite | default-off samples, explicit opt-in, clear/disable, effective owner/server retention before cleanup and cleanup/orphan removal PASS. |
| HIST-02 | PASS | `backend/internal/location/history.go`, `backend/internal/storage/postgres/history_repository.go`, HTTP/OpenAPI/docs | Go history unit tests; PostGIS sharing/revocation/route tests; `npm run contract-check` | bounded query/page/cursor, sample-derived trip summaries, gap marker/no interpolation, per-list/per-route current owner/sharing/device/retention checks; denial is generic 404 without route/Place PASS. |
| ANDROID-HIST-01 | PASS (JVM + API37 AVD instrumentation) | Android `core/location/LocationHistory*`, `feature/history/HistoryPage.kt`, History tests/docs | `:app:testDebugUnitTest`; focused `:app:connectedDebugAndroidTest` on `emulator-5556` + `emulator-5560` | JVM route/date tests PASS; Compose tests 3/3 on each AVD cover explicit consent, disabled state, gap-aware replay/clear confirmation and denial state clearing. No live-server/physical-device claim. |

### 2026-11-23 M1 RBAC-01 Owner bootstrap 驗收結果

- `orbitctl owner init` requires the exact command and an interactive TTY.
  Password, confirmation, and TOTP are hidden; no password/TOTP is accepted
  through argv or environment. It verifies TOTP before committing an Owner.
  Repeat initialization is refused.
- Migration 003 enforces at most one active Owner and, after bootstrap, exactly
  one active Owner with an MFA credential. PostGIS tests verify suspension,
  demotion, deletion, MFA removal, bootstrap reset, and post-bootstrap down
  migration are rejected. Registration continues to force `role=user`.
- Actual Docker pseudo-TTY run used an ephemeral synthetic identity/key against
  an isolated no-volume PostGIS DB with Docker logging disabled. Sanitized
  output only: `owner_init_exit=0`, `owner_init_success=true`,
  `totp_code_entered=true`, `password_echoed=false`, `second_init_exit=1`,
  `second_init_rejected=true`. SQL reported initialized=`t`, active Owners=1,
  MFA rows=1, ciphertext length=48. Temporary harness and `.env` were deleted.
- Full `go test -count=1 -v ./...` in cached image `orbit-m0-tests-tests:latest`
  against disposable PostGIS: `cmd/orbitctl`, `internal/auth`,
  `internal/config`, `internal/storage/postgres`, and
  `internal/transport/http` all PASS. Storage integration tests: auth
  rotation/replay/logout 9.90s, device constraints 1.12s, Owner invariants
  1.14s, legacy Owner migration rejection 3.65s, migration rollback 0.31s.
  `go vet ./...`, `go build ./cmd/...`, and `gofmt -l` on changed Go files
  exited 0. First run exposed `ERROR: type "citext" does not exist
  (SQLSTATE 42704)` from test schema setup racing public extension creation;
  helper now installs `postgis`/`citext` under the shared migration lock before
  isolated schemas, and full rerun passed. The first inline TTY harness failed
  before execution with `SyntaxError: unmatched ')'`; the corrected temporary
  harness was removed after the successful run.
- RBAC-01 does **not** implement MFA login, Console authentication, Admin
  capabilities, role changes/Owner transfer, or App step-up. Per ADR 0012,
  User-denial tests for those routes remain mandatory in RBAC-03/04 and
  ADMIN-01 when the endpoints are introduced. M1 remains IN_PROGRESS.

### 2026-11-23 M1 RBAC-02 驗收結果

- `GET /api/v1/me` 現由伺服器依目前 role 回傳 capabilities；它們只供 UI 顯示，
  不能作為授權依據。Capability enum 與 Go policy 對齊；無私有座標／Place capability。
  Android 可讀 capabilities，缺欄位相容為空陣列，錯誤型別拒絕。
- Owner role mutation 僅存在內部 Go service/storage：必須是資料庫中有效 Owner 且
  session 未撤銷、未逾期、revision 相符；只可變更 User/Admin，不可設 Owner 或自我變更。
  單一交易更新 role、遞增 `auth_revision`、撤銷目標 sessions。沒有新增 HTTP role endpoint；
  `PUT /admin/users/{id}/role` 仍為 M3/recent-MFA 範圍。
- 隔離 PostGIS `go test -count=1 -v ./...` 全部 package PASS。涵蓋
  `TestOwnerRoleChangesRevokeTargetSessionsAndIncrementRevisionIntegration`：Owner
  promotion/demotion、revision/session 變更、舊 access/refresh 失效、登出 Owner 不可操作；
  User/Admin 拒絕及 Owner 不能被指派。曾發生
  `ERROR: column reference "auth_revision" is ambiguous (SQLSTATE 42702)`；
  修正 `GROUP BY users.auth_revision` 後 focused 與 full rerun 均 exit 0。
- `go vet ./...`、`go build ./cmd/...` exit 0。`go test -race` 本機 cached Alpine
  測試映像 `CGO_ENABLED=0` 且沒有 gcc，報
  `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`；不宣稱 race 通過。
  `.github/workflows/ci.yaml` 的 Ubuntu race job 保留，未執行遠端 CI。
- Android focused selector regression 1/1；完整
  `assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest` BUILD SUCCESSFUL
  in 2m36s，API37 connected XML tests=29/failures=0/errors=0/skipped=0，
  JVM tests=24。覆蓋 capabilities 有／無／錯誤型別解析，以及 cross-Instance
  confirmation race regression。
- Root `npm test`、`npm run contract-check`、`npm run lint`、`npm run build` 各 exit 0；
  Vitest 7/7、OpenAPI valid（55 個既有 operationId/tag-description warnings）、
  discovery/`/me`/WS contract assertions、strict TypeScript 與 Vite production build 通過。
- RBAC-02 沒有資料庫 migration、HTTP role mutation endpoint、Console/App MFA login、
  step-up 或管理 UI；這些依 backlog 留給後續 RBAC-03/04/ADMIN-01。M1 保持
  IN_PROGRESS，下一項 RBAC-03。

### 2026-11-23 M1 RBAC-03 初次驗收結果（當時 IN_PROGRESS）

- M1 範圍依 ADR 0013 僅交付 Console 認證 shell：共用 `users`/Argon2id 帳密、
  Owner/Admin 密碼後必須完成 TOTP、User 使用正確密碼仍收到 generic denial；
  不交付 M3 dashboard、使用者/裝置/稽核/設定/備份資料 API，也不交付 RBAC-04
  App 管理導覽/elevation lifecycle UI 或 M3 role mutation HTTP endpoint。Backend step-up
  與 Android AuthRemote/Repository client 已實作；App UI 仍 gate 在 live browser acceptance 後。
- Admin MFA 只能由 Owner 以 TTY 核准：`orbitctl admin provision` 只接受 active
  User，`orbitctl admin mfa enroll` 只接受尚未 enrolled 的 active Admin；兩者都要求
  Owner 隱藏密碼／新鮮 TOTP 與目標帳號新 TOTP，沒有 HTTP role mutation 或 password-only
  enrollment。真實 pseudo-TTY 使用隨機合成資料：Owner init/Admin provision 各 exit0，
  duplicate Owner init/Admin provision 各 exit1；password、Owner TOTP、Admin TOTP 均未 echo。
  SQL state `initialized=true, active_owner=1, active_admin=1, MFA_rows=2, ciphertext_bytes=48`。
  harness 曾有 chmod、bytes/string matcher 與 boolean `t`/`true` 比對錯誤；修正後最終
  harness exit0，只有 sanitized status 輸出，temporary `.env`/binary/dir 已移除。
- 隔離 PostGIS `go test -count=1 -v ./...` 全 package PASS；涵蓋
  `TestAdminMFAChallengeAndSessionRequireOwnerEnrollmentAndAreRevokedOnRoleChangeIntegration`
  與 `TestAdminAuthHTTPPostgresIntegration`：User denial、Owner/Admin challenge/TOTP、
  replay/attempt 限制、session/capability、Origin/CSRF、logout、角色撤權失效。
  `go vet ./...`、`go build ./cmd/...`、修改 Go 檔 `gofmt -l` exit0。
- Console `npm test` Vitest 9/9；`npm run contract-check` OpenAPI valid（55 個既有
  operationId/tag-description warnings；admin cookie/Origin/CSRF assertions PASS）；
  `npm run lint` strict TypeScript 與 `npm run build` Vite 8.3.8 exit0。
- 當時尚未以實際瀏覽器連接 live server 完成登入/MFA/logout；不把 jsdom/HTTP integration
  當成 live browser 證據。以下 2026-11-24 checkpoint 已補足此 gate。
- 當時 RBAC-03 尚未 PASS，RBAC-04 受 gate 阻擋；狀態已由 2026-11-24 結果更新。

### 2026-11-24 M1 FRIEND/SHARE、RBAC-03/ADMIN-01 與 RBAC-04 狀態

- Backend 新增 friendship/sharing migrations 005、admin elevation migration 006、
  social service/PostgreSQL repository、authenticated Friends/Sharing routes、step-up 與
  elevation authentication。SQL integration covers nonparticipant denial, no implicit grant,
  directional sharing, revoke/removal/block immediate invalidation, TOTP replay, access/elevation
  token separation, Instance/session/revision binding, User denial, logout/demotion revocation.
- 隔離 PostGIS 驗證命令
  `wsl -d Ubuntu -- bash -lc 'docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests'`
  exit 0。`TestSocialLifecycleSharingRevocationIntegration`,
  `TestAdminElevationBoundToSessionAndRoleIntegration`,
  `TestAdminElevationRevokedOnLogoutIntegration`,
  `TestOwnerBootstrapIsOneTimeAndProtectsTheLastActiveOwnerIntegration`、
  `TestInstanceMigrationPersistenceIntegration` 與 HTTP auth/admin/social negative tests PASS。
  Expected SQL constraint errors from negative assertions are not test failures; Compose only warned
  that Docker buildx was unavailable and classic builder succeeded.
- Android `lintDebug testDebugUnitTest --rerun-tasks` PASS；API37
  `Orbit_API37_0(AVD) - 17` final full `connectedDebugAndroidTest` PASS 42/42,
  failures/errors/skips=0, BUILD SUCCESSFUL in 1m11s. Tests cover authenticated-user scope,
  step-up/elevation rejection without clearing ordinary sessions, wrong Instance/role rejection,
  Owner entry, User denial, manual lock, background clear, expiry, server role-revocation recheck,
  social protocol/cancellation and Friends default-off UI. UI contains no coordinate/Map/Place data;
  input uses UUID because no directory API.
- Console `npm test` PASS 10/10; `npm run build` PASS (strict TypeScript + Vite 8.3.8).
  Static `/403` test checks accessible status, navigation links and no private data query.
  Root `npm run contract-check` exit 0: OpenAPI valid and discovery/auth-cookie/WS custom assertions
  PASS; 56 pre-existing Redocly operationId/tag-description warnings.
- Isolated temporary browser stack reused its synthetic DB (`3 users / 1 active Owner / 1 active Admin /
  initialized=true`); secrets remained in mode-600 WSL cache and were never printed. After the isolated
  DB health recovery and replacement of a stale mounted API binary, API health was `running healthy`.
- 可視 Chrome DevTools live UI acceptance used the isolated quick tunnel and synthetic accounts:
  User login showed the same generic denial as invalid credentials and returned HTTP 401 (the intended
  `BeginAdminLogin` mapping; not 403); Admin login returned 200, MFA verify 204, `/admin/access/me`
  returned 200. Verified `__Host-orbit-admin-session` Secure/HttpOnly/SameSite=Strict/Path=/, CSRF
  cookie readable while session cookie is hidden, logout 204, post-logout access-me 401 and session
  cookie cleared. API request list contained no non-admin API endpoints.
- Direct live route `/login#/403` showed accessible region and heading `拒絕存取（403）`, polite
  status message, login/health links, and no private coordinates/location data. Chrome UI checks were
  agent-driven via DevTools (not jsdom/headless); no credential or response body was saved.
- RBAC-03 and ADMIN-01 live browser gates are PASS. RBAC-04 Owner/Admin-only App entry, same-account
  password+TOTP step-up and memory-only elevation UI are PASS; Android clears elevation on expiry,
  app background, back/logout/server switch and server-side role revocation (5-second recheck).
  Backend checks current role/session/Instance/revision on protected requests. RBAC-05 role/transfer
  API is delivered. ADMIN-02 aggregate overview and ADMIN-03 User list/status API/Console page now
  pass automated tests; their live-browser acceptance remains pending. Devices/audit/services/
  settings/backups APIs and remaining M3 UI remain deferred.
- M1-ACCEPT 當時因沒有位置 endpoint 而 BLOCKED；2026-11-24 由 M2 LOC-02
  `TestLatestLocationReadsRequireCurrentFriendGrantAndBatteryOptInsIntegration` 完成 server-side
  policy/revocation 驗收。它不代表實體 Android-to-Android 驗收。

### 2026-11-24 M2 LOC/WS/Android/Motion 驗收紀錄

- Go 本機 `go test ./... -count=1`、`go vet ./...` 均 exit 0。完整隔離 WSL 命令
  `wsl -d Ubuntu -- bash -lc 'docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests'`
  通過：`internal/storage/postgres` PASS 35.069s、`internal/transport/http` PASS 18.411s，
  auth/config/device/location/realtime/orbitctl suites PASS。包含
  `TestLocationIngestRejectsNonPrimaryDeviceIntegration`,
  `TestLatestLocationReadsRequireCurrentFriendGrantAndBatteryOptInsIntegration`,
  `TestBatteryOptOutClearsAndRejectsStoredBatteryValuesIntegration` PASS (0.70s),
  `TestRedisBrokerIsInstanceScopedAndCarriesOnlyOutboxMetadataIntegration`,
  ticket/outbox/revoke/old-overwrite/TTL/motion/漂移測試。`tests-1` exit 0；
  PostgreSQL exit 137 是 `--abort-on-container-exit` 正常停止，不是測試失敗。
- 一次獨立 `docker compose run` 針對 battery opt-out 測試與完整 Compose 結束時的
  dependency shutdown 重疊，連線在測試開始前回報 `connect: no route to host`，沒有執行
  assertion；同一測試已在上述完整 WSL suite 通過。
- Android `testDebugUnitTest lintDebug` PASS；API37
  `Orbit_API37_0(AVD) - 17` `connectedDebugAndroidTest` PASS 61/61，
  failures/errors/skips=0，BUILD SUCCESSFUL in 1m20s。涵蓋 speed/freshness DTO、
  encrypted queue AES-GCM/AAD/Instance-user scope、遠端 REST/WS/device protocol、
  consent isolation/revoke、Google Maps keyless/disclosure gate、Map/Home fresh-moving/delayed/offline/Place-null UI。
- Realtime 時計差修正：隔離 AVD2 曾取得剩餘有效時間 30,462 ms 的 server ticket（server TTL 仍為 30 秒），
  Android 舊 sanity check 因本機與 server 約 462 ms 時計差而丟棄 ticket。Android 現容許最多 5 秒 client-side
  expiry skew，server 仍負責一次性消耗與逾期拒絕。`ticketExpiryValidationToleratesSmallClockSkewButKeepsServerTtlBounded`
  覆蓋 +30.462s、+35s、+35.001s、now、expired。修正後執行
  `:app:testDebugUnitTest :app:lintDebug :app:assembleDebug :app:assembleDebugAndroidTest --no-configuration-cache`
  BUILD SUCCESSFUL；以 AVD2 已登入 session 執行一次性 Android realtime probe，`OK (1 test)`。
- 移除一次性 probe source 後再執行 `:app:testDebugUnitTest :app:lintDebug :app:compileDebugAndroidTestKotlin
  --no-configuration-cache`：BUILD SUCCESSFUL in 13s；`RealtimeLiveConnectionProbeTest.kt` 已不存在。
- 兩台 API37 AVD 的合成帳號 app 流程：AVD One 邀請、AVD Two 於 app 接受；UI 顯示分享預設關閉。
  後續 live WS grant/revoke cycle 由合成帳號透過 authenticated HTTPS API 驅動，AVD2 app 保持前景且 UI 顯示
  即時連線中；grant enable HTTP 200 後 AVD2 無手動刷新即收到位置 invalidation，顯示 AVD One 的
  `offline/unknown` 舊位置及約 26 分鐘前回報。User Two REST snapshot 為 HTTP 200、1 筆 `offline/unknown`。
  revoke HTTP 204 後 WS 使 Marker 自動移除；`GET /locations/friends/latest` HTTP 200、`items=0`。
  這是合成資料和 AVD 證據，不是實體裝置驗收；mock-location 驗證未放寬。
- Root `npm run contract-check` PASS：OpenAPI valid、custom discovery/auth-cookie/me/WS assertions
  PASS，56 Redocly operationId/tag-description warnings。兩台 API37 AVD 的 M2 軟體驗收 PASS；
  實體裝置驗收維持 BLOCKED（使用者確認沒有兩台實體手機，未宣稱實機 PASS）。
  使用者確認 Maps key restriction 指向 `dev.destinysoul.orbit` 與 debug keystore；全域 Gradle property 存在
  （只檢查 presence/長度 39，未輸出 key），`MAPS_API_KEY_CONFIGURED=true`。Google Maps SDK 實際 tiles
  已在 AVD0 與 AVD2 Orbit app 畫面載入；這不代表實體裝置驗收或其他機型效能驗收。
  M2 current_place 永遠 null，不執行 Place 判定；該功能留 M5。

### 2026-11-22 M1 AUTH-01 驗收結果

- AUTH-01 已完成：migration 002、PostgreSQL auth repository、Argon2id password/service、
  register/login/refresh/logout transport、invite-only registration policy、限流、
  OpenAPI、API/DB/BDD 文件與單元／整合測試已同步。
- 2026-11-22 22:10 final post-hardening execution:
  `wsl -d Ubuntu -- bash -lc 'docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests'`：exit 0。使用隔離 PostGIS 17.5 測試資料庫與隨機 schema；沒有連接或清除 `orbit-m0-check` serving database。
  - `TestAuthRepositoryRotationReplayLogoutIntegration` PASS（1.07s；驗證 PHC/hash-at-rest、role=user、兩次 token hash、rotation 固定 session expiry、replay/session revoke/最小化事件、logout/revision revoke、expired session/history/event cleanup）。
  - `TestDevicePrimaryAndSessionOwnershipConstraintsIntegration` PASS（0.25s；驗證 Android-only 平台、名稱長度、單一 active primary、session/device 複合 FK ownership）。
  - `TestInstanceMigrationPersistenceIntegration` PASS（0.14s；migration 002 rollback 保留 M0 identity，down 001 可回退）。
  - `TestAuthHTTPPostgresIntegration` PASS（0.80s；register role injection 400、大小寫 email duplicate 409、register/login/rotation/replay 401/revocation、logout 缺 bearer 401/有效登出 204/再次使用 401、每個 response no-store、日誌不含 email/password/token）。
  - 各套件 `internal/auth`、`internal/config`、`internal/storage/postgres`、`internal/transport/http` PASS；測試 DB 與 container 正常停止。PostgreSQL log 中預期的 unique/FK/單例負向測試錯誤不是測試失敗。Compose 顯示 buildx 未安裝警告，使用 classic builder 成功。
- 本機 backend `go test -v ./...`、`go vet ./...`、`go build ./cmd/...` 均 exit 0；本機未設定 `ORBIT_TEST_DATABASE_URL` 的 DB cases SKIP，但不作為整合通過證據；整合證據來自上方實際 WSL 執行。
- `npm test` exit 0（Vitest 7/7，加 GPL/token checks）；`npm run contract-check` exit 0（Redocly valid，55 個既有 operationId/tag-description warnings；discovery positive/negative/no-store、WS schema checks PASS）；`npm run lint`、`npm run build` exit 0。生產 Console bundle 為 `index-JgQBPeAp.js`。
- 曾出現 compile error `cannot use iterations (variable of type int) as uint32 value in argument to argon2.IDKey`，明確轉型後 Go 測試通過；不隱藏原失敗。
- 已更新 OpenAPI、`docs/04-api-contract.md`、`docs/16-database-spec.md`、`docs/20-test-cases.md`、README、CHANGELOG、backlog。`AUTH-01` checkbox 已可勾選；只推進到 AUTH-02，不代表 M1 或三端認證已完成。

### 2026-11-22 M1 AUTH-02 驗收結果

- Android build 的首次重跑因未在該 shell 設定 `ANDROID_HOME` 失敗（`SDK location not found`）；設定使用者既有 SDK 的 `ANDROID_HOME` / `ANDROID_SDK_ROOT` 後重跑成功。新增 HTTP protocol instrumentation 時曾因錯誤命名參數 `responseCode` 編譯失敗，改為 `statusCode` 後通過；失敗沒有被隱去。
- 在 `android/` PowerShell 設定 `$env:ANDROID_HOME='C:\Users\EarthlyEric6\AppData\Local\Android\Sdk'; $env:ANDROID_SDK_ROOT=$env:ANDROID_HOME`，再執行 `.\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`：**BUILD SUCCESSFUL in 14s**，81 actionable tasks（2 executed、79 up-to-date）。API 37.0 `Orbit_API37_0(AVD) - 17` XML 報告 `tests=9 failures=0 errors=0 skipped=0`。涵蓋無伺服器時隱藏登入欄位、Keystore ciphertext/scope/清除、AuthLoginPage login→profile→logout/expired cleanup，以及真實 `HttpAuthRemote` 的 prefix URL、JSON body、Bearer、no-store、401/429/redirect/no-content 對應；protocol test 使用 recording connection，不連外。
- Android unit XML：`AuthRepositoryTest` 8、`HttpAuthRemoteTest` 2；成功。另有 9 個 connected tests（Bootstrap 2、Keystore 2、HTTP protocol 3、login page 2）。測試使用合成帳號／假遠端或 recording connection；不代表實際 Android ↔ Orbit Server TLS 連線。
- 同步驗證 `GET /api/v1/me`：`npm run contract-check` exit 0，OpenAPI valid，55 個既有 operationId/tag-description warnings；discovery、authenticated `/me` schema/no-store 與 WS schema 檢查 PASS。`scripts/check-contracts.mjs` 對 `/me` security、`UserProfile` response 與 no-store 有斷言。
- WSL final rerun 執行 `wsl -d Ubuntu -- bash -lc 'docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests'` exit 0；PostGIS 17.5 隔離 test DB，無 serving DB/volume/公開 port。`TestAuthRepositoryRotationReplayLogoutIntegration` PASS（3.47s）、`TestDevicePrimaryAndSessionOwnershipConstraintsIntegration` PASS（0.47s）、`TestInstanceMigrationPersistenceIntegration` PASS（0.41s）、`TestAuthHTTPPostgresIntegration` PASS（3.50s，包含 authenticated `/me` profile id/role、不回 email）。auth/config/storage/http package suites PASS，test DB 正常停止；預期 duplicate email/platform/name/primary/FK/singleton SQL errors 是負向 assertion。Compose buildx 未安裝警告，classic builder 成功。
- 本機 portable Go executable `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-tools\go\bin\go.exe` 執行 `go test -v ./...`、`go vet ./...`、`go build ./cmd/...` 均 exit 0；本機未設 `ORBIT_TEST_DATABASE_URL` 的四個 DB cases SKIP，不作整合證據，整合 PASS 來自上方 WSL run。直接呼叫 `go` 因不在 PATH 失敗，改用已下載且 hash 驗證的 portable executable。
- final rerun 的 `npm test`、`npm run contract-check`、`npm run lint`、`npm run build` 均 exit 0；Vitest 7/7、GPL/token 檢查通過，TypeScript strict，Vite production build 成功，contract 警告數仍為原有 55。
- AUTH-02 的登入/登出/refresh/session-expired repository、Keystore AES-GCM store、Compose UI、HTTP contract client 已實作並驗收。當時的 `MainActivity` server context 保持 null 並明示需先設定 server；SERVER-01 現已提供本機 profile CRUD/selector/discovery/TLS workflow。仍沒有 live device-to-server E2E。
- Android Manifest 僅有 INTERNET；沒有 location 權限，cleartext 仍禁止、backup 仍停用。AUTH-02 完成不表示 Server isolation、RBAC、Console MFA、好友分享或位置功能完成。

### 2026-11-23 M1 SERVER-01 CS-02 驗收結果

- SERVER-01 自動化與 CS-02 手動驗收均通過。沒有新增 Server API 或 server-side profile table。Preferences DataStore 只保存本機 profile metadata，沒有帳密/token；本機 default 只是使用者偏好，重啟 process 後必須重新測試 discovery 才能登入。
- `android/` 使用既有 Android SDK（未下載 SDK/image）執行：
  `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`，exit 0，
  **BUILD SUCCESSFUL in 59s**，81 tasks（20 executed、61 up-to-date），沒有 Kotlin warning。
- API 37.0 AVD `Orbit_API37_0(AVD) - 17` 報告
  `android/app/build/outputs/androidTest-results/connected/debug/TEST-Orbit_API37_0(AVD) - 17-_app-.xml`：
  tests=22、failures=0、errors=0、skipped=0。涵蓋 server selector CRUD/default、HTTP profile UI rejection、
  離線 profile login gating、
  TLS failure 不降級／不能登入、compatible discovery prefix/no-store/redirect/schema/timeout/cancellation、
  DataStore reopen 與 unknown credential field 拒絕，以及明確 Instance identity confirmation。
- JVM `ServerProfileRepositoryTest` XML：tests=8、failures=0、errors=0、skipped=0；包含 edit 後 stale
  identity confirmation 拒絕、altered discovery 不能 mint profile、只接受當次實際 discovery proof、
  failed TLS retest 立即清除登入驗證。Repository 的 `pendingIdentityChanges` 一次性綁定 base URL、
  舊 Instance ID 和完整 discovery 結果。
- CS-02 使用專用 `orbit-cs02-20261123` Compose project：registration disabled、隨機 DB password、
  no host-published Caddy port，僅透過使用者授權的短期 Cloudflare Quick Tunnel 暴露 synthetic
  public discovery。真實 API37 AVD 新增 `https://<temporary-host>/orbit` profile；App 顯示
  `連線成功，Orbit Server 身分與 API 相容。`，選用後 login page 顯示正確 server context。
  未輸入帳密、未建立使用者、未送出位置。
- Windows `curl.exe` 對 `https://<temporary-host>/orbit/.well-known/orbit` 收到 HTTP 200、
  `Cache-Control: no-store`，JSON 僅含規格的六個公開欄位；`/redirect/.well-known/orbit`
  回 HTTP 302、`Location: https://example.com/.well-known/orbit`。Android App 實際測試 redirect
  profile 後顯示「伺服器重新導向已拒絕；請直接輸入 HTTPS 入口。」且登入停用。
- 真實 AVD 對 `https://self-signed.badssl.com` 顯示「TLS 憑證驗證失敗；不會忽略或降級安全連線。」
  且登入停用。未加入 trust-all 或憑證略過。測試時發現 Gboard 會把 `http://` URI 自動修正成
  `https://`，可能遮蔽輸入測試；已對 Base URL 欄位設 `autoCorrectEnabled = false`，補上 UI regression
  test。更新後 AVD 上可見輸入仍為 `http://...`；儲存顯示「請檢查顯示名稱與 HTTPS Base URL。」，
  欄位保留且 profile 未儲存。
- 手動測試後執行專案限定的 `docker compose -p orbit-cs02-20261123 ... down`，該 project
  containers/networks 全數移除；`docker ps --filter name=orbit-cs02-20261123` 無輸出；再 curl
  temporary URL 回 HTTP 530，確認 Quick Tunnel 已失效。只刪除本次建立的三個 project volumes
  (`caddy_config`, `caddy_data`, `postgres_data`) 與含隨機 DB password 的專用 temp config；
  驗證 volume filter 無輸出、`temp_files_removed`。其他 Compose project 未停止或變更。
- Android Gradle 第一次呼叫因 shell 未設定 SDK path 失敗（`SDK location not found`）；接著明確設定
  `$env:ANDROID_HOME='C:\Users\EarthlyEric6\AppData\Local\Android\Sdk'`、
  `$env:ANDROID_SDK_ROOT=$env:ANDROID_HOME` 後重跑上述完整命令成功。此 initial failure 未隱去。
- 最新 `npm test` exit 0（GPL/token checks、Vitest 7/7）；`npm run contract-check` exit 0
  （Redocly valid、55 個既有 operationId/tag-description warnings、discovery/`/me`/WS 斷言通過）；
  `npm run lint`、`npm run build` exit 0。SERVER-01 沒有 OpenAPI/API schema 變更。
- `docs/06-android-app.md`、`docs/20-test-cases.md`、README、CHANGELOG、backlog 與本進度檔同步。
  SERVER-01 已完成；目前僅推進至下一個 M1 項目 SERVER-02。Server switching 後 token/WS/GPS
  queue/cache 隔離尚未實作，亦不新增定位／WebSocket 權限。

### 2026-11-23 M1 SERVER-02 acceptance — PASS（ADR 0010 現存資源範圍）

- 實作不同、已驗證 `instance_id` profile 的明確確認；Cancel 留在原設定，Confirm 才切換。
  離開登入頁時取消舊 Instance 的認證 coroutine/HTTP connection、清除登入頁記憶體帳密與 session UI；
  remote/repository generation guard 防止延遲回應被儲存。HTTP cancellation 依完整 Instance/base URL
  context 隔離。
- 依 `docs/24-custom-servers.md:26` 的 fresh-login 要求，切至不同 Instance 前先清除目標
  Instance+base URL 的本機 active session；Keystore 清除失敗顯示 SecureStorageUnavailable 並且不 restore。
  同一 Instance 不強迫重新登入。token 仍依 instance/base URL/user/device 隔離，A 的 session 不傳至 B。
- 加入 `freshLoginFailsClosedWhenTargetSessionCannotBeRead` 後的上一個完整 Android run 在 `android/` 設定現有 SDK：
  `$env:ANDROID_HOME='C:\Users\EarthlyEric6\AppData\Local\Android\Sdk'; $env:ANDROID_SDK_ROOT=$env:ANDROID_HOME`
  後執行 `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`，
  exit 0，**BUILD SUCCESSFUL in 2m34s**，81 tasks（6 executed、75 up-to-date）。
  API37 `Orbit_API37_0(AVD) - 17` XML `android/app/build/outputs/androidTest-results/connected/debug/TEST-Orbit_API37_0(AVD) - 17-_app-.xml`
  為 tests=26、failures=0、errors=0、skipped=0；suite totals：Bootstrap 2、Keystore 2、
  HTTP protocol 4、profile store 2、discovery 6、AuthLoginPage 4、ServerProfilesPage 6。
  JVM XML：`AuthRepositoryTest` 11、
  `HttpAuthRemoteTest` 2、`ServerProfileRepositoryTest` 8、`ServerUrlTest` 2、`DesignTest` 1；
  共 24，failures/errors/skipped 皆 0。涵蓋取消 A in-flight login、late token 不落盤、只取消目標
  Instance、跨服確認 Cancel/Confirm、跨服時清除舊 B token 而保留 A、忙碌登入可取消、Keystore/UI、
  既有 SERVER-01 selector/discovery/TLS 等。
- 實作期間實際出現並修正的失敗未隱去：AuthRepository 少 `}` 編譯錯；fake `HttpURLConnection`
  少 `connect()`、profile test 用錯 lambda 變數；scope 測試 fake profile 留在 B 造成 A restore
  `SessionExpired`；UI 比對整個 profile 因 `lastConnectedAtMillis` 更新失敗，改只檢查 profile/instance ID。
  fresh-login 後另一次完整測試因 async profile save 尚未發布「測試連線」節點失敗；加 bounded
  `waitUntil(5_000)` 後 focused TLS test 1/1 通過，再跑完整 suite 26/26 通過。
- 最新 root 驗證各 exit 0：`npm test`（GPL/token checks、Vitest 7/7）；
  `npm run contract-check`（OpenAPI valid，55 個既有 operationId/tag-description warnings；
  discovery、`/me`、WS schema checks PASS）；`npm run lint`（tokens/strict TypeScript）；
  `npm run build`（Vite 8.3.8，`index-JgQBPeAp.js`）。
- 之後新增 `AuthLoginPageTest.freshLoginStorageReadFailureBlocksRestoreAndShowsError`，驗證 target session
  讀取失敗時 UI 顯示安全憑證儲存錯誤、不呼叫 `/me` restore，舊密文不被誤稱為已清除。
  Focused command `& .\gradlew.bat :app:connectedDebugAndroidTest
  '-Pandroid.testInstrumentationRunnerArguments.class=dev.orbit.selfhosted.feature.auth.AuthLoginPageTest#freshLoginStorageReadFailureBlocksRestoreAndShowsError'`
  exit 0、API37 1/1。包含此測試的完整 Android rerun 結果見下條，不能將 focused pass 當作全套驗收。
- 隨後完整 Android command `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`
  exit 1（BUILD FAILED in 2m15s），API37 instrumentation `Starting 27 tests` 後 AVD system service 崩潰；
  Gradle 只收到 2/27 結果、其中 Bootstrap navigation 被 framework error 標記失敗並報
  `INSTRUMENTATION_ABORTED: System has crashed`，不是 app assertion。原始錯誤為
  `Shell command failed (20): am get-current-user` / `cmd: Can't find service: activity`，
  後續也無法卸載 instrumentation APK。`adb logcat -b crash -d` 記錄多個
  `DeadSystemException: The system died`（SystemUI、phone、GMS）；之後檢查
  `sys.boot_completed=1` 且 `service check activity/package` 回 found，AVD 已自動恢復。
  本次 exit 1 明確保留，之後對同一 AVD 執行 `adb reboot`（未 wipe / 未刪除測試資料），確認
  `sys.boot_completed=1`、Activity/Package services found 後重跑完整 suite。
- 恢復後完整 Android command `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`
  exit 0，**BUILD SUCCESSFUL in 3m9s**，81 tasks（2 executed、79 up-to-date）。API37
  `android/app/build/outputs/androidTest-results/connected/debug/TEST-Orbit_API37_0(AVD) - 17-_app-.xml`
  root totals tests=27、failures=0、errors=0、skipped=0；JVM XML suites `AuthRepositoryTest` 11、
  `HttpAuthRemoteTest` 2、`ServerProfileRepositoryTest` 8、`ServerUrlTest` 2、`DesignTest` 1，
  totals tests=24、failures=0、errors=0、skipped=0。這是含
  `freshLoginStorageReadFailureBlocksRestoreAndShowsError` 的完整重跑；不覆蓋/隱去先前 AVD
  infrastructure failure。
- `docs/06-android-app.md` 與 `docs/20-test-cases.md` 明示 Android 尚未實作 WebSocket、GPS 上傳佇列、
  Realm/Room 位置 cache 或 Marker，不宣稱已清除不存在的資源。依使用者核准的 ADR 0010，
  CS-04 未通過、未豁免；queue/一般 Marker isolation gate 隨 M2 導入，Place icon/cache gate 隨 M5 導入。
  M1 SERVER-02 僅驗收目前存在的 Instance/auth/session/UI state；不新增 M2/M5 功能。使用者
  依序核准 ADR 0010 的 phase boundary，並另行授權只含合成帳號的短期隔離 auth Quick Tunnel。
- **CS-01 / CS-05 live manual evidence（2026-11-23）**：建立專用雙 Instance Compose project
  `orbit-cs01-auth-20261123`（兩個獨立 PostGIS DB、Redis、API、Caddy；無 host-published port），
  只將 allow-list 路徑經 Cloudflare Quick Tunnel 暫時公開。A/B 各用相同合成帳號 seed；完成 seed
  後將 registration 設為 disabled，A/B 重複註冊均 HTTP 403、各自 users count=1，公開 registration
  route HTTP 404。公開 HTTPS discovery A/B 均 HTTP 200、`Cache-Control: no-store`、符合六欄位 schema，
  Instance UUID 不同。API37 AVD 兩個 profile 均顯示 discovery success；相同合成身份分別在 A/B 登入
  成功。A→B、B→A 確認 dialog 均顯示兩側名稱／UUID；Confirm 後為 SignedOut 空登入表單，手動重新登入
  成功，沒有沿用另一 Instance 的登入狀態。
- **CS-05 same-URL identity replacement**：測試期間只把隔離 Caddy `/a` upstream 從 API A 改到 API B，
  保持 profile URL 不變；公開 discovery 回報 B UUID。真實 AVD 對舊 A profile 顯示
  `伺服器身分已變更` 與舊／新 UUID；確認只建立 `CS01_A (new instance)` profile，不轉移舊憑證。
  使用該 profile 時再確認切換，出現空登入表單，需重新登入。恢復 `/a` upstream 後 curl 證實 A UUID
  回復、B UUID 未變。
- **CS-06 offline profile guard**：AVD 關閉 Wi-Fi／行動網路後 `Active default network: none`；新增
  `https://offline.invalid` profile 時 App 明示尚未通過連線測試，profile row `尚未成功測試連線`，
  `使用此伺服器登入` UI node `enabled=false`。測試 profile 已刪除；恢復 airplane mode=0、
  Wi-Fi enabled、default network=104。
- 手動期間曾有一次 AVD 輸入欄位焦點錯誤，App 顯示 `帳號或密碼錯誤。`；以直接聚焦密碼欄重輸後，
  A/B API login probe（僅 email/password schema）均 HTTP 200，App A/B 登入均成功。第一個 API probe
  額外帶 `device_id` 被 strict JSON decoder 拒絕 HTTP 400；修正為契約欄位後通過。上述錯誤均未隱去，
  未將合成帳密或 token 寫入一般輸出／文件。
- **cleanup**：Cloudflare tunnel 停止後 URL 回 HTTP 530；只執行隔離 project
  `docker compose ... --profile tunnel down --volumes --remove-orphans`，其 containers、兩個 DB volumes、
  networks 均移除。專用 WSL temp（含 mode-600 `.env`）與測試 UI/XML/screenshot 檔案移除；驗證
  project filter 無 containers/volumes/networks、temp path 不存在。既有 `orbit-m0-check` 五個
  containers 仍為 Up；未停止或更動。
- 同步 README、CHANGELOG、backlog、Android/test-case/progress 文件後再次執行 root checks：
  `npm test` exit 0（官方 GPL/metadata/OpenAPI/README checks、token checks、Vitest 7/7）；
  `npm run contract-check` exit 0（OpenAPI valid、55 個既有 operationId/tag-description warnings，
  discovery/`/me`/WS assertions PASS）；`npm run lint` exit 0（token drift、Console strict TypeScript）；
  `npm run build` exit 0（Vite 8.3.8，`index-JgQBPeAp.js`）。
- **CS-04 未通過、未豁免**：GPS queue、WebSocket、location cache、Marker 尚不存在。依 ADR 0010，
  queue/一般 Marker isolation 為 M2 gate，Place icon/cache 為 M5 gate；後續資源加入時須補自動化與手動驗收。
  本次不新增 M2/M5 功能，無 REST/OpenAPI/WS 契約變更。SERVER-02 僅在此 M1 現存資源範圍 PASS；
  當時下一項依 backlog 為 SERVER-03；該項後續已按序完成，M1 整體仍 IN_PROGRESS。

### 2026-11-23 M1 SERVER-03 acceptance — PASS

- `HttpOrbitServerDiscoveryClient` 將 `api_versions` 不含 App 支援版本回報為
  `DiscoveryCheck.Incompatible(UNSUPPORTED_API_VERSION)`；`ServerProfilesPage` 顯示
  `伺服器不支援此 App 的 API 版本。`。新增 API37 instrumentation
  `unsupportedApiVersionIsVisibleAndNeverEnablesLogin`，確認錯誤可見、Use-for-login disabled、
  callback 未呼叫且 repository `authContext` 為 null。Focused 測試 exit 0，1/1。
- 完整 Android command 首次受 120 秒工具 timeout 終止於 24/28（0 failures 已回報，exit 143）；
  以 300 秒 timeout 重跑 `& .\gradlew.bat assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`
  exit 0，**BUILD SUCCESSFUL in 2m24s**，81 tasks（2 executed、79 up-to-date）。
  API37 connected XML root tests=28、failures=0、errors=0、skipped=0；JVM XML root tests=24、
  failures=0、errors=0、skipped=0。XML 含 `unsupportedApiVersionIsVisibleAndNeverEnablesLogin`
  （`ServerProfilesPageTest`，5.887s）。第一次 timeout 保留為工具 timeout，不冒稱測試失敗或隱藏。
- **CS-03 live incompatible-version UI（2026-11-23）**：使用者明確授權的短期靜態 Quick Tunnel 僅有
  Caddy 與 cloudflared，沒有 auth/registration/location route、host-published port 或帳號。Discovery
  HTTPS 回 HTTP 200、`Cache-Control: no-store`、`api_versions=[99]` 及其餘五個契約欄位；
  auth/root route HTTP 404。API37 AVD 真實 App 的 `CS03_incompatible` profile 顯示
  `伺服器不支援此 App 的 API 版本。`、仍為「尚未成功測試連線」，「使用此伺服器登入」UI node
  `enabled=false`。只刪除該本機 profile；隔離 Compose project/tunnel 停止後 endpoint 回 HTTP 530，
  專用 temp config 已移除。
- 既有 live evidence 配合本次結果滿足 SERVER-03：prefix discovery/login 見 SERVER-02 CS-01，
  TLS、cross-origin redirect、HTTP 見 SERVER-01 CS-02，offline profile guard 見 SERVER-02 CS-06；
  本次補齊不相容版本實機 UI。沒有 API/OpenAPI/WS schema 變更，無 production credentials/data/location。
- Root checks after docs sync：`npm test`、`npm run contract-check`、`npm run lint`、`npm run build`
  均 exit 0；Vitest 7/7、OpenAPI valid（55 個既有 warnings）、strict TypeScript、Vite 8.3.8 build。
- **下一項依序為 RBAC-02**；M1 其餘 RBAC/FRIEND/SHARE/ADMIN 尚未完成，沒有開始後續 milestone。

## M0 歷史結案與舊阻礙紀錄

### 2026-11-22 21:02 M0 結案與 CI 邊界更正（最新）

- 使用者指出無需為本機開發先執行遠端 CI。重新核對 BOOT-07 與品質文件：
  要求建立 CI，並未要求必須發布 repository 或提供遠端 run 才能完成設定。
  ADR 0006 記錄這項更正；不是將未執行的 CI 當成 PASS。
- `actionlint` 1.7.7 由 Go 1.27.4 建置至 Temp/opencode 工具目錄；
  `.github/workflows/ci.yaml` 靜態驗證 exit 0，未回報錯誤。
  workflow 加入相同固定版本工具，供日後執行時檢查自身設定。
- 最終以 workflow 同款 `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.7 .github/workflows/ci.yaml`
  驗證新增自我檢查步驟，exit 0，`PASS: actionlint v1.7.7, workflow including self-validation step`。
  初次刻意設 `GOPROXY=off` 的呼叫 exit 1：
  `loading deprecation for github.com/rhysd/actionlint: module lookup disabled by GOPROXY=off`；
  改回正常 Go proxy 後才通過。該 go run 啟動方式不是保證離線可用，未隱藏失敗。
- 同次 `node scripts/check-license.mjs` exit 0；backlog 一致性斷言確認 BOOT-01..09
  已記錄完成、AUTH-01 仍未開始（exit 0）。此斷言只驗證紀錄一致，不代替各項測試。
- 本機三端 build/lint/unit、Android API37 UI/install、PostGIS integration、
  Compose／瀏覽器 health、discovery persistence／prefix、tokens、契約與
  依賴／機密掃描的實際證據已分節記錄，無需重跑已完成切片。
- 使用者已指定 `EarthlyEric/orbit`，`origin` 為
  `https://github.com/EarthlyEric/orbit.git`（fetch/push URL 檢查符合）。
  尚未 commit／push，未觸發 CI；不將 repository 名稱視為推送授權。
- **目前沒有必須由遠端 CI 解決的 M0 交付阻礙。**M0 結束，依 GOAL.md
  停在里程碑邊界，不開始 AUTH-01 或任何 M1 功能。
- **明確待驗證／風險**：遠端 GitHub Actions 的 action、runner／下載環境、
  Linux race job 與整體 run 尚未實跑；不能宣稱它們通過。正式發行前仍需
  第三方 notices／對應原始碼與 Redis 適用授權情境審查。

### 2026-11-22 20:36 GPL 決策與 BOOT-01 驗證（歷史）

- 使用者明確指定 GPL 3.0，採 `GPL-3.0-only`，不自動加入「或未來版本」。
  新增根 LICENSE 與 ADR 0005；同步 README、npm workspace metadata／lockfile、
  OpenAPI `info.license.identifier`，移除先前因未決而停用的 Redocly info-license 規則。
- Python 與 `https://www.gnu.org/licenses/gpl-3.0.txt` 比對，LF 正規化後全文完全相同，
  exit 0；SHA256 `3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986`。
  新增離線 `scripts/check-license.mjs` 固定該全文 checksum，檢查 SPDX／lockfile／契約一致性，
  已接入 npm test。
- `npm install --package-lock-only --offline --ignore-scripts --no-audit --no-fund` exit 0；
  未更換第三方版本、未下載 SDK／映像。第三方仍保留各自授權。
- `npm test` exit 0：GPL checks、token 正反案例、7/7 Console UI tests 通過；
  `npm run lint`、`npm run build` 各 exit 0；`npm run contract-check` exit 0，
  55 個既有 operationId/tag-description warnings，discovery／WS schema checks 通過。
- `git init -b main` exit 0，建立本機 Git monorepo，未提交／未 push／未設定 remote；
  `git status --short` 僅列出未追蹤原始碼／規格目錄；`git remote -v` 無輸出。
- 當時誤將 BOOT-07 遠端 run 列為必要 blocker；此判斷已由上節與 ADR 0006
  更正。遠端實跑仍未發生，不虛構 CI 通過，也不擅自公開或推送程式碼。
- 第三方完整 notices、artifact SBOM／對應原始碼提供與 Redis 適用授權情境仍需在
  正式發行前完成審查；GPL 主程式選擇不代表它們已合規。這不是 M0 發行核准。

### 2026-11-22 依賴授權盤點（使用者追加檢查）

- 新增 `docs/27-dependency-license-audit.md`、`docs/license-audit/*.json` 與四個 inventory scripts。
- npm 153 entries／7 runtime MIT；Go 實際 runtime 11 modules 的 root LICENSE 為 MIT／BSD；
  Android offline inventory 371 entries／114 unique modules，父 POM 繼承後 missing declarations=0。
- 發現 Redis Server 7.4.7 RSALv2 OR SSPLv1、PostGIS GPL-2+／GEOS LGPL-2.1+、Alpine GPL／MPL、
  build-time Lightning CSS MPL-2.0、test-only JUnit EPL-1.0。**不是「全部無傳播授權」**。
- inventory 命令均 exit 0；未更改依賴、未讀取密碼、未下載 SDK/image、未把法律合規標成 PASS。
- 清單一致性斷言 exit 0；`npm test` 再跑 exit 0，7/7 UI tests 與 tokens 正反案例通過；兩個新增 Node inventory scripts syntax check exit 0。
- 盤點當時 BOOT-01 BLOCKED；其後使用者選定 GPL v3，BOOT-01 已於上節驗證完成。
  Redis 適用情境與正式發行 notices/source 義務仍需另外審查。

### 2026-11-22 19:32 復測啟動

- 使用者指定 WSL 與 Android Studio AVD；WSL Ubuntu 2 實際發現 Docker Engine 29.1.3、Compose 2.40.3 可用。先前「Windows 無 Docker command」不代表 WSL 無 Docker，本次不再以此作為阻礙。
- 啟動隔離 project `orbit-m0-check`，使用獨立 volume／隨機測試密碼（WSL 使用者 cache 下 0600 env，未提交）。完整 Compose up 結果待回報；未因發現 Docker 就提前視為部署通過。
- Android WHPX 加速可用；現有 API 37.0 16KB x86_64 system image。下載 Google command-line tools 並比對 repository checksum，新增 SDK `cmdline-tools/orbit-m0`（不覆蓋既有版本），以 avdmanager 建立 `Orbit_M0_API37` Pixel 7 AVD。
- 首次 portable avdmanager 無法辨識原 SDK：`Package path is not valid. Valid system image paths are: null`（exit 1）。工具放至 SDK cmdline-tools 後重建成功（exit 0）；啟動 emulator-5580 與 connectedDebugAndroidTest 復測，結果待回報。
- 新增 `infrastructure/compose.test.yaml`，migration 測試使用獨立 PostGIS testdb，無公開 port、無 persistent volume，不觸碰服務 DB。
- API 37 AVD 的 connectedDebugAndroidTest 實際完成但失敗（exit 1）：1 test/1 failure，`java.lang.NoSuchMethodException: android.hardware.input.InputManager.getInstance []`，發生於 Espresso.onIdle。此為尚未支援的 preview system image／測試框架組合，不能報 PASS；關閉該測試 emulator，改下載專案 compile/target SDK 對應的 API 35 Google APIs image 再測，不為通過 preview 強制引入 alpha 依賴。
- `compose.test.yaml` 靜態檢查 exit 0：YAML valid、無 host port／persistent DB volumes、internal network。這不是 DB integration 執行結果。
- 復測期間 gitleaks 雖回報 no leaks found/exit 0，但遇 Gradle cache `.lock` 讀取錯誤，該次掃描不視為完整無錯誤掃描；前次乾淨掃描證據另保留。

### 2026-11-22 19:43–19:55 已完成復測與新基線

- WSL `docker compose -p orbit-m0-check --env-file ~/.cache/orbit-m0-check/env -f infrastructure/compose.yaml up -d --wait` exit 0，db/redis/api/console/caddy 全部 healthy。
- 獨立 `compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests` exit 0；`TestInstanceMigrationPersistenceIntegration` 分別 PASS 1.75s、3.18s。真正驗證 up/up、重連同 ID、第二 singleton 拒絕、down/down/up 產生新 ID。未對服務 DB 做 destructive 測試。
- 真正暴露並修復 PostGIS 初始化 race：原 pg_isready 在暫時 Unix-socket init server 就回報 healthy，Go test 報 `connect: connection refused`（exit 1），初始服務 api unhealthy；改為 `pg_isready -h 127.0.0.1` 後等待最終 TCP server，重跑上述命令 exit 0。CI 同步修正。
- `ORBIT_SMOKE_STATE=<Temp/opencode/orbit-m0-instance> node scripts/smoke.mjs http://localhost/orbit/` 重啟 api 前後各 exit 0；同一 instance ID、六欄位、no-store、versions/auth、prefix bypass 拒絕、公開 readiness 404、敏感端點 404、Console HTML 均通過。
- Edge headless 載入真實 `http://localhost/orbit/console/`，DOM 文字 `Orbit Server 正在運行`，Node assert exit 0。第一個直接 GUI executable 呼叫無 stdout，不作證據；改 Start-Process -Wait/redirect 後取得 DOM。DOM 驗證命令首次引號錯誤 SyntaxError，修正後實際 assert 通過。
- `wsl -d Ubuntu -- bash -lc 'bash scripts/test-readiness.sh ~/.cache/orbit-m0-check/env'` exit 0：真實內部 ready 200 → 停止測試 Redis 後 503 → 恢復 Redis/全部 healthy 後 200。前次 inline shell quoting 與錯誤絕對 env 路徑各 exit 1，不計通過；使用專用 script 和實際 HOME 修正。
- 使用者禁止自行下載 SDK／映像後，未再下載。現有 platform 最終確認為 `android-36`、`android-37.0`；Build Tools 含 37.0.0。依指示用 API37.0 Google Play 16KB x86_64 建立 `Orbit_API37_0` Pixel7（avdmanager exit 0），啟動後 ADB `ro.build.version.sdk=37`。舊 `Orbit_M0_API37` 在建立前已不在 AVD 清單，未刪除其他資料或 SDK。
- 穩定測試依賴 Espresso3.7.0/runner1.7.0/ext-junit1.3.0 修正先前反射失敗：target36/AGP8.10.1 的 Gradle build/lint/unit/connected test **exit 0，BUILD SUCCESSFUL in 54s**；API37 AVD 上 1 項 BootstrapTest 導覽測試完成。這不代表 target37 已通過。
- 使用者再次明確指定 **App targetSdk=37**；ADR0004 記錄覆寫先前36基線。compile/target37、AGP9.1.1、已快取 Gradle9.5.1、built-in Kotlin/Compose2.2.10、Build Tools37.0.0；禁用 Gradle 自動下載 SDK。新組合驗證進行中。
- 發現 hash Router 的 skip link 會改 fragment 干擾路由，修正為 focus main 並 preventDefault；新增測試。`npm test` exit 0（7/7 + token 正反測試），`npm run lint`、`npm run build` 各 exit 0。
- target37/AGP9.1.1 首次 Gradle build 實際 FAIL（exit 1）：`:app:lintAnalyzeDebug` 的 `LiveDataCoreIssueRegistry-32b654e6cacc2c23..jar` 報 `java.nio.file.FileSystemException`，檔案被另一程序使用。未略過 lint；嘗試正常停止前次建立的 Gradle8.11.1 daemon 後重跑，結果待回報。

### 2026-11-22 19:57–19:59 最終 target37 驗證

- 正常停止前次 Gradle8.11.1 daemon（`1 Daemon stopped`），釋放舊 lint 快取鎖；沒有刪除快取、跳過 lint 或 suppress 錯誤。
- `android/gradlew.bat -p android assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`：**exit 0，BUILD SUCCESSFUL in 23s**，81 actionable tasks；新工具鏈 AGP9.1.1、Gradle9.5.1、built-in Kotlin2.2.10、compile/target37、既有 Build Tools37.0.0。
- `android/app/build/outputs/androidTest-results/connected/debug/TEST-Orbit_API37_0(AVD) - 17-_app-.xml`：tests=1、failures=0、errors=0、skipped=0；BootstrapTest 實際驗證首頁 → 版本與隱私 → 返回。
- `aapt2 dump badging android/app/build/outputs/apk/debug/app-debug.apk`：compileSdkVersion=37、targetSdkVersion=37、minSdkVersion=26。`adb install -r` 回應 Success；`am start -W` 回應 Status ok，COLD launch 1639ms；`dumpsys package dev.orbit.selfhosted` 確認 minSdk26 targetSdk37。App 保留在新 AVD 上方便使用者查看。
- 最新 Console skip-link 修正重新 Docker build，`up -d --wait --no-build --pull never` exit 0，五服務 healthy。不是僅測舊 bundle。
- 當時未完成 BOOT-01 LICENSE 決策；現已由上節 GPL 選擇解決。
  BOOT-07 遠端 CI 仍未實跑，不得以本機通過宣稱 CI green，也不得進入 M1。

### 前次執行的歷史阻礙（以本次實測結果更新）

- Docker 不在 PATH，標準安裝位置也未找到；實際 Docker command exit 1。需要使用者提供可用 Docker Engine/Compose（可能需系統安裝與人工啟用），或可執行 Compose 的 Linux 環境。未擅自安裝系統服務。
- Go 已從 go.dev 下載 portable 1.27.4 至核准的 Temp/opencode/ 並驗證 SHA-256；未修改系統 PATH。
- PostgreSQL/PostGIS integration 缺 `ORBIT_TEST_DATABASE_URL`：`TestInstanceMigrationPersistenceIntegration` SKIP，不能視為持久化驗收通過。
- Android SDK 已驗證可建置，Java 21 + Gradle wrapper 8.11.1；wrapper 固定官方 distribution SHA256。`adb devices -l` 空清單；`emulator -list-avds` 無輸出。需要連接授權的 Android 裝置或提供 AVD，才能完成安裝／Navigation UI 驗收。
- LICENSE 未獲使用者指定；保留待決，不自行選定法律授權。
- 遠端 Git repository/CI 未配置；目前未初始化 Git、未提交、未宣稱遠端 CI 已綠。

## 安全與隱私驗證

- M0 歷史驗收未實作認證／位置／Place／WS；當時測試確認敏感路徑為 404。
- M1 AUTH-01 已新增認證路徑；Argon2id、token hash-at-rest、role injection rejection、
  logout/reuse 與 isolated PostGIS integration 已通過。
- M1 AUTH-02 Android auth repository、Keystore AES-GCM store、登入／登出／expired UI
  與 Android HTTP contract client 均有 API 37.0 instrumentation evidence；`/me` 另有
  isolated PostGIS HTTP integration 證據。SERVER-01 profile/selector/discovery 已有本機驗收，
  但沒有 live Android-to-server TLS E2E。
- 測試確認 discovery 六欄位、no-store，DB/Redis 故障回應不含內部錯誤；request query 不進 log。
- RBAC-01 Owner TOTP enrollment、MFA secret AES-256-GCM at-rest、one-active-Owner/MFA
  invariant 與 interactive CLI bootstrap 已有 Go/PostGIS/TTY evidence。RBAC-03 Owner/Admin
  Console MFA login、cookie session、User generic denial 已有 Go/PostGIS/Console 與 live Chrome
  DevTools evidence；RBAC-04 App step-up/elevation UI、role recheck、background/expiry lock
  通過 API37。RBAC-05 role mutation/Owner transfer API 已有 isolated PostGIS/HTTP PASS；
  ADMIN-02 aggregate API/Console Dashboard implementation 已有 PostGIS/HTTP 與 Console 自動測試證據；
  當時 live-browser acceptance pending。後續於 2026-11-25 完成 ADMIN-02/03/04 隔離最新版本
  Owner/Admin browser acceptance；Android admin pages、OPS/acceptance 仍待實作。
  ADR 0012 後續 User-denial gate 僅在相關 endpoint 引入時驗收，不宣稱已實作或豁免。
- SERVER-02 已有 Instance 確認、認證請求取消、target session 清除等實作與 API37/unit 測試；
  依 ADR 0010，缺席的 WebSocket、GPS queue、位置 cache、Marker/Place 資源不作為 M1 PASS
  證據，也不宣稱已隔離/清除。CS-04 保留為 M2/M5 未來 gate，並非已通過或豁免。
  AUTH-02 token scope 包含 instance/base URL/user/device；SERVER-01 discovery 不等於
  SERVER-02 switch acceptance。
- Android 僅新增 AUTH-02 所需 INTERNET；沒有定位／背景定位權限；cleartext 禁止，backup false，
  並為 Android 12+ cloud backup/device transfer 明確 exclude 全部資料域。
- `gitleaks 8.28.0 dir . --redact --no-banner`：exit 0，`scanned ~6601376 bytes (6.60 MB)`，`no leaks found`；下載 ZIP 比對官方 checksums 後執行。

## Final Verification

### M0 Bootstrap baseline（歷史結果；不是 AUTH-01 證據）

### 2026-11-22 實際結果

| 指令 | exit code | 實際輸出／報告 |
|---|---:|---|
| `go test -v ./...`（backend） | 0 | TestLoad、TestDiscoveryPrefixContract（空 prefix、/orbit、/services/orbit）、TestHealthAndUnimplementedSensitiveEndpoints PASS；DB integration SKIP，非 PASS |
| `go vet ./...` / `go build ./cmd/...`（backend） | 各 0 | 無錯誤 |
| `npm test` | 0 | token drift 正反案例 PASS；Vitest `Tests 6 passed (6)` |
| `npm run lint` / `npm run build` | 各 0 | tsc strict、Vite production build 成功，`console/dist/` |
| `npm run contract-check` | 0 | Redocly valid，55 個既有 missing tag description/operationId warnings；discovery 正反 schema/no-store、WS compile/unknown event rejection PASS |
| `npm audit` | 0 | `found 0 vulnerabilities` |
| Gradle assembleDebug/assembleDebugAndroidTest/lintDebug/testDebugUnitTest | 0 | `BUILD SUCCESSFUL in 5s`，76 actionable tasks；`android/app/build/outputs/apk/debug/app-debug.apk` 與測試 APK 已產出 |
| Android unit XML | — | `android/app/build/test-results/testDebugUnitTest/TEST-dev.orbit.selfhosted.DesignTest.xml`：tests=1 failures=0 errors=0 |
| Android lint report | — | `android/app/build/reports/lint-results-debug.html` / `.xml`；0 errors；固定舊版依賴及缺少正式 icon 等 warnings，未視為零警告 |
| Gradle connectedDebugAndroidTest | 1 | `No connected devices!`，裝置驗收 BLOCKED |
| Docker Compose config | 1 | docker 無法識別，未執行 Compose up / migration integration / restart smoke |
| Caddy 2.10.2 adapt --validate | 0 | 空 prefix 與 `/services/orbit` 配置均有效；localhost HTTP 和格式 warnings；不是容器／TLS 或端對端驗收 |
| Node YAML parse | 0 | `.github/workflows/ci.yaml`、`infrastructure/compose.yaml` 語法有效；不代替 Docker config |
| Gitleaks dir scan | 0 | `no leaks found`，不是完整安全審查 |

### 已修復的真實失敗

- npm 首次依賴解析 ERESOLVE：plugin-react 5 不支援 Vite 8；依 ADR 改為 plugin-react 6.3.0，而非強制略過 peer dependencies。
- npm audit 初次回報 AJV/YAML moderate；升級並鎖定 ajv 8.20.0、yaml 2.9.1，再 audit 為 0。
- 新增 Console prefix 測試時 `expected '/health/live' to be '/services/orbit/health/live'`（5 pass/1 fail，npm test exit 1）。移除 health URL 對 dev BASE_URL 的依賴，從實際部署目錄解析；改 hash Router 保留 prefix；重跑 6/6 pass。
- Android 初次 `testDebugUnitTest NO-SOURCE` 不算單元測試通過；新增 DesignTest 後實際執行 1 項通過。
- Android lint 發現 backup extraction 規則缺失，補 cloud/device-transfer exclusions 後重新 build/lint 成功。

### M0 舊 blocker snapshot（已由後續結果更新）

本段保留 M0 早期的復測入口與 blocker 歷史；其中 Docker、PostGIS、裝置與 LICENSE 阻礙
後來均由上方 checkpoint 結果更新。**目前狀態以本文開頭與 checkpoint 表為準：M1 實作
及適用驗收已完成；M1-ACCEPT 的 location E2E 等待 M2 LOC-02，整體 M1 IN_PROGRESS。**

### 2026-11-26 OPS-01 Console bootstrap software checkpoint

- 已實作 `console/#/setup` 與 `/admin/bootstrap/status`、
  `/admin/bootstrap/challenge`、`/admin/bootstrap/complete`。Status 的同源 GET
  可沒有 Origin header；若有提供則必須 exact match。Challenge/complete 必須 exact
  `server_settings.console_origin` 與 `X-Orbit-Bootstrap-Token`，request schema 拒絕未知欄位，
  response `no-store`，complete 僅回 204 且不建立 session。
- `ORBIT_MFA_ENCRYPTION_KEY` 是唯一持久 MFA encryption key；TOTP seed 由既有
  AES-256-GCM 流程加密後寫入 PostgreSQL，raw seed 不進 environment、argv、URL、
  logs 或瀏覽器持久化。Console 只在 React memory 保留 bootstrap token、密碼、
  challenge 與一次性 `otpauth://` URI；`orbitctl owner init` 保留為 TTY fallback。
- 實際驗證：Pinned Go
  `C:\Users\EarthlyEric6\Codes\oysterwallet\.toolchains\go\go\bin\go.exe`
  執行 `go test ./... -count=1`、`go vet ./...`、`go build ./...` 均 exit 0；
  Console `npm test -- --run` 為 11 files/60 tests，`npm run lint`、`npm run build`
  exit 0；`npm run contract-check` exit 0，OpenAPI valid、42 項既有 Redocly
  warnings，bootstrap custom assertions PASS。
- 本 checkpoint 只代表 software slice；部署時的 TLS、bootstrap token/MFA key
  custody、restart recovery、production deployment 與 operator runbook 尚未驗收。
  OPS-01 整體仍為 IN_PROGRESS，下一個 backlog work 維持 OPS-01 operations。
