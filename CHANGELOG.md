# Changelog

- 2026-12-08：QR 裝置連結登入（ACCOUNT-06、ADR 0030 §6）。未登入的手機在登入頁選「用另一台
  裝置登入」會顯示 3 分鐘有效的 QR 與代碼；在已登入的手機「我的」→「連結新裝置」輸入代碼或用
  相機掃描並確認後，新手機自動取得自己的登入，不需輸入或變更密碼。QR 被拍走也無法登入（領取
  需要只留在新手機的另一組秘密）；核准端登出、密碼重設或停權會讓尚未完成的連結失效；密碼重設後
  24 小時內不能核准。新增 `POST /auth/device-links`、`/auth/device-links/claim`、
  `/me/device-links/approve`，migration 023 與 `auth.device_link.approved` 稽核（Console／App
  顯示「使用者核准新裝置登入」）。
- 2026-12-08：密碼重設後保護（ACCOUNT-05、ADR 0030 §5）。復原碼、管理員重設碼與
  `orbitctl owner reset-password` 重設後：舊登入得到 401 `SESSION_REVOKED`，App 登入頁顯示
  重設時間與「非本人請聯絡管理員」；本人與分享給此帳號的好友收到通知（不含位置），好友可一鍵
  停止分享，管理員重設造成的暫停可用新的 `POST /sharing/grants/{viewer_id}/resume` 恢復；
  24 小時內不能發好友邀請、建立或修改分享、讀自己的歷史、改帳號名稱、重新產生復原碼或建立
  註冊邀請（403 `ACCOUNT_RECOVERY_COOLDOWN`）。migration 022。
- 2026-12-08：Owner 主機復原指令（ACCOUNT-04、ADR 0030 §4）。`orbitctl owner reset-password`
  在主機 TTY 重設 Owner 密碼；`orbitctl owner mfa reset` 以目前密碼與新驗證器重新綁定
  Owner MFA（先確認 `ORBIT_MFA_ENCRYPTION_KEY` 正確）。兩者只作用於 active Owner、
  撤銷 Owner 所有 App／Console 登入並寫 audit；Owner 仍沒有任何網路重設路徑。
  migration 021 新增 `auth.mfa_reset` audit action，Console 與 App 稽核頁顯示
  「Owner 於主機重新綁定 MFA」。
- 2026-12-08：管理員一次性密碼重設碼（ACCOUNT-03、ADR 0030 §3）。Owner 可為 Admin／User、
  Admin 可為 User 發出 30 分鐘、單次使用的重設碼（需近期 MFA、CSRF 與理由，寫 audit），
  Console 使用者頁與 App 管理區顯示本機產生的 `orbit://reset` QR、倒數與撤銷；
  使用者在登入頁「忘記密碼？」選「管理員重設碼」或掃 QR，以 `POST /auth/password-reset`
  設定新密碼。兌換後撤銷該帳號所有登入，且別人分享給該帳號的位置一律**暫停**，
  直到分享者重新儲存分享設定（好友頁顯示「已暫停」）。migration 020 新增
  `password_reset_codes`、`sharing_grants.pause_reason` 與兩個 audit action。
- 2026-12-08：自助復原碼（ACCOUNT-02、ADR 0030 §2）。註冊成功時回傳 10 組一次性
  復原碼（只存 SHA-256），Android 在進入 App 前強制顯示並要求確認已保存；`GET /me`
  新增 `recovery_codes_remaining`，「我的」頁可用目前密碼重新產生（舊碼立即失效）。
  新增 `POST /auth/recover`：用一組復原碼重設忘記的密碼，任何失敗一律
  `400 RECOVERY_FAILED`，成功後撤銷該帳號所有登入。migration 019 新增
  `account_recovery_codes` 與 `auth.recovery_codes.regenerated`、`auth.password_recovered`
  稽核事件（Console 稽核頁可顯示）。

- 2026-12-08：Android 帳號名稱確認畫面（ACCOUNT-01 完成）。由 email 遷移的帳號
  （`username_confirmed=false`）登入後先確認或更改系統產生的帳號名稱（需目前密碼），
  完成前不進地圖、不註冊推播；「我的」頁顯示 `@username`。

