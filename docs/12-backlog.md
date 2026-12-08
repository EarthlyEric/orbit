# 12 — Coding Agent 可執行 Backlog

> 標記：`[ ]` 未做、`[x]` 完成。此 Spec Pack 全部預設未做。遵照 `AGENTS.md` 逐切片實作，禁止把未測試的功能標成完成。

## M0：Bootstrap（必先完成）

- [x] **BOOT-01** 建 Monorepo、根 `.gitignore`、LICENSE 決策、`Makefile`/scripts、環境配置、文件連結；保留本規格包。
- [x] **BOOT-02** 建 Go Chi health API、設定載入、結構化日誌、`/health/live` & `/health/ready`、單元測試。
- [x] **BOOT-03** 建 PostGIS/Redis/Docker Compose/Caddy、migrations runner、可重跑腳本。
- [x] **BOOT-04** 建 Android Kotlin Compose MD3 skeleton；可編譯/安裝、Navigation、假資料明顯標示。
- [x] **BOOT-05** 建 React/TS/Vite Console skeleton、Router、AppShell、登入 placeholder、TypeScript strict。
- [x] **BOOT-06** 從 `design/mocha.tokens.json` 生成 CSS 與 Kotlin ColorScheme/Shapes，建立檢查工具。
- [x] **BOOT-07** 建 CI：Go tests、Android compile/lint、Console typecheck/unit、OpenAPI lint、secret scan。（設定已建、actionlint 通過；遠端 run 尚未執行）
- [x] **BOOT-08** Demo：Docker 一鍵開服務、Console 可打 health、Android 無編譯錯誤。
- [x] **BOOT-09** Instance `instance_id` 持久化與 `GET /.well-known/orbit` discovery，path prefix 契約測試（M0 必備）。

2026-11-22 復測：**M0 Bootstrap 交付與本機驗證完成**。BOOT-03/09 在 WSL 通過，含 PostGIS migration、部署及重啟 identity。compile/target37 在 API37.0 AVD 通過 build/lint/unit/Navigation UI 與安裝／啟動；BOOT-08 真實瀏覽器 health 通過。GPL-3.0-only 全文／metadata 檢查通過。BOOT-07 workflow 已建並經 actionlint 驗證；依 ADR 0006 更正，遠端實跑是待驗證，不是額外強加的 M0 前提，**未宣稱 CI green**。M0 完成當時沒有自行進入 M1；之後使用者明確啟用 M1，見下方進度。

2026-12-01 BOOT-06 設計系統強化：token schema 升級至 v0.3.0，完整生成 Compose
Material3 1.3.2 可用的 36 個 `ColorScheme` slot、共享 fixed/status/state roles、
Shapes/Typography/interaction、Console CSS variables 與 token 可追溯的本機 Google Maps
style。Android compile/unit/AndroidTest compile/lint、API37 AVD 共用元件 targeted test、
root npm test/lint/build 皆通過；沒有更改分享、管理員或定位授權邊界。

### 2026-12-02 m00615 Android 全 App UI migration checkpoint — PASS（AVD／合成資料）

- 已將新版 token-based Compose UI 套用到 pre-auth 與 authenticated 頁面：
  `MainActivity.kt`/`BootstrapPage`、`ServerProfilesPage.kt`、
  `AuthLoginPage.kt`、`LocationHomePage.kt`、`FriendsPage.kt`、
  `PlacesPage.kt`、`SafetyPage.kt`、`HistoryPage.kt`、
  `DeviceSettingsPage.kt`、`AdminAccessPage.kt`、`AboutPage.kt`。
  保留 instance isolation、分享預設關閉與父子 scope 依賴、MFA/capability
  驗權、同意／撤銷／SOS 無 GPS 邊界、既有 test tags 與 server/profile
  行為。Native `OutlinedTextField`、`AlertDialog`、`TextButton` 只保留在
  尚無共用 field/dialog primitive 的表單與 dialog shell。
- 最終 APK 安裝於 API37 `emulator-5556` 後，Auth 10/10、UI 41/41、
  protocol/repository/component 45/45，合計 **96/96**；沒有 assertion
  failure。另以 screenshot flag 執行 25/25、18/18，地圖 capture 2/2。
  前一輪 `system_server` reboot 只記為 AVD 環境故障，不列入 PASS。
- 實際 Compose PNG 位於
  `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-real-final-20261202`；
  fresh map files 為 `orbit-map-background.png`、
  `orbit-map-first.png`、`orbit-map-details.png`。截圖使用合成帳號與
  API37 AVD，不代表實體裝置、production server、推播送達或 TalkBack
  人工驗收；`A11Y-01` 仍為 `BLOCKED_AVD_SYSTEM`。沒有 device 專用
  screenshot hook，舊 `orbit-devices.png` 不列為本 checkpoint 的 fresh
  evidence。
- 本 checkpoint 完成 m00615；下一個依 backlog 順序為 **OPS-01**，尚未開始。

依賴授權已追加盤點：見 `docs/27-dependency-license-audit.md`。確認 Redis RSAL／SSPL、PostGIS GPL、容器 GPL／LGPL、開發／測試 MPL／EPL。BOOT-01 是因使用者授權決策與實際檢查完成，並非因盤點宣稱發行合規；第三方 notices／對應原始碼等義務仍待正式發行前完成。

2026-11-24：M1 **AUTH-01/02、SERVER-01/02/03、RBAC-01/02/03/04、
FRIEND-01、SHARE-01/02、ADMIN-01、M1-ACCEPT 已完成**。M1-ACCEPT 的授權與撤銷
E2E 由 M2 LOC-02 PostGIS integration 補足。M2 LOC/WS/Android/MOTION 程式及自動
測試已完成；`M2-ACCEPT` 仍因沒有兩台實體 Android 裝置與正式自架 map style 而 BLOCKED，
沒有把 API37 AVD 測試宣稱為實機驗收。
SERVER-03 的 live incompatible-version UI 與完整自動化已通過。
不因 Auth DB schema 中已有 devices table 而宣稱裝置 API 已交付。
SERVER-02 依 ADR 0010 收斂 M1 邊界：Instance identity、認證請求、Keystore session
與登入 UI 隔離完成 API37/unit test 及 CS-01/CS-05/CS-06 手動驗收。CS-04 當時未通過
或豁免；佇列與一般 Marker 隔離須在 M2 一併驗收。M2 現已加入 Instance/base/user/device
scoped queue/consent 與 Map/Home state 測試；兩台實體裝置驗收仍 BLOCKED，Place icon/cache
判定須在 M5 完成。
SERVER-03 已按序通過。RBAC-01 依 ADR 0011/0012 完成 bootstrap、MFA enrollment、
資料庫 Owner invariant 與 TTY/PostGIS 驗收；RBAC-02 完成 server capability hints
與 Owner/session-gated User↔Admin role transition、revision/session invalidation，沒有新增
role HTTP endpoint。RBAC-03 Console auth shell、RBAC-04 step-up backend/Android client/UI 與
FRIEND/SHARE API、migration、Android UI、自動測試已交付；2026-11-24 live Chrome DevTools
確認 User generic 401、Admin password+MFA、cookie/logout/revocation 與 `/403`，故 RBAC-03、
RBAC-04、ADMIN-01 已完成。API37 Android instrumentation 42/42、lint 與 JVM tests PASS；
role-management HTTP endpoint 與管理資料 API 仍留在 M3。M1 location E2E 後由 LOC-02
PostGIS integration test 完成授權、撤銷與封鎖驗收。詳見
`docs/goal-progress.md`、ADR 0013。