- 2026-12-08：帳號名稱取代 email（ACCOUNT-01、ADR 0030）。Server 不再收集 email；註冊、
  登入、Console 管理登入、Owner 首次安裝與 `orbitctl` 都改用 `username`（ASCII 3–32 字元、
  小寫正規化、保留字與他人 retired 名稱一律 409 `USERNAME_UNAVAILABLE`）。migration 018 以
  email local part 為既有帳號產生 username（撞名加 `-2`…），email 改為 nullable，新增
  `retired_usernames` 讓改名後的舊名永不給他人使用；一個版本內登入仍接受舊 email。新增
  `PUT /me/username`（需目前密碼，已確認帳號 30 天一次），`GET /me` 回傳 `username` 與
  `username_confirmed`。**破壞性變更**：API JSON 欄位 `email` 改名為 `username`，App、
  Console 與 Server 需同版更新（ADR 0028 本已要求同 build）。

- 2026-12-08：安全修補（ADR 0029）。登入節流表滿時改為淘汰最舊的未鎖定 bucket，
  不再拒絕所有新帳號，避免灌入大量 email 造成全站無法登入。`POST /auth/register` 在
  `invite_only` 下先以 `InvitationAvailable` 驗證邀請碼才雜湊密碼，且同時最多 1 個註冊
  佔用 Argon2，超出回 429 `RATE_LIMITED`（OpenAPI 已同步）。UnifiedPush 投遞改用
  `push.NewDeliveryHTTPClient`：撥號時拒絕 loopback／私有／link-local／ULA 等非公開位址、
  不跟隨重新導向、不使用環境 proxy，並設定逾時，以防止推播 endpoint 造成的 SSRF。

- 2026-12-08：Release CI 與建置版本識別（ADR 0028）。新增 `.github/workflows/release.yaml`：
  發布 `vX.Y.Z` GitHub release 時建置已簽章 APK（附加到該 release）與 `orbit-api`、
  `orbit-console`、`orbit-backup-job` 映像（`X.Y.Z`、`latest`、`sha-*`）。App「關於」與
  Console 側欄／公開頁尾顯示 `X.Y.Z-release`、`<最新正式版>-nightly-<短 sha>` 或
  `<最新正式版>-debug`。Discovery 新增 `build_channel`、`build_commit`；release/nightly
  的 App 與 Console 只在 Server 為相同 channel 與 commit 時連線（Android
  `BUILD_MISMATCH`、Console 版本不一致畫面），本地 debug 建置略過。新增 `VERSION`
  （尚無正式版時的基準版本）與 `scripts/ci-build-identity.sh`、`scripts/build-info.mjs`。

- 2026-12-08：Cloudflare Tunnel 成為預設部署方式（ADR 0026）。新增
  `infrastructure/compose.tunnel.yaml`：digest-pinned `cloudflared` 只在 `edge` network，
  Caddy 不再發布 host ports，改以 `:80` 在內部提供服務並保留所有安全標頭。主機不需開放
  對內連接埠。TLS 於 Cloudflare 邊緣終止，Cloudflare 可看到傳輸中的內容，`DEPLOY.md`
  已揭露並保留 Caddy 直接 TLS 模式。新增 `scripts/test-tunnel-compose.sh`（CI、
  `make security-test`）。`.env.example` 的 `ORBIT_SITE` 預設改為空白。

- 2026-11-28：Server 一般設定改由 PostgreSQL `server_settings` 保存並於啟動時驗證；
  Console origin、registration mode、Map style、history/geofence policy 與 UnifiedPush
  subscriber/public key 不再需要逐項放入環境變數。VAPID private key、資料庫／Redis
  credentials、MFA 與 bootstrap/backup secrets 仍由 secret env 管理。缺少必要設定時
  Server fail-closed。

- 2026-11-28：Android 背景位置回報加入本機節流策略。
  前景維持約 5 秒採樣；背景改為約 30 秒且需移動 25m 才上傳；靜止最多每 5 分鐘
  回報一次。仍使用使用者明確啟用的 Foreground Location Service，未使用 MQTT，
  也不以 UnifiedPush 傳送座標。

- 2026-11-27：UnifiedPush-compatible server-side push slice。
  將 UnifiedPush 定為 Orbit 唯一且必要的推送 provider；subscriber/VAPID
  configuration validation、RFC8291 Web Push
  adapter boundary、交易成功後的 best-effort notification dispatch，以及 aggregate
  `failed_5m` health。推播 payload 僅含 opaque `notification_id`，失敗不影響 Inbox、
  WebSocket、分享撤銷或 SOS 語意；subscription migration、Android Connector lifecycle
  與 live delivery 仍受外部 provider credentials 限制；缺少設定時 Server
  fail-closed，不能宣稱已送達。

- 2026-11-27：接受 ADR 0024，UnifiedPush 是唯一且必要的 provider；缺少部署設定時
  Server fail-closed。推播只攜帶 opaque `notification_id`，App 收到後重新向 Orbit
  驗權讀取 Inbox；不把座標、Place、訊息內容或 token 放入 payload。後續 PUSH-01
  軟體已加入 queue、Android registration/ACK 與 cleanup 測試，但 live delivery
  仍是 `BLOCKED_EXTERNAL_PROVIDER`。

- 2026-11-27：透過已指向的 Cloudflare tunnel 完成
  `https://orbit.destinysoul.xyz` synthetic live-origin smoke test。
  Discovery/health/Console、User auth、Owner/Admin password + MFA、RBAC、realtime
  ticket、WebSocket `session.ready` 均成功；primary device location ingest 回 202，
  開啟分享時 viewer latest 有 1 筆，撤銷後立即為 0 筆。未輸出 credentials、tokens 或
  精確座標；此證據不關閉 OPS-01 的 production backup、off-site、key custody、restore
  與 external push 限制。

- 2026-11-27：Android 登入後 UI/UX 改為地圖優先資訊架構。
  首次登入／恢復 session 直接進入 Google 地圖首頁；選單改為個人／Server 卡片與分組功能列，
  Map/Home 改為地圖、回報／重新整理、選中人物卡、橫向好友卡及 History／Places／Safety／
  Devices 快捷動作。全 App root 套用 safe drawing insets，避免狀態列與導航列遮住內容。
  地圖資料流揭露、Place freshness、撤權即時隱藏與 snapshot revision guard 均維持不變。
  靜態 compile/JVM/AndroidTest compile/lint 通過；地圖優先 connected suite 88/88、
  強制 Server setup focused suite 8/8 通過。最終整套 connected rerun 與實體裝置仍另列驗收。

- 2026-11-27：Android 無可選 Server 時強制完成設定；動態註冊邀請設計定案。
  若沒有通過 TLS/discovery 的 Server，管理 sheet 會直接開啟且不可略過，登入保持停用。
  ADR 0023 定義 `invite_only|open|disabled`、逐使用者 `can_invite_users`、hash-only
  一次性邀請、`orbit://invite` 與本機 QR 的安全邊界。動態邀請 DB/API/Android/Console
  vertical slice 尚未實作；後續已移除 production 的
  `ORBIT_REGISTRATION_INVITE_CODE` fallback，改由 PostgreSQL `server_settings`
  與 migration 015 管理 registration/invitations。

- 2026-11-26：Android Server onboarding UI/UX polish。
  首次使用改為 Orbit mark、安全說明、清楚的空狀態與「新增第一個伺服器」主行動；
  管理 sheet 不再自動開啟，新增/測試/切換/刪除仍保留在明確的管理流程中。
  API37 `ServerProfilesPageTest` 8/8 與完整 Android connected suite 87/87 通過；
  Google Maps opt-in runtime test 仍在同一套件中執行，未宣稱實體裝置驗收。

- 2026-11-26：OPS-01 Console 首次安裝 Owner bootstrap software slice。
  新增公開 `/setup`、`/admin/bootstrap/status`、`/admin/bootstrap/challenge` 與
  `/admin/bootstrap/complete`；status 僅回 setup state，mutation 需要精確
  PostgreSQL `server_settings.console_origin` 與一次性 `X-Orbit-Bootstrap-Token`，
  成功不建立 session。
  TOTP seed 仍只以 `ORBIT_MFA_ENCRYPTION_KEY` 加密後存入 PostgreSQL，沒有 raw seed
  環境變數／argv／URL／log／browser persistence；TTY `orbitctl owner init` 保留。
  Backend `go test ./... -count=1`、`go vet ./...`、`go build ./...`、Console
  11 files/60 tests、lint/build、OpenAPI contract-check 均通過；contract-check
  有42項既有 Redocly warnings。正式部署、secret custody 與 restart/production
  acceptance 仍需依 deployment operator 驗證，OPS-01 整體維持 IN_PROGRESS。