## M1：身份、好友、授權

- [x] **AUTH-01** User/Session/Device DB migration；密碼 Argon2id、register/login/logout/refresh rotation；API 契約與測試。（2026-11-22：Go unit/HTTP、isolated PostGIS integration、OpenAPI contract checks 通過；詳見 `docs/goal-progress.md`）
- [x] **AUTH-02** Android 登入/登出/secure token store、session expired 狀態。（2026-11-22：API37 build/lint/unit/9 instrumentation tests、Android auth wire contract、`/me` OpenAPI 與 isolated PostGIS integration 通過；無 live server profile，待 SERVER-01 接線；詳見 `docs/goal-progress.md`）
- [x] **SERVER-01** Android 自選 Server profile CRUD/selector/discovery/TLS 拒絕 UI + 測試。（2026-11-23：API37 AVD 22/22 instrumentation、Gradle assemble/lint/unit 通過；真實 AVD 手動 CS-02 驗證 trusted HTTPS prefix discovery、untrusted TLS、cross-origin redirect 與 cleartext HTTP 拒絕。短期隔離 tunnel 已停止；未做登入 E2E。詳見 `docs/goal-progress.md`）
- [x] **SERVER-02** M1 已存在的 Instance/auth/session/UI state 隔離，instance_id 改變需確認；後續 WS/GPS queue/location cache/Marker 依 ADR 0010 在引入資源的 M2/M5 milestone 通過 CS-04（非 M1 PASS 項）。（2026-11-23：Android API37 27/27 + JVM 24/24；合成帳號雙 Instance 登入／切換、同 URL identity replacement、offline profile login guard 手動驗收通過；CS-04 仍 deferred、非 PASS/豁免。詳見 `docs/goal-progress.md`）
- [x] **SERVER-03** Path-prefix URL、版本不合、無網路、跨 origin 30x、HTTP/TLS fail-closed 測試。（2026-11-23：完整 Gradle API37 28/28、JVM 24/24；API37 真實 App 對靜態 HTTPS `api_versions=[99]` 顯示版本不相容且登入停用。Path-prefix/login、offline、TLS/redirect/HTTP 手動證據見 SERVER-01/02；臨時 static tunnel 已停止與清理。詳見 `docs/goal-progress.md`）
- [x] **RBAC-01** User 角色一律自註冊；owner init 交互 CLI；唯一有效 Owner + 不可移除最後 Owner。（2026-11-23：TTY Owner+TOTP bootstrap、MFA 加密、Owner/MFA migration invariant、PostGIS/Go/CLI tests 通過；見 `docs/goal-progress.md`。）
- [x] **RBAC-02** owner/admin/user capability matrix、升降權與 session revision 強制失效測試。（2026-11-23：Go/PostGIS role transition + session invalidation、API37 29/29、OpenAPI/Android capability contract checks 通過；無 role HTTP endpoint；詳見 `docs/goal-progress.md`）
- [x] **RBAC-03** Console 與 Android 共用 users/password hash；Owner/Admin Console MFA，User 必須被拒。
  2026-11-24：isolated visible Chrome DevTools UI：User login generic denial HTTP 401（backend contract 預期結果），Admin password login 200、MFA verify 204、access-me 200；Secure/HttpOnly/SameSite=Strict cookie、CSRF/session cookie 分離、logout 204 後 access-me 401；完整 evidence 見 `docs/goal-progress.md`。
- [x] **RBAC-04** Android App 管理入口 + 同帳密/MFA step-up + 5m elevation token + 失效 UI/後端測試。（2026-11-24：Owner entry、同帳密+TOTP、memory-only elevation、背景/登出/切服/到期/撤權鎖定；lint/JVM tests PASS，API37 instrumentation 42/42）
- [x] **FRIEND-01** Friendship/Invitation/Block lifecycle API 和交易測試。（2026-11-23：PostGIS lifecycle/非參與者拒絕、block/re-invite tests；Android protocol/UI tests 通過）
- [x] **SHARE-01** SharingGrant migration、policy gate、grant PUT/DELETE/GET、revision 增量與撤銷 audit。（2026-11-23：PostGIS directional/default-off/revoke/removal tests、OpenAPI contract-check 通過）
- [x] **SHARE-02** Android 好友清單、邀請、單向分享設定；權限預設關閉。（2026-11-23：UUID-only Friends UI、無座標、明確 latest opt-in；Android JVM + final API37 instrumentation 42/42）
- [x] **ADMIN-01** 管理帳號 session/MFA、RBAC、Console login、403 page。（2026-11-24 live Chrome DevTools 驗證 User generic denial、Admin MFA/session/logout 與 `/403` 可及性 route；Console 不提供管理資料/座標 API）
- [x] **M1-ACCEPT** 兩個帳號建立好友關係，未授權看不到位置；撤銷後立即隱藏。（2026-11-24：`TestLatestLocationReadsRequireCurrentFriendGrantAndBatteryOptInsIntegration` 驗證無 friendship/grant 時不回位置、accept 本身不分享、grant 後才可讀、revoke/block 立即空結果；WSL PostGIS PASS）

## M2：即時位置

- [x] **LOC-01** LatestLocation migration、時間與 accuracy 驗證、device ownership、去重與限流。（2026-11-24：migration 007/PostGIS 位置 ownership、漂移、去重、舊資料、限流、TTL、session-bound device integration 通過）
- [x] **LOC-02** POST `/locations`、GET `/locations/me/latest`、GET `/locations/friends/latest` + policy test。（2026-11-24：bearer/session device 綁定；friendship/grant/device/battery 雙 opt-in 同快照；撤銷/封鎖即時空結果；WSL PostGIS + HTTP negative tests 通過；M2 current_place 固定 null）
- [x] **WS-01** 短效 ticket + WebSocket auth、heartbeat、subscribe、reconnect snapshot；事件版本化。（ticket hash-only、server TTL ≤30s、session/device/Instance-bound；Android client expiry check 容許 5s clock skew、server 仍拒絕逾期 ticket；Hub/Android protocol tests 通過）
- [x] **WS-02** Outbox/Redis PubSub、grant revision 送出前驗權、撤銷事件、race 測試。（Postgres leased metadata-only outbox、Instance-namespaced Redis；revocation/no-coordinate/Redis isolation tests 通過）
- [x] **ANDROID-LOC-01** Location Repository、權限前置說明、前景上報、有界重試。（AndroidKeystore AES-GCM scoped queue、user consent、foreground service；unit/API37 tests 通過）
- [x] **ANDROID-MAP-01** Google Maps SDK、自己/好友 Marker、MD3 BottomSheet、刷新/離線/新鮮度 UI。（Maps SDK 20.1.0、不設 Map ID；Gradle/CI key injection；無 key 顯示 no-map；API37 motion/stale/Place-null tests 通過；API37 AVD0/AVD2 Orbit app 均實際載入 tiles）
- [x] **ANDROID-DEVICE-01** 主要裝置選擇、電量 opt-in、背景定位可選且合規。（session-bound device API、primary/battery opt-in；opt-out 清除已存電量且拒絕後續值，PostGIS integration PASS；前景定位，不要求 background permission）
- [x] **MOTION-01** 可選可信速度欄位、運動狀態分類/降噪/資料新鮮度與最後回報 API/DB。（可信 speed pair、GPS drift/old overwrite/stale/motion tests 通過）
- [x] **MOTION-02** REST / WS 相同 motion/speed/last_reported schema，授權/過期/撤銷測試。（REST/WS payload 與 Place-null、權限撤銷測試通過）
- [x] **MOTION-03** Android Map/Sheet 顯示移動速度或靜止最後回報，未知速度、離線及 Place icon slot 的 UI 測試。（API37 fresh/delayed/offline + Place-null UI tests 通過）
- [x] **M2-ACCEPT (API37 AVD) — PASS** 後端與 Android API37 AVD 自動測試通過；兩個 AVD 合成帳號完成邀請/接受、預設關閉分享；前景連線的 AVD2 收到 grant event 後無手動刷新顯示 `offline/unknown` 舊位置，撤銷後 WS 自動移除 Marker 且 REST HTTP 200 `items=0`。最新驗證 grant HTTP 200、revoke HTTP 204、WS ticket consumed；AVD0/AVD2 Orbit app 均載入實際 Google Maps tiles。這是 AVD/合成資料 PASS，不代表實體裝置驗收。
  - **實體裝置驗收 — BLOCKED**：使用者確認沒有兩台實體 Android，本任務不要求再提供手機，也不把 AVD 結果標成實機 PASS。未來如有實機，另驗證位置權限/前景服務/省電行為與機型相容性；目前無實機證據，不宣稱通過。

## M3：管理與運維

- [x] **RBAC-05** Owner 專屬 Admin role change 與 Owner transfer，高風險 recent MFA/audit/session revoke。（2026-11-24：migration 009 admin audit；Console exact-Origin/CSRF 與 Android Instance elevation 路徑；5 分鐘 recent MFA；target Admin password+fresh TOTP + `TRANSFER_OWNER`；PostGIS/HTTP integration PASS，含 stale-MFA、Admin/wrong-Origin/revoked-session denial、audit、舊 session/elevation/challenge revoke、單一 Owner invariant。其他 M3 資料頁/API 仍未完成）
- [x] **ADMIN-02** `/admin/overview` 聚合 metric API，不含精確座標；Console Dashboard。（API/PostGIS integration、Owner/Admin capability gating、401/403/error/offline/zero-value UI tests、strict build PASS。2026-11-25 隔離最新版本 browser acceptance：Owner/Admin 頁面及 `/admin/overview` 均 HTTP 200；只顯示聚合 counts/timestamp，不顯示座標、速度、Place 或個人資料。）
- [x] **ADMIN-03** User/Device admin 表格、server-side pagination、停權與 audit。（User list/status 只列一般 User `id/display_name/status/created_at`，status mutation 僅作用於 `role=user` 並要求 recent MFA、理由及 audit。Device summary 使用 SHA-256 pseudonym/cursor，電量僅 battery opt-in，無 user/device identity/location；`active` 不代表 online。PostGIS/HTTP、Console tests PASS。2026-11-25 browser acceptance：Owner/Admin 皆可讀授權頁；User login 在 MFA 前拒絕、User account 不出現在列表；synthetic User 停權與恢復成功，audit 顯示兩筆必要欄位且隱去 reason/metadata。Android `/admin/users`、`/admin/devices` 只讀頁 automated PASS（Users/Devices reader 各 6/6、AdminAccessPage 11/11、Admin instrumentation 17/17）。2026-11-25 API37 `emulator-5556` 使用隔離 `https://localhost:18443/admin-avd` 完成合成 Admin 密碼+TOTP step-up；Users 顯示一般 User 的名稱/狀態/建立時間，Devices 顯示一筆匿名裝置平台、app version、註冊狀態、最後回報時間；未呈現 email、角色、座標/位置，battery 未分享。這是 live AVD PASS，不是實體裝置驗收。）
- [x] **ADMIN-04** Services/Logs/Audit/Settings/Backups/Notifications Console pages，實作 `docs/21-admin-api-contract.md` 定義的營運 API，RBAC 整合。（所有 API/Console pages automated tests PASS；2026-11-25 隔離最新版本 Owner/Admin browser acceptance：九個頁面及各自 API 均 HTTP 200，User 不可登入。Settings 顯示有效部署值且隱藏 secrets，PATCH 回 409 `REDEPLOY_REQUIRED`；backup/notification 明確顯示 `not_configured`，不宣稱外部整合健康；Logs 僅顯示白名單事件碼/耗時。此項不代表 OPS-01/02 備份、推播或 durable logging 完成。)
- [ ] **OPS-01** 正式 TLS/Caddy、secure headers、CORS、backup restore script、MFA 確認。（進度：`infrastructure/Caddyfile` HSTS/Permissions-Policy；Caddy isolated config test 與 Go cross-origin CORS negative test PASS。Daily PostgreSQL backup 由 private Compose `backup-scheduler` 容器執行（02:15 UTC），host systemd 僅以 mount-aware boot service 啟停容器並保留 monthly day-1 04:00 UTC restore timer；容器無 Docker socket、無 host port、無 age identity/MFA key，只 bind mount 外接備份目錄。`sudo make backup-install` 是單一安裝入口，先 mount/config preflight，再啟動 scheduler、建立 initial backup、跑 isolated restore，成功後才 enable monthly timer。`make backup-script-test` 與新版 `make backup-test` PASS：容器加密備份、latest-archive/freshness、network-isolated age decrypt container、schema 10/readiness 200/unauthorized location 401；synthetic test secret/resources 清理。Restore identity/archive 以 read-only mount 提供 utility container，沒有 plaintext dump 落盤。2026-11-25 WSL 本機安裝流程另以 512 MiB loopback ext4 暫掛 `/mnt/orbit-backups`，`make backup-install` 完成 scheduler 啟動、initial backup 與 systemd restore drill，monthly timer enable；`systemd-analyze verify` PASS。此為合成 loopback 測試，測後移除，不代表外接/異地或 production 驗收。Production mount/off-site、operator age/MFA key custody、monthly production drill、實際已加密 MFA-row restore 仍未驗收；`/admin/backups` 仍誠實回 `not_configured`。）
   2026-11-26 新增 **OPS-01 Console bootstrap software slice**：`/setup` 與三個
   `/admin/bootstrap/*` endpoint、exact Origin/token、unknown-field rejection、
   no-store、一次性 challenge、加密 MFA seed 與 TTY fallback 已實作；Backend
   full test/vet/build、Console 11 files/60 tests、lint/build、contract-check
   通過。這只完成 software slice；正式 TLS/secret custody、restart/production
   deployment acceptance 與既有 backup/restore work 仍使 OPS-01 保持未完成。
  2026-11-27 使用已指向的 Cloudflare hostname `orbit.destinysoul.xyz` 完成
  synthetic live-origin smoke：discovery/health/Console、User auth、Owner/Admin
  password+MFA、RBAC、realtime ticket、WebSocket `session.ready` 均成功；primary
  device location ingest 202，授權 viewer latest 由 1 筆在撤銷 grant 後立即變為 0 筆。
  這只證明 public tunnel/origin 路徑，不關閉 production backup/off-site/key custody、
  external monitoring 或正式 restore acceptance。
  2026-12-08 ADR 0026：Cloudflare Tunnel 納入預設部署（`compose.tunnel.yaml`，無 host
  port、`cloudflared` 僅 edge network），Caddy 直接 TLS 保留為替代模式；新增靜態檢查
  `scripts/test-tunnel-compose.sh`。正式 tunnel、Cloudflare zone 設定與使用者隱私告知
  屬部署者驗收，OPS-01 仍未完成。