- 2026-11-25：M5 custom Places / geofence / inbox / SOS implementation is in progress (not accepted).
  Added owner-private Place CRUD and trusted hysteresis membership, separately authorized Place and
  geofence scopes, strict fresh-only Place summaries, alias-only subscriptions, metadata-only
  notification events, inbox/SOS/quick-message routes and Android Google Maps SDK/Places/Safety/Friends UI.
  Android Kotlin/JVM/AndroidTest compilation and `:app:lintDebug`, backend `go test ./... -count=1`, `go vet ./...`,
  `go build ./...`, focused HTTP tests, root `npm test` (10 files/57 tests), lint/build, and
  `npm run contract-check` pass (OpenAPI valid; 42 Redocly warnings). The latest full disposable
  PostGIS/Redis suite passed (tests container exit 0), including geofence hysteresis/revocation/
  recipient notifications, Place freshness, migrations and HTTP authorization tests. The corrected
  negative test verifies generic not-found while geofence consent is absent, then explicitly regrants
  consent and confirms the subscription remains disabled. New Compose tests have
  completed on API37 (connected suite 87/87, including opt-in tile runtime and both in-flight
  `sharing.revoked`/`location.removed` owner-removal races); physical-device acceptance remains
  unverified. The Compose race tests use the production event dispatcher with a fake realtime
  connection; they do not claim a live WebSocket transport session.
   Push remains `not_configured`; no delivery is claimed. M5 software acceptance backlog IDs are complete; external push provider remains not_configured.

- 2026-11-26：M5 software acceptance completed based on backend/PostGIS and the 87/87 API37
  connected suite, including an opt-in Google Maps tile-runtime pass. Physical-device, production,
  and live WebSocket transport acceptance remain unverified; push provider is `not_configured`,
  and no delivery is claimed.

- 2026-11-25：M4 location history implementation and automated acceptance completed. Added explicit
  default-off per-user consent, bounded retention/cleanup and read-time retention, opt-in PostGIS
  samples, metadata-only trip grouping, gap-aware paginated routes, fresh ownership/sharing policy
  checks on every read, generic denial responses, Android history/replay/settings/clear UI, OpenAPI,
  docs and ADR 0020. Verification passed: portable Go 1.27.4 `gofmt`, `go test ./... -count=1`,
  `go vet ./...`, `go build ./cmd/...`; full WSL disposable PostGIS/Redis suite (including history
  opt-out, latest-only denial, grant/revocation, read-time retention and cleanup); Android
  `:app:testDebugUnitTest` and three `HistoryPageTest` instrumentation tests on each of two API37
  AVDs; root `npm test` (10 files/57 tests), lint, build and contract-check. OpenAPI is valid with 46
  existing Redocly warnings. The first PostGIS run exposed `$7` timestamp type inference and a stale
  migration rollback count; both were fixed and the full rerun passed. Manual live-server, physical
  device, production and remote-CI acceptance were not performed.

- 2026-11-25：OPS-01 hybrid backup/restore automation groundwork。Daily PostgreSQL backup is run
  inside a private Compose container (02:15 UTC), without Docker socket, published ports, private age
  identity or MFA key; host systemd only starts/stops the scheduler at boot and retains the monthly
  isolated restore timer. Added a single `sudo make backup-install` entry point, fail-closed external
  mount/volume-marker checks, encrypted archive manifest/retention and latest-archive freshness gate.
  `make backup-script-test` and the containerized `make backup-test` now pass: generated-key archive,
  latest-archive selection, network-isolated restore utility with read-only key/archive mounts,
  PostGIS schema 10, readiness (200), and unauthorized friend-location denial (401). The host does
  not need `age`; the installer and docs use the hybrid deployment path. Target-host validation,
  off-site/key custody, MFA-row restore and monthly production drill remain unverified, so OPS-01
  and M3 acceptance remain open. A WSL-only install/restore exercise on a loopback-backed ext4
  mount passed after isolating Docker client config in transient systemd RuntimeDirectories; this is
  synthetic local evidence, not external-storage or production acceptance.

- 2026-11-25：OPS-02 privacy-safe telemetry and retention groundwork。Added bounded Prometheus
  request/location/cleanup metrics, safe route-template HTTP logs, startup + periodic retention jobs,
  private `GET /internal/metrics`, and optional Prometheus v3.16.0 Compose profile with six alert rules.
  Focused Go tests, the full disposable backend Compose suite (PostGIS 46.229s/HTTP 17.640s),
  `promtool` checks, Compose config, private runtime target check (`up{job="orbit-api"}=1`) and
  Caddy/CORS tests pass. The isolated runtime test confirms the private API scrape (`up=1`), no API/
  Prometheus host ports, and bounded Docker `local` logs (`max-size=10m`, `max-file=5`).
  Off-host collection, Alertmanager/delivery and backup-freshness metrics are not configured;
  OPS-02 and M3 acceptance remain open.