- [ ] **OPS-02** Metrics、structured logging、retention jobs、alert rules、安全測試。（進度：safe route-template HTTP counter/histogram、WS gauge、location ingest 與 retention counters；location cleanup startup + 每 15 分鐘、session cleanup startup + daily；structured request/cleanup logs 無 raw URI/query/identity/location。所有 Compose services 設定 Docker `local` log driver，`max-size=10m`、`max-file=5`；runtime test 驗證 db/Redis/API/Prometheus 無 host port 且有 bounded local logs。Prometheus v3.16.0 僅 private Compose profile、無 host port；6 條 alert rules 經 promtool 驗證。`scripts/test-prometheus-runtime.sh` PASS：isolated Compose API target `up=1`，API/Prometheus 均無 host port；generated test secrets/resources cleaned。Go observability/cmd-server/HTTP tests 與完整 disposable `infrastructure/compose.test.yaml` suite PASS（PostGIS 46.229s、HTTP 17.640s）；Caddy/CORS、Compose config PASS。Alertmanager/delivery、backup freshness、off-host/central stdout collection 與 production alert operation 未完成，OPS-02 尚未關閉。）
- [ ] **M3-ACCEPT** 維運服務可部署與備份還原，管理員無座標訪問權。（部分進度：Android Owner/Admin step-up 後已接入 `/admin/overview`, `/admin/users`, `/admin/devices`, `/admin/services`, `/admin/audit-events`；`AdminUsersReaderTest` 6/6、`AdminDevicesReaderTest` 6/6、`AdminAuditReaderTest` 6/6、`AdminOverviewReaderTest` 2/2、`AdminServicesReaderTest` 4/4、`AdminAccessPageTest` 11/11。API37 `emulator-5556` 對隔離 `https://localhost:18443/admin-avd` 完成合成 Admin 密碼+TOTP step-up；Overview 回 0/0/0，Services 顯示 Orbit API/PostgreSQL/Redis 正常，Audit 顯示 2 筆事件且未顯示 reason/metadata/位置；Users 顯示一筆一般 User 摘要，Devices 顯示一筆匿名 Android 裝置摘要，未顯示 email/角色/座標/位置，battery 未分享。上述僅 AVD/live-local PASS，不是實體裝置驗收。`make backup-test` synthetic age-encrypted dump/isolated restore、schema 10/API readiness 200/未授權 locations 401 已 PASS；OPS-02 metrics/logging/retention、6 rules、API scrape `up=1` 與 bounded local log rotation 已 PASS，但 Alertmanager/delivery、off-host stdout collection、production monitoring及 OPS-02 deployment acceptance仍待驗；production backup scheduler/off-site/key custody/monthly drill/MFA-row restore仍未驗收；不得標示 M3-ACCEPT PASS。）

> **2026-11-29 OPS recheck:** Caddy/security-header and Prometheus/rule
> configuration scripts PASS. The corrected private runtime script creates a
> temporary `ORBIT_BACKUP_DIR`, seeds disposable syntactically valid
> UnifiedPush settings/private key without outputting them, and the private
> Prometheus scrape reports `up{job="orbit-api"}=1` with unpublished ports and
> bounded local logs. This is not live UnifiedPush delivery evidence.
> Final evidence is recorded in
> `C:\Users\EarthlyEric6\AppData\Local\Temp\opencode\orbit-ops-security-final-3.log`;
> it also confirms the API healthcheck is healthy after the disposable
> `server_settings` seed.
> Production mount/off-site storage, key custody, Alertmanager/delivery and
> off-host collection remain `BLOCKED_EXTERNAL_OPERATIONS`; live provider
> configuration remains `BLOCKED_EXTERNAL_PROVIDER`.

### v0.4 final external blockers (2026-11-29)

- **OPS-01 — `BLOCKED_EXTERNAL_OPERATIONS`**: software/loopback backup and
  restore evidence exists, but production mount, off-site storage, operator key
  custody, MFA-row restore and production freshness are unavailable.
- **OPS-02 — `BLOCKED_EXTERNAL_OPERATIONS`**: disposable private scrape and
  bounded-log evidence passes, but Alertmanager/delivery and off-host
  collection are unavailable.
- **M3-ACCEPT — `BLOCKED_EXTERNAL_OPERATIONS`**: production operations gates
  remain unavailable; Admin no-location/Place access is verified separately.
- **PUSH-01 — `BLOCKED_EXTERNAL_PROVIDER`**: UnifiedPush software/queue/ACK
  evidence passes, but no real distributor credential or live delivery exists.
- **A11Y-01 — `BLOCKED_AVD_SYSTEM`**: automated AVD semantics pass, but the
  TalkBack/system ANR prevents manual Orbit-window verification; live Web
  screen-reader/contrast tooling is unavailable.

## M4：位置歷史與旅程（MVP 之後）

- [x] **HIST-01** opt-in 設定、LocationSample/metadata-only Trip schema、retention job、刪除 API。（2026-11-25：預設 disabled/30d、server cap、sample/trip migration、ingest 同交易寫入、clear/disable/cleanup。Go unit/vet/build 與完整 WSL disposable PostGIS suite PASS；`TestLocationHistoryRequiresOptInAndRechecksSharingForTripsAndRoutesIntegration`、`TestLocationHistoryRetentionCleanupUsesServerCapIntegration`、`TestLocationHistoryReadsApplyCurrentPerUserRetentionBeforeCleanupIntegration` 驗證預設不存、同意後保存、清除及讀取/清理 retention。）
- [x] **HIST-02** 路徑聚合、缺口標記、最小查詢範圍與分頁。（trip summary 從 samples 即時計算，metadata-only Trip 不重複座標；>2m gap 不插值/不計跨缺口距離；7d query/90d age、50 trip/500 route 分頁。PostGIS 授權/撤銷/route privacy integration、Go bounds/cursor unit tests、HTTP 泛化 404/no-location-or-Place test、OpenAPI contract-check PASS。每次 list/route 重新驗 owner/friend/grants/device/retention。）
- [x] **ANDROID-HIST-01** 旅程清單、回放、設定、清除與空狀態。（Android JVM gap/date tests PASS；`HistoryPageTest` 三個 Compose instrumentation tests 在 API37 `emulator-5556`、`emulator-5560` 各 PASS 3/3，涵蓋 default-off/明確確認、gap notice/replay/清除確認、授權拒絕清除畫面資料。人工連接 live server/實體裝置驗收未執行；操作步驟見 `docs/20-test-cases.md`，不宣稱 production 驗收。）

## M5：自訂地點/通知/SOS（MVP 之後）

> **完成（2026-11-26，M5 軟體驗收通過）**：M5 backend migration/routes/services、Google Maps SDK Place overlay、Places/Safety 頁、好友 Place/geofence scopes、REST/OpenAPI/WS 文件已有實作。Google SDK correction 後 Android `:app:compileDebugKotlin :app:testDebugUnitTest :app:compileDebugAndroidTestKotlin :app:lintDebug` 強制 `--rerun-tasks` 通過（BUILD SUCCESSFUL in1m10s，43 tasks executed）；之前 MapLibre build 結果不作為此證據。Root npm test（10 files/57 tests）、lint、build、`npm run contract-check` exit0（42 Redocly warnings，M5 coordinate-pair warnings 已清除）；pinned Go 1.27.4 `go test ./... -count=1`、`go vet ./...`、`go build ./...` exit0。最新完整隔離式 WSL PostGIS/Redis suite 通過，tests container exit0；`TestPlacePrivacyGeofenceHysteresisAndRecipientNotificationsIntegration`、Place freshness、migration、PostGIS 及 HTTP tests 均 PASS。Fixture 在撤銷 `can_receive_geofence` 時驗證空資料 + `place.ErrNotFound`，明確重授後確認訂閱仍 disabled；baseline 前 +301s 確保通知超過預設300s cooldown。Compose cleanup 後 testdb exit137 是 `--abort-on-container-exit` 預期行為。`LocationPresentationUiTest` 涵蓋 freshness/no-key/Google 地圖資料流明確確認；JVM `LocationSnapshotSecurityTest` 驗證立即移除 Place/撤權 Owner、拒絕撤權前 in-flight revision；`RealtimeClientProtocolTest` 驗證 owner-removal/revocation event payload。API37 Compose `LocationHomePageRevocationTest` validates both `sharing.revoked` and `location.removed` during an in-flight snapshot via the production event dispatcher and fake realtime connection: owner/card/selected Place disappear before stale response, the revision guard rejects that response, and a held retry cannot restore them. 實際 live WebSocket transport 與實體裝置仍未驗收。API37 connected UI suite 87/87 PASS；opt-in Google Maps tile-runtime test 1/1 PASS（明確同意後收到 OnMapLoaded callback、使用合成 Marker）；實體裝置驗收仍未驗證。Push adapter 仍 `not_configured`，不得宣稱已送達。PLACE-01、GEOFENCE-01、NOTIFY-01、SOS-01、ANDROID-UI-01 與 PLACE-VIEW-01..03 已依自動化與 API37 驗收證據完成。Push provider 仍為 not_configured，不宣稱已送達；實體裝置、production 與 live WebSocket transport 未驗收，均明確列為外部限制。

- [x] **PLACE-01** Place + Geofence schema / API；radius 與 owner-only CRUD。
- [x] **GEOFENCE-01** enter/exit hysteresis、通知授權、去重與冷卻時間。
- [x] **NOTIFY-01** In-app inbox、UnifiedPush opaque payload 與通知交易後 best-effort dispatch；UnifiedPush 是唯一且必要 provider，缺少 credentials 時 Server fail closed。不傳座標到推播 payload。Subscription persistence、Android Connector registration/token rotation、bounded queue 與 live delivery 分列 `PUSH-01`。架構決策見 `docs/adr/0024-unifiedpush-provider.md`。
- [x] **SOS-01** 明確按鈕+二次確認、預選接收者、送達狀態；不宣稱救援必達。
- [x] **ANDROID-UI-01** 地點與互動訊息 UI。
- [x] **PLACE-VIEW-01** 私人 Place icon_key + 精度/hysteresis 的 current_place server 判定。
- [x] **PLACE-VIEW-02** 獨立 can_view_place 分享 scope、REST/WS 條件式隱藏與撤銷快取。
- [x] **PLACE-VIEW-03** Android Marker PlaceIcon/PlaceName 疊在狀態 Chip 上方，Stale/Unauthorized 不渲染。

## M6：強化