- 2026-11-25：M3 Android ADMIN-03 read-only `/admin/users` 與 `/admin/devices` summaries。
  各自要求 `admin.users.status` / `admin.devices.read`，只呈現最小化 User/匿名裝置資料；
  capability 不符時不請求，降權/到期/切服/背景時清空並取消。Users 不提供 Android 狀態變更。
  Users/Devices reader JVM tests 各 6/6、`AdminAccessPageTest` 11/11、Admin API37 instrumentation
  17/17 PASS；Users/Devices live-local API37 AVD acceptance passed on 2026-11-25.

- 2026-11-25：M3 **ADMIN-04 sanitized Logs API/Console page**：新增 Owner/Admin `admin.logs.read` 與
  `GET /admin/logs`、Console `/logs`。只回有界 500 筆 process-memory allowlisted event code、等級、
  時間與可選 request duration；raw message/attrs 永不由管理 API 暴露，重啟即清空。
  Go full-suite、Console 57/57、strict build/lint 與 OpenAPI contract-check PASS；
  live-browser acceptance、durable log retention/monitoring（OPS-02）仍未完成。

- 2026-11-25：ADMIN-02/03/04 isolated latest-code Owner/Admin browser acceptance PASS。
  Owner/Admin 都載入 overview、users、devices、services、logs、audit、settings、backups、
  notifications 九頁/API（HTTP 200）；User Console login 在 MFA 前被拒。Owner/Admin capability
  差異確認；synthetic User 停權/恢復成功，audit 只顯示必要欄位。全程未呈現位置或秘密。
  Android Overview/Services/Audit 已在隔離 AVD live 驗收；Users/Devices 僅 automated PASS、live AVD 待做。
  OPS-01/02 與 M3-ACCEPT 仍未完成。

- 2026-11-24：M3 **ADMIN-04 settings read-only `/settings` slice**：新增 capability-gated、
  secret-free `GET /admin/settings`，只回部署有效設定/configured 狀態；PATCH 驗證 role capability、
  recent MFA、Cookie CSRF、whitelist/值域後回 409 `REDEPLOY_REQUIRED`，不儲存無效 no-op。
  Auth/HTTP 與 Console 42/42、strict TypeScript/Vite build pass；OpenAPI contract-check 待重跑。
  Live-browser acceptance pending；dynamic writes 與其他 ADMIN-04 頁面仍未完成。

- 2026-11-24：Android launcher icon 改用使用者提供的 `design/orbit.png`；新增 adaptive icon
  （Mocha base 背景、safe-zone 前景）及各密度 legacy launcher 資產，原始設計不變。

- 2026-11-24：M3 **ADMIN-04 audit-read API**：新增 Owner/Admin `admin.audit.read` 分頁讀取，
  bigint ID/cursor 使用十進位字串；strict DTO 僅含 ID/actor/action/target/result/request ID/time，
  不回傳 free-text reason、metadata、憑證或位置資料。PostGIS/HTTP integration suites pass
  （storage 46.133s、HTTP 20.654s）；其餘 ADMIN-04 APIs/Console pages 仍未完成。

- 2026-11-24：M3 **RBAC-05 backend**：新增 migration 009 admin audit、Owner-only recent-MFA
  `PUT /admin/users/{id}/role` 與 `POST /admin/owner/transfer`。Console mutation 驗 exact Origin/CSRF；
  Android 使用 Instance-bound elevation。Owner transfer 需目標 Admin 密碼 + fresh TOTP + 明確確認，
  原子更新角色/revision、撤銷 sessions/elevations/challenges 並 audit；DB 恰一 Owner/MFA invariant 保持。
  PostGIS/HTTP Compose tests passed（storage 36.757s、HTTP 21.024s，tests container exit 0）。
   M3 admin data APIs/UI、Android 管理資料頁、Ops/backup/monitoring 尚未完成。

- 2026-11-24：M3 **ADMIN-02 implementation**：新增 capability-gated `/admin/overview` aggregate API
  （active devices、authenticated WebSocket connections、5-minute location-ingest count only）與
  React MD3/Mocha dashboard。Owner/Admin capability check precedes overview fetch；401/403/error/offline
  states and aggregate-only rendering covered by tests. PostGIS/HTTP suite and Console tests/build pass；
  live-browser acceptance remains pending.