> **2026-11-27 前置完成**：Android 在沒有通過 TLS/discovery 的可登入 Server 時會強制開啟 setup，且不可返回略過；`ServerProfilesPageTest` focused suite 8/8 PASS。ADR 0023 已接受；2026-11-28 已加入 INVITE-01..02 backend vertical slice，但 Android 註冊接線、Console controls 與完整 live acceptance 尚未完成。

> **2026-11-29 current evidence boundary**：INVITE-01/02 backend and
> Console software are now covered by the corrected disposable PostGIS/Redis
> run and Console tests. Android QR/registration code is implemented and
> tested at the parser/UI-contract level, including an API37 synthetic-code
> registration UI contract test; a real Android-to-server registration
> acceptance is not claimed. PUSH-01 software queue/ACK/status
> coverage is present; live UnifiedPush delivery is
> `BLOCKED_EXTERNAL_PROVIDER`. MAP-01 software is tested; a live self-hosted
> tile/style endpoint and license are `BLOCKED_EXTERNAL_OPERATIONS`. PERF-01
> now has synthetic + disposable PostGIS p50/p95/p99 evidence in
> `orbit-perf-final-2.log`; full API37 `emulator-5556` connected evidence is
> PASS (95 tests, one explicit Google Maps opt-in skip, zero failures), while
> manual A11Y review remains open.