- 2026-11-24：M3 **ADMIN-03 implementation**：新增只列一般 User、僅回 `id/display_name/status/created_at`
  的 paginated `/admin/users` API，並加入 recent-MFA/reason/CSRF-protected suspend/reactivate、
  credential revocation 與 audit。Console `/users` page 依 server capability 才載入資料，含
  pagination、empty/error/offline 與 MFA-expired 狀態；不顯示 email、座標、速度、Place 或行程。
  PostGIS/HTTP tests、Console 23/23 tests、strict build 與 OpenAPI contract-check pass；
  live-browser acceptance remains pending，M3 仍未完成。
  新增 Owner/Admin capability-gated `/admin/devices` 與 Console `/devices`，採伺服器 SHA-256
  pseudonym cursor 分頁，只回裝置摘要與 opt-in 電量；不回傳 raw UUID、使用者/裝置識別資料或位置，
  並明確不把 `active` 視為在線。PostGIS/HTTP authorization/privacy tests、Console 38/38、
  strict TypeScript/Vite build 與 OpenAPI contract-check pass；live-browser acceptance pending。

- 2026-11-24：M3 **ADMIN-04 audit-read API and Console `/audit` page**：新增 capability-gated、Owner/Admin-only
  `GET /admin/audit-events`，以十進位字串 bigint cursor 分頁並在交易內重新驗證 session/elevation。
  Strict DTO 僅含 ID/actor/action/target/result/request ID/time；不回傳自由文字 reason、metadata、
  credentials 或位置。PostGIS/HTTP Compose authorization、pagination、stale-MFA read 與 privacy tests pass；
  Console Vitest 28/28、strict TypeScript/Vite build pass，`/audit` live-browser acceptance pending。
  同日新增 `GET /admin/services` + Owner/Admin `admin.services.read` 與 Console `/services`：
  僅回傳 API/PostgreSQL/Redis 狀態及檢查時間，錯誤細節與連線字串不回傳；Compose/HTTP 與
  Console 32/32、strict TypeScript/Vite build pass。當時 Logs/Notifications APIs/pages 尚未實作；
  後續 checkpoint 已完成通知狀態與安全日誌 feed，M3 仍未完成。

- 2026-11-24：M3 **ADMIN-04 settings deployment snapshot**：新增 capability-gated `/admin/settings`
  與 read-only Console `/settings`；僅顯示非密鑰有效值/configured booleans。環境管理值的 PATCH
  會檢查 capability/recent MFA/CSRF/whitelist 後回 409 `REDEPLOY_REQUIRED`，不做 no-op 寫入。
  Go auth/HTTP tests、Console 42/42、strict build/lint/contract-check PASS；dynamic write remains pending.

- 2026-11-25：M3 **ADMIN-04 backup status**：新增 Owner/Admin `admin.backups.read`、
  strict metadata-only `GET /admin/backups` 與 Console `/backups`。目前無 server-visible backup
  runner/state manifest，故誠實回報 `not_configured` / null timestamps；不提供 archive/path/download/restore。
  Go admin/HTTP tests、Console 4/4 tests pass；Console suite 46/46、strict production build、
  `go vet ./...`、root lint、OpenAPI contract-check（47 warnings）與 `git diff --check` pass。
  OPS-01 automation/restore drill 與 live-browser acceptance pending。

- 2026-11-25：M3 **ADMIN-04 notification status**：新增 Owner/Admin `admin.notifications.read`、
  aggregate-only `GET /admin/notifications` 與 Console `/notifications`。目前未接 push provider/Orbit queue，
  明確回報 `not_configured`；不暴露訊息、收件人、位置、憑證，也不提供測試傳送功能。
  Go `test ./... -count=1` 與 `go vet ./...` pass；專項 5/5、Console suite 51/51、
  strict Vite build（35 modules，JS gzip 91.99kB）與 OpenAPI contract-check（46 warnings）pass。
  Provider integration、Logs live-browser acceptance、Android 管理資料頁與 M3 acceptance 仍 pending。

- 2026-11-24（M2 AVD follow-up）：雙 API37 AVD 軟體 acceptance PASS，Orbit app 實際載入 Google Maps
  tiles；live grant/revoke 在 AVD2 無手動刷新更新/移除 Marker，REST revoke 後 `items=0`。
  實體裝置 acceptance 仍 BLOCKED；不將 AVD 結果宣稱為實機驗收。