- [x] **INVITE-01** 動態註冊邀請：資料庫只存 code hash；一次性／可撤銷／可過期；註冊交易原子消耗。（migration 015、hash-only service、Instance-bound atomic registration、Android registration flow 與 generic denial 已實作；`orbit-compose-final-2.log` 中 replay/expiry/revoke/cross-instance/concurrent-consumption integration PASS。）
- [x] **INVITE-02** 邀請權限：`can_invite_users` 預設關閉；Owner/Admin 逐次驗權設定並寫入最小化 audit。（permission route、capability/audit、Console grant/revoke UI；PostGIS/HTTP negative authorization tests 與 `AdminUsersPage` CSRF test PASS。）
- [x] **INVITE-03** Android `orbit://server` 公共 QR／`orbit://invite` 私人 QR 與本機 QR：payload 僅含允許欄位、HTTPS Server、Instance ID、私人一次性 code；無已驗證 Server 時強制設定→登入／註冊。（QR parsing、欄位/Instance 驗證、transient code handling、registration wiring 與 API37 `AuthLoginPageTest#inviteRegistrationSubmitsPrivateCodeAndDisplayName` PASS；使用 synthetic code/fake remote，不宣稱 live-server registration；`BLOCKED_EXTERNAL_LIVE_SERVER`。）
- [x] **INVITE-04** 公開／邀請制／停用註冊 UI 與 Console 管理；OpenAPI、負向授權、重放／跨 Instance／過期測試。（Console invitation create/list/revoke、permission controls、registration mode service/API tests and corrected disposable Compose/Console evidence PASS；不宣稱外部 live-server registration；`BLOCKED_EXTERNAL_LIVE_SERVER`。）
- [ ] **INVITE-05** 註冊與邀請政策（ADR 0025、DEC-017）：Console「註冊與邀請」區塊選擇私人邀請／開放／停止註冊，私人邀請時選白名單或所有使用者可邀請；Owner/Admin 一律可邀請，只有 Owner 能改註冊方式；migration 017、`/admin/registration-policy`、audit、免重啟生效。同時修正原本「需 Owner/Admin 且 `can_invite_users`」導致無人能建立邀請的缺陷。App：discovery `registration_mode`、開放註冊入口、`/me` `can_invite_users`、「邀請朋友加入」頁（本機 zxing QR、分享／複製、清單／撤銷）、`orbit://` deep link（冷／熱啟動）。（2026-12-08：Go 全套含 PostGIS integration、Console vitest、Android unit 108/108 + lint + assembleDebugAndroidTest PASS；emulator 驗證 deep link 冷／熱啟動預填伺服器表單。**待人工驗收**：App 對真實伺服器建立／分享／撤銷邀請與開放模式註冊尚未 live 驗證；舊版 App 會拒絕含 `registration_mode` 的 discovery。）
- [x] **ACCOUNT-01** 帳號名稱取代 email（ADR 0030 §1、DEC-019）：migration 018 新增 `username`（ASCII 3–32、保留字、不可重用）、email 改 nullable、舊帳號以 email local part 回填並於登入後確認一次；register/login/`/me`/`orbitctl`/Console/Android 登入改用 username；一個版本內 login 仍接受 email。（2026-12-08 **部分完成**：migration 018＋`retired_usernames`、Go service/repository/HTTP、`PUT /me/username`、OpenAPI、Console 登入與首次安裝、Android 登入／註冊欄位與本機格式檢查已完成。證據：WSL 臨時 `postgis/postgis:17-3.5` 上 `go test -count=1 -p 1 ./...` 全數 PASS 且 DB cases 無 SKIP（含 `TestUsernameIdentityIntegration`、`TestUsernameConcurrentRegistrationIntegration`、`TestMigration018BackfillsLegacyEmailAccountsIntegration`、`/me/username` 負向驗權）；`npm run contract-check`、`npm run lint`、`npm run build`、Console vitest 85/85；Android `testDebugUnitTest` 117/117、`lintDebug`、`assembleDebugAndroidTest`，emulator-5554 上 `AuthLoginPageTest`＋`HttpAuthRemoteProtocolTest` 17/17。2026-12-08 **確認畫面完成**：Android 登入或 restore 後若 `username_confirmed=false`，先顯示一次性「確認你的帳號名稱」畫面（可保留或更改、需目前密碼、可登出），確認前不開地圖、不註冊推播、不顯示主導覽；「我的」頁顯示 `@username`。Console 不顯示（見 docs/13：Console 無 Bearer `/me`）。證據：Android `testDebugUnitTest` 122/122、`lintDebug`、`assembleDebugAndroidTest` exit 0；emulator-5554 `AuthLoginPageTest`＋`HttpAuthRemoteProtocolTest` 18/18（含 `migratedAccountMustConfirmUsernameBeforeEnteringTheApp`：錯誤密碼留在畫面、正確密碼後才進地圖）。**移出本項（ADR 0030 已註明不屬 ACCOUNT-01）**：好友清單 `@username` 隨社交 API 變更；移除 email 欄位的 migration 於下一版。既有邀請競態測試改為直接測 repository 交易消耗，因 ADR 0029 讓並發註冊多回 429。）
- [x] **ACCOUNT-02** Recovery codes（ADR 0030 §2）：註冊時發 10 組 80-bit 一次性碼（SHA-256 only）、Android 強制保存畫面、`/me` 剩餘數量、`POST /me/recovery-codes` 重新產生、`POST /auth/recover`（先驗碼再雜湊、通用錯誤、limiter、撤銷所有 session）。（2026-12-08 完成：migration 019 `account_recovery_codes`＋兩個 audit action；Go `auth.RecoverWithCode`／`RegenerateRecoveryCodes`／`IssueInitialRecoveryCodes`、Postgres repository、HTTP 路由；OpenAPI／docs/04／docs/16；Console 稽核頁顯示兩個新 action；Android 註冊後強制保存畫面（複製標記敏感、分享、勾選已保存才可繼續）、「我的」→ 復原碼（剩餘數量，≤3 警告）與重新產生、登入頁「忘記密碼？」流程。證據：WSL 臨時 `postgis/postgis:17-3.5` 上 pinned Go `go test -count=1 -p 1 -v ./...` 236 PASS／0 FAIL／1 SKIP（Redis broker 測試，未提供 Redis URL；與本項無關），含 `TestRecoveryCodesIntegration`、`TestRecoveryCodeConcurrentRedeemIntegration`（4 併發只成功 1 次）、`TestRecoveryHTTPPostgresIntegration`（401/403/400、`RECOVERY_FAILED` 無法區分、舊 access/refresh 401、log 不含碼／密碼／帳號名稱）、`TestInstanceMigrationPersistenceIntegration`（019 down）；單元測試證明先驗碼再雜湊（佔滿 Argon2 slot 時錯碼仍回 `RECOVERY_FAILED`）與每帳號 limiter。`npm run contract-check` exit 0（OpenAPI valid，新增路徑無 warning）、`npm run lint`、Console vitest 86/86；Android `testDebugUnitTest` 127/127、`lintDebug`、`assembleDebugAndroidTest` exit 0，emulator-5554 `AuthLoginPageTest`＋`HttpAuthRemoteProtocolTest` 21/21。**未做／移交**：Owner 首次安裝不回傳復原碼（Owner 走 ACCOUNT-04 主機 CLI，可於 App 產生）；`recovered_at`、cooldown、`SESSION_REVOKED` reason 與通知分享者屬 ACCOUNT-05；無 per-client bucket（伺服器在 Cloudflare Tunnel/Caddy 後沒有可信來源位址，見 ADR 0030 實作註記）。）
- [x] **ACCOUNT-03** 管理員一次性重設碼（ADR 0030 §3）：`admin.users.password_reset`、Owner→Admin/User、Admin→User、不可對自己或 Owner；MFA＋CSRF＋理由＋audit；30 分鐘 TTL、`orbit://reset` 本機 QR；`POST /auth/password-reset`；Console 與 App 管理區 UI。（2026-12-08 完成：migration 020 `password_reset_codes`＋兩個 audit action；ADR 0030 §5 的 inbound 分享 `paused`（`viewer_recovered_by_admin`）**提前到本項**，否則管理員可發碼接管帳號讀取他人分享的位置；兌換時一併重驗發碼者仍 active、具 capability 且角色規則成立。Go `auth.IssuePasswordResetCode`／`RevokePasswordResetCode`／`ResetPasswordWithAdminCode`、Postgres repository、HTTP 路由；OpenAPI／docs/04／05／16；Console 使用者頁「重設密碼」（理由、本機 QR、倒數、撤銷）與稽核標籤；Android 管理區同流程（step-up elevation）、`orbit://reset` deep link 開啟登入頁「管理員重設碼」模式、好友頁顯示「已暫停」。證據：WSL `postgis/postgis:17-3.5` 上 pinned Go `go test -count=1 -p 1 ./...` 全數 ok（auth 之 capability 矩陣測試修正後重跑 `./internal/auth ./internal/transport/http` ok），含 `TestAdminPasswordResetCodesIntegration`（角色矩陣、MFA 過期、被取代／他人／過期／撤銷／發碼者降級的碼、session 撤銷、只暫停 inbound、latest/history 拒絕、outbox、PutGrant 恢復、audit 不含機密）、`TestMigration020RollbackRevokesPausedGrantsIntegration`、`TestAdminPasswordResetHTTPPostgresIntegration`（401/403/400/404、`RECOVERY_FAILED` 無法區分、log 不含碼／密碼／帳號名稱／理由）；`go vet`、`gofmt -l` 無輸出；`npm run lint`、`npm test`（Console 89/89）、`npm run build`、`npm run contract-check` exit 0；Android `testDebugUnitTest` 138/138、`lintDebug`（0 error）、`assembleDebugAndroidTest` exit 0。**未做／限制**：Console／App 使用者清單只列 `role=user`，Owner→Admin 目前只能走 API；已登入時開啟 reset link 需登出後才套用；未在 emulator 跑 connected test；分享者通知、cooldown、`SESSION_REVOKED` reason、專用 resume endpoint 留在 ACCOUNT-05。）
- [x] **ACCOUNT-04** Owner 主機 CLI（ADR 0030 §4）：`orbitctl owner reset-password`、`orbitctl owner mfa reset`，撤銷 session 並寫 audit。（migration 021 `auth.mfa_reset`；只作用於 active Owner；MFA reset 需目前密碼並驗 MFA 金鑰；audit actor=Owner、reason `host_cli`、`request_id` `orbitctl-*`；Console／Android audit 標籤同步。未做：實機 Docker TTY 手動驗收；`recovered_at`／cooldown 屬 ACCOUNT-05。）
- [x] **ACCOUNT-05** 重設後保護（ADR 0030 §5）：`SESSION_REVOKED` reason、通知 inbound 分享者、24 小時 cooldown（`ACCOUNT_RECOVERY_COOLDOWN`）、`paused` grant 的分享者通知與專用 resume endpoint（暫停本身與「暫停後立即無法取得位置／歷史」負向測試已於 ACCOUNT-03 完成）。（2026-12-08 完成：migration 022（`users.recovered_at`、`sessions.revoked_reason`、三種通知 kind、`resumed` grant event）；三條密碼重設路徑共用同交易保護；新 leaf package `internal/recoveryguard`，auth／social／location／invitation service 自動從 Store 取得並逐次檢查；`POST /sharing/grants/{viewer_id}/resume`（以 viewer_id 定址，docs/13）；OpenAPI／docs/04／05／09／16／20。Android：401 `SESSION_REVOKED` 後登入頁顯示重設時間與「非本人請聯絡管理員」、收件匣解析與顯示三種通知並提供「停止分享／恢復分享」、好友頁暫停的 grant 改走 resume、cooldown 403 顯示專用訊息。證據見 docs/goal-progress.md。**未做／限制**：`orbitctl owner mfa reset` 不觸發（非密碼重設）；Console admin session 被撤銷仍是一般 401；「verified in person」標記尚未實作故無需清除；未在 emulator 跑 connected test；App 的位置歷史與註冊邀請頁遇 cooldown 只顯示既有的一般錯誤訊息。）
- [x] **ACCOUNT-06** （選做）QR 裝置連結登入（ADR 0030 §6）；不允許以既有 session 免舊密碼改密碼。（2026-12-08 完成：migration 023 `device_link_requests`＋`auth.device_link.approved` audit；Go `auth.StartDeviceLink`／`ApproveDeviceLink`／`ClaimDeviceLink`、Postgres repository（領取時重驗核准 session、帳號狀態與 `auth_revision`）、HTTP `POST /auth/device-links`、`/auth/device-links/claim`、`/me/device-links/approve`；OpenAPI／docs/04／16／20／21、ADR 0030 實作註記；Console 與 App 稽核標籤。Android：登入頁「用另一台裝置登入」顯示本機 QR＋代碼＋倒數並輪詢，核准後走與密碼登入相同的驗證／裝置註冊／分 instance 儲存；「我的」→「連結新裝置」輸入代碼或由 `orbit://device-link`（僅限目前伺服器 `instance_id`）預填，顯示防詐警告後才送出。證據見 docs/goal-progress.md。**未做／限制**：App 內無相機掃描器（用系統相機掃 QR 觸發 deep link，或手動輸入代碼）；QR 登入釣魚僅靠警告文字、3 分鐘 TTL 與 audit 緩解；既有 `AuthLoginPageTest` 13/13 在 API 37 AVD 通過，但新頁面沒有 Compose UI 測試，兩台裝置實際配對未人工驗收。）
- [x] **PUSH-01** UnifiedPush subscription migration、Android Connector registration/token rotation/status/ACK、PostgreSQL retry/expiry/dedup queue；software tests and Compose integration PASS; live distributor delivery remains `BLOCKED_EXTERNAL_PROVIDER` without real credentials. Provider secret only deployment environment.
- [x] **MAP-01** 自架圖磚與深色 style；法律 attribution。（Console MapLibre style 預覽、
  credential-free HTTPS/query/userinfo 拒絕、loading/no-style/error/offline 狀態、明示
  OSM attribution 與無座標/Place資料測試已實作；本 repo 不捆綁 tile assets，正式自架 endpoint
  與授權/attribution 仍為 `BLOCKED_EXTERNAL_OPERATIONS`。Android 維持 Google Maps。）
- [x] **PERF-01** 壓測、WS fan-out 與 DB 索引；實測瓶頸。（`docs/27-v04-remaining-acceptance.md` 記錄 n=400、每 sample 1,000 次 synthetic + disposable PostGIS 的 p50/p95/p99；未宣稱 production capacity。）
- [x] **SEC-REVIEW-01** 完整授權/競態/隱私/資安審查、修復報告。（自動化 review 覆蓋 auth/Instance scope、IDOR、replay/race/revoke、MFA/CSRF/Origin、opaque push、MapLibre SSRF policy、CORS、rate limit、privacy-safe logs；Admin Console tests 驗證無座標/Place。獨立人工審查與 production monitoring 不宣稱。）
- [ ] **A11Y-01 — BLOCKED_AVD_SYSTEM** Android TalkBack、Web 鍵盤/螢幕閱讀器/色彩對比驗證。
  （自動化 semantics/focus/error/offline 與 API37 `emulator-5556` 95/95
  suite PASS；AVD 已啟用 TalkBack，`dumpsys accessibility` 顯示
  `touchExplorationEnabled=true`、`serviceHandlesDoubleTap=true` 及 bound
  spoken/haptic/audible service。但 TalkBack permission flow 與
  `Pixel Launcher isn't responding` 造成
  `ANR in com.google.android.marvin.talkback ... PermissionRequestActivity`
  及 `ERROR: null root node returned by UiTestAutomationBridge`，UI dump
  只有系統 `Close app`/`Wait`，沒有 Orbit app semantics；因此
  `BLOCKED_AVD_SYSTEM`（清理重啟後仍見 `Application Not Responding:
  dev.destinsoul.orbit` / `Orbit isn't responding`），不標示人工 TalkBack PASS。Chrome
   `Could not find DevToolsActivePort`，live Web screen-reader/contrast 仍
   unavailable。）

> **2026-11-29 Android UI/UX checkpoint**：依 Material 3 guidance 統一
> Catppuccin Mocha dark-only root Surface，修正 feature page safe-drawing
> inset，並以 tonal Card 分組 Friends/location sharing、Places/geofence、
> Safety/notification、History 與 Admin controls。保留 consent、scope、
> retention、MFA/elevation、Admin no-location 與 explicit-action 語意。
> API37 `emulator-5556` 的六個 synthetic screenshot targeted tests 各
> `1/1 BUILD SUCCESSFUL`；截圖只作視覺 review，不是 real account 或
> TalkBack acceptance。
>
> **2026-11-29 Map/Home layout refinement**：將 Map/Home 頂部資訊、
> realtime 語意、底部控制面板與好友卡片整理為 Mocha MD3 tonal hierarchy；
> 保留 location disclosure、consent、revocation、marker privacy、既有
> callback 與 test tag。`LocationHomePage.kt` 的 Kotlin compile、Android
> test compile、JVM unit test 與 lint 通過；LocationPresentationUiTest、
> LocationHomePageRevocationTest、LocationGuidanceScreenshotTest 在可用
> AVD 上通過。`emulator-5554` 後續一次重跑因
> `DELETE_FAILED_INTERNAL_ERROR` 無法安裝 test APK，另有既存
> `AuthLoginPageTest.explicitServerLoginAndLogoutFlow` 在該 AVD 等待撤銷
> 文案逾時；不將兩者標示為產品失敗已解決。實體裝置與 TalkBack 仍依
> A11Y-01 維持 `BLOCKED_AVD_SYSTEM`。

## 執行任務時必須

每個 backlog ID 都提供：程式碼、DB migration（如需要）、API/contract 更新、至少 1 個失敗授權測試、驗收步驟、README/Changelog 更新。若發現依賴衝突，先新建 ADR，再實作。


**v0.4 對齊**：`BOOT-09` 屬 M0 必做（Go Discovery 可於 BOOT-02 同切片），`SERVER-*`/`RBAC-01..04` 屬 M1，`MOTION-*` 屬 M2，`RBAC-05` 屬 M3，`PLACE-VIEW-*` 屬 M5。`/goal` 在本版依各階段所屬 ID 執行，不能把新增工作漏算驗收。