- 2026-11-24：M2 LOC/WS/ANDROID/MOTION implementation complete：Go/PostGIS validates GPS/speed/time,
  derives motion/freshness/last_reported, gates latest reads by active primary device and current
  friendship/grant, clears battery/charging at rest on device opt-out, and clears/revokes immediately;
  metadata-only transactional outbox + Instance-scoped
  Redis and ticket-first WebSocket; Android trusted-speed foreground capture, encrypted bounded
  Instance/user/device queue, device battery/primary controls, Google Maps SDK Map/Home with stale-safe motion
  UI and null-only Place slot. WSL PostGIS+Redis suites pass; Android JVM/lint and API37
   instrumentation **61/61** pass; contract-check passes with 56 existing Redocly warnings.
  Google Maps SDK is pinned to 20.1.0 with no Map ID; API key is injected by Gradle/CI and not committed.
  M2-ACCEPT remains **BLOCKED** until two supported physical Android devices, restricted key, and live
  Google map rendering are verified; no hardware/map PASS claimed. M5 Place determination is not implemented.

- 2026-11-24（LOC-01/LOC-02 backend checkpoint）：PostGIS latest-only 位置儲存、24h TTL/去重/每裝置限流/舊樣本防覆蓋、session-bound device API；REST 上報、本人/好友最新位置逐次授權，撤銷/封鎖即時生效。速度、動靜、新鮮度與最後回報由 Go 推導；battery/charging 雙 opt-in，M2 `current_place` 固定 null。此 backend checkpoint 的 WSL PostGIS、GPS drift/stale、ownership、battery gate、revoke 與負向 HTTP 測試已通過；後續 WS/Android 實作結果見本檔較新的 M2 completion entry。

- 2026-11-24：完成 M1 **RBAC-04** Android 管理入口與短效 step-up UI：Owner/Admin 使用同帳密+TOTP，
  elevation ≤5m 且只存記憶體；逾期、App 背景、離開頁面、切服與伺服器撤權會鎖定。User direct-route
  拒絕且保留一般 session。Android `lintDebug testDebugUnitTest --rerun-tasks` 通過，API37
  `connectedDebugAndroidTest` 42/42；RBAC-03/ADMIN-01 live Chrome DevTools acceptance 通過。
   當時 M1 位置 E2E 仍等 LOC-02；該授權/撤銷驗收已由後續 M2 integration test 完成。

- 2026-11-23：M1 Friends/Sharing 與 Admin access surface 持續實作：新增 friendship/invitation/block
  與 owner-scoped SharingGrant migration/API/policy、立即撤銷及最小化 revision audit；
  Android UUID 邀請/Friends lifecycle/預設關閉 latest-share UI，不顯示座標；新增 Android
  scoped step-up client 與 Console accessible `/403` 頁。WSL isolated PostGIS suite 通過；
  Android unit tests pass、API37 instrumentation 36/36、Console Vitest 10/10、TypeScript/Vite build 與
  OpenAPI contract-check 通過。RBAC-03 live browser acceptance 與 RBAC-04 App 管理入口仍未結案；
  M1 location endpoint/e2e 不存在，M1-ACCEPT 未勾選。

- 2026-11-23：RBAC-03 M1 authentication shell 進行中：新增 Owner/Admin 共用帳密 +
  TOTP Console login、Owner-approved TTY `orbitctl admin provision` / `admin mfa enroll`、
  hash-only MFA challenge/Admin
  cookie session、Origin/CSRF logout、generic User denial 與 minimal `/login` shell。
  Go/PostGIS/HTTP、Console 9/9、OpenAPI/strict TS/build checks 通過；live browser-to-server
  acceptance pending，所以仍 IN_PROGRESS。M3 dashboard/admin data routes 未實作。

- 2026-11-23：完成 M1 **RBAC-02**：三角色 capability policy、server-calculated `/me`
  capability hints（Android optional parser/OpenAPI enum）、有效 Owner session 才可執行
  內部 User↔Admin role transition，原子遞增 `auth_revision` 並撤銷目標 sessions。
  Go/PostGIS、Android API37 29/29 + JVM 24、root contract/lint/build checks 通過。
  沒有新增 role HTTP route、migration、Console/Admin UI 或 MFA login；本機 race test
  因 cached Alpine image 無 CGO/gcc 未能執行，不宣稱 remote CI green。下一項 RBAC-03。

- 2026-11-23：完成 M1 **RBAC-01**：`orbitctl owner init` 要求互動 TTY、
  隱藏密碼/TOTP、完成 TOTP enrollment 後才建立唯一 Owner；migration 003
  以 AES-256-GCM 加密 MFA secret、檢查 active Owner 必須保有 MFA，阻擋最後 Owner
  停權／降級／刪除及重複 bootstrap。Go unit/PostGIS integration、`go vet`、
  `go build`、gofmt 與真實 pseudo-TTY bootstrap/duplicate-init 檢查通過。
  未實作 MFA login、Console、App step-up；當時下一項為 RBAC-02（現已通過），M1 未結案。

- 2026-11-23：完成 M1 **SERVER-01**：本機 DataStore server profile CRUD/selector、HTTPS
  discovery/TLS fail-closed、path-prefix compatibility、offline login gating、changed Instance
  明確確認。API37 AVD instrumentation 22/22、Gradle assemble/lint/unit 通過；真實 AVD 手動
  CS-02 驗證 trusted HTTPS discovery 成功、自簽 TLS/cross-origin redirect/cleartext HTTP 拒絕。
  臨時隔離 Cloudflare Quick Tunnel 已停止；未提交帳密、未做登入或位置 E2E。

- 2026-11-23：完成 M1 **SERVER-02（ADR 0010 現存資源範圍）**：跨 Instance 切換確認、
  auth request cancellation/late-result guard、target session 清除與 Keystore fail-closed；
  API37 connected 27/27、JVM 24/24，CS-01/05/06 隔離合成帳號手動驗收通過。CS-04 未通過或豁免：
  Android 尚無 WebSocket/GPS queue/location cache/Marker，資源隔離驗收 phase-gated 至其 M2/M5 引入
  milestone。當時下一項為 SERVER-03，現已按序完成；M1 整體未完成。詳細證據見 `docs/goal-progress.md`。

- 2026-11-23：完成 M1 **SERVER-03**：API37 connected 28/28、JVM 24/24；
  API37 AVD 對隔離靜態 HTTPS discovery `api_versions=[99]` 顯示版本不相容且登入停用。
  結合 SERVER-01/02 已有的 prefix/login、offline、TLS、redirect、HTTP 手動證據完成 applicable CS tests。
  Quick Tunnel、Compose project 與 temp config 已停止及移除；下一項 RBAC-01 已完成，現為 RBAC-02，M1 未結案。

- 2026-11-22：完成 M1 **AUTH-01**：新增後端 auth service、Argon2id、
  opaque token session/rotation/reuse revocation、register/login/logout/refresh API
  與 migration 002。Go unit、HTTP/PostgreSQL integration、OpenAPI contract checks
  通過。

- 2026-11-22：完成 M1 **AUTH-02**：Android auth repository、Keystore AES-GCM scoped
  token store、login/logout/session-expired UI 與 HTTP contract client。API 37.0
  instrumentation 9/9、Go/PostGIS `/me` integration 與 OpenAPI contract checks 通過。
   無預設 server；production login 需明確 server profile/discovery。當時 SERVER-01 手動 CS-02
   endpoint acceptance pending，已於 2026-11-23 完成（見上方）。M1 其餘工作尚未交付。

- M0 Bootstrap 本機驗證完成；CI workflow 經 actionlint 1.7.7 驗證。
  遠端 run 仍待驗證，不再錯列為本機 M0 的先決阻礙，亦不宣稱 CI green。

- 2026-11-22：依使用者選擇採 GPL-3.0-only，新增 LICENSE 與 ADR 0005，
  同步 npm metadata；第三方授權與正式發行合規義務不變。

## 0.4.0-dev — M0 Bootstrap（本機驗收完成）

- 新增 Go/Chi health/discovery 與 PostgreSQL Instance identity migration。
- 新增無登入／位置功能的 Android Compose 和 Orbit Console skeleton。
- 新增共用 Mocha tokens 生成／漂移檢查、契約驗證與測試。
- 新增隔離網路的 Compose/Caddy、CI 與 smoke 工具；執行狀態以 goal-progress 為準。
- WSL Docker/PostGIS integration、部署 health/discovery 與重啟身份比對已通過；新增 readiness 依賴故障復原測試。
- 使用者指定 compile/target SDK 37；升級 AGP9.1.1／Gradle9.5.1；以現有 API37.0 映像建立 Orbit_API37_0，使用穩定版 AndroidX 測試套件。
- target37 的 build/lint/unit/導覽 UI 及安裝啟動已在 API37.0 AVD 通過。
- 當時未完成：LICENSE 決策與遠端 CI。其後 GPL-3.0-only 已由使用者決定；
  M1 AUTH-01/02 已完成；SERVER/RBAC/FRIEND/SHARE/ADMIN 與定位功能仍未交付。
