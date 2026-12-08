# 07 — Web 管理控制台（React + TypeScript + MD3 / Mocha）

## 技術與架構

- React + TypeScript（`strict=true`）+ Vite，建議 React Router、TanStack Query、Zod、Vitest/Testing Library、Playwright、Material Symbols Rounded icons。
- CSS 變數來源 `design/mocha.tokens.json`；以語意 token 建立 `Button`、`Card`、`Dialog`、`NavigationRail`、`NavigationDrawer`、`DataTable`、`Snackbar`、`Tabs`、`Switch` 等 MD3 風格元件。
- Web 並非硬套 Android UI：桌面 Navigation Drawer/Rail、Top App Bar、表格、圖表；小視窗折疊為 Drawer/Bottom Navigation。
- 絕不在 JavaScript Bundle 寫入 admin password、secret、服務 token；後台路由由 server 驗權，前端 guard 只提升 UX。

## OPS-01 首次安裝 `/setup`

- 全新 Instance 可從 public `/setup` 讀取不含 secret 的 bootstrap status；初始化完成
  或 status 不可用時不顯示 workspace toolbar。`/setup` 只在 React memory 中保留
  bootstrap token、Owner 表單、challenge 與一次性 `otpauth://` URI，不寫
  localStorage、cookie、URL 或 analytics。
- Challenge/complete 使用 `credentials: omit`、`Cache-Control: no-store`、精確
  PostgreSQL `server_settings.console_origin` 與 `X-Orbit-Bootstrap-Token`。Status 的同源 GET 可沒有
  Origin header，但若有提供必須完全相同；成功 complete 只回 204，不自動登入。
- TOTP seed 不由 Console 或環境變數保存；Server 以 `ORBIT_MFA_ENCRYPTION_KEY`
  加密後寫入 PostgreSQL。完成後部署者應移除 bootstrap token；`orbitctl owner init`
  仍是 TTY fallback。OPS-01 的正式 TLS、secret custody、restart/production 驗收
  不由此頁面測試宣稱完成。

## M1 authentication shell（RBAC-03）

- M1 僅提供 `/login` 密碼→MFA 流程、Cookie session restore/logout 與最小的
  authenticated access summary；Owner/Admin 使用與 Android 相同的 users/password hash。
- User 即使提交有效一般帳密仍收到 generic denial；不得建立 Console session。
- MFA challenge/session 使用 Secure/HttpOnly/SameSite=Strict `__Host-` cookies，
  exact `server_settings.console_origin`、double-submit CSRF logout；前端不保存 Bearer token/localStorage。
- M1 不含 dashboard、users/devices/audit/settings/backups 資料頁或管理 API；
  下方 Console IA 與完整操作功能依 M3 實作。靜態 `/403` route 提供可及的通用拒絕頁，
  不觸發資料查詢且不回顯帳號或位置資料。2026-11-24 已用隔離 HTTPS live Chrome DevTools
  驗收登入、MFA、User generic denial、logout/revocation 與 `/403`；正式部署仍需在自有 origin 驗收。

## Console IA（M3）

### ADMIN-02 implementation status

- `/` 是登入後的管理總覽，先讀取 server `/admin/access/me`，確認 `owner/admin` 及
  `admin.overview.read` 後才載入 `/admin/overview`；這些前端 hints 不代替 API 的逐次授權。
- 目前只顯示伺服器回傳的在線裝置、已認證 WebSocket 連線、近 5 分鐘上報總量及產生時間；
  不顯示 coordinates、速度、Place、行程、帳號或設備識別資料。零值只在 API 明確回傳時呈現。
- 401、403、loading、server/schema error、offline 均有明確狀態及適當重試/登入導引。
  `GET /health` 是獨立的公開 liveness 頁；管理頁不會用公開 health response 假造管理數據。
- Vitest/strict TypeScript 已通過；2026-11-25 以隔離最新版本環境完成 Owner/Admin live-browser acceptance：
  導覽與 `/admin/overview` 均成功，ADMIN-02 browser gate PASS。

### ADMIN-03 user-management implementation status

- `/users` 先讀取 `/admin/access/me`，必須由伺服器回傳 `owner/admin` 與
  `admin.users.status` capability，才請求 `/admin/users`；列表採 server-side UUID cursor、
  每頁最多 50 筆，只呈現一般 User 的 `id`、`display_name`、`status`、`created_at`。
- 停權/恢復要求 5–250 字理由，使用 same-origin Cookie + CSRF；後端再次驗證角色、
  session/elevation 與最近 5 分鐘 MFA，只能操作 `role=user`，並撤銷/更新 session revision
  及寫 audit。403 顯示權限或 recent-MFA 已過期的安全提示；不顯示 email、私人位置、速度、
  Place 或行程。
- Loading、empty、401、403、API/schema、offline/retry、操作成功/失敗均有 UI 處理。
  Console automated tests 23/23、strict TypeScript/Vite build PASS；2026-11-25 browser
  acceptance 確認僅列一般 User，Admin 帳號不出現在清單；合成 User 停權/恢復後 UI 與 audit 更新，ADMIN-03 browser gate PASS。

### ADMIN-03 device-summary implementation status

- `/devices` 先讀取 `/admin/access/me`，確認 Owner/Admin 與 `admin.devices.read` 後才請求
  `/admin/devices`；API 交易內重新驗證 Instance、session/elevation、revision、expiry、idle 與 device。
- 採 server-side cursor pagination；`device_ref` 是小寫 64 字元 SHA-256 pseudonym，不回傳 raw device UUID、
  user/device name、user ID、email 或位置欄位。回傳欄位只限 `device_ref`、platform、app_version、
  status、last_seen_at、battery_pct；電量只在裝置明確同意 `battery_shared` 時有值。
- UI 將 `active` 呈現為「已註冊」，不推論為在線；null battery 顯示「未提供」。
  Loading、empty、401、403、schema/API error、offline/retry 均有明確狀態；不提供修改裝置或位置資料操作。
- PostGIS/HTTP authorization and privacy tests PASS；Console device-summary tests are included in
  the 38/38 ADMIN-02/03/04 suite and strict TypeScript/Vite production build. 2026-11-25 isolated
  Owner/Admin browser acceptance loaded `/devices` and its authorized API successfully.

### ADMIN-04 audit implementation status

- `/audit` 先讀取 `/admin/access/me`，確認 Owner/Admin 與 `admin.audit.read` 後才請求
  `/admin/audit-events`；使用 server-side decimal bigint cursor，每頁最多 50 筆。
- 僅呈現嚴格驗證的 ID、actor、action、target、result、request ID、時間欄位；不顯示
  free-text reason、metadata、credential/token、request body 或任何位置資料。錯誤、未登入、
  無 capability、離線、empty 與 retry 狀態均有明確處理。
- ADMIN-04 `/audit` Console 測試 28/28、strict TypeScript 與 Vite production build PASS；
  2026-11-25 isolated Owner/Admin browser acceptance loaded `/audit`; synthetic suspend/reactivate
  actions appeared as minimal audit rows without reason or metadata.

### ADMIN-04 service-health implementation status

- `/services` 先讀取 `/admin/access/me`，確認 Owner/Admin 與 `admin.services.read` 後才請求
  `/admin/services`；公開 `/health` liveness/readiness 頁不會替代管理依賴探針。
- 目前只顯示 Orbit Server API、PostgreSQL、Redis 的健康狀態與檢查時間；探針錯誤細節、
  DSN/連線字串、憑證、metadata 與位置資料不會回傳或呈現。API/依賴錯誤、未登入、
  無 capability、離線、empty 與 retry 狀態都有明確處理。
- Services API 的 Owner/Admin capability、匿名/錯誤 Origin/User denial 和錯誤隱藏測試通過；
  Console `/services` automated tests 32/32、strict TypeScript/Vite build PASS。
  2026-11-25 isolated Owner/Admin browser acceptance loaded `/services` and its authorized API.

### ADMIN-04 settings deployment snapshot

- `/settings` 先讀取 `/admin/access/me`，確認 Owner/Admin 與 `admin.settings.read` 後才請求
  `/admin/settings`。只顯示 registration mode、invite code 是否已設定、history policy、
  HTTPS map style URL、push provider configured 狀態；絕不回傳或呈現密鑰明碼。
- 目前值由部署設定提供，頁面明示需重新部署。PATCH 僅接受 whitelist 且通過 role-specific
  capability/recent-MFA/CSRF/值域檢查，現階段回 409 `REDEPLOY_REQUIRED`，不儲存無 runtime effect
  的值；Admin limited write 白名單尚未啟用。
- Backend auth/HTTP tests 與 Console 42/42 tests、strict TypeScript/Vite build PASS；
  2026-11-25 isolated Owner/Admin browser acceptance verified secret-free effective settings and
  redeploy notice. Settings dynamic write remains intentionally unavailable (`409 REDEPLOY_REQUIRED`).

### ADMIN-04 backup-status page

- `/backups` 先讀取 `/admin/access/me`，確認 Owner/Admin 與 `admin.backups.read` 後才請求
  `/admin/backups`；response 僅接受 strict `status/last_success_at/expires_at` 欄位。
- 目前 repository 沒有 backup runner/state manifest，故顯示 `not_configured` 與 null 時間，並明確說明
  不代表外部備份不存在。頁面不提供 archive/path、下載或一鍵 restore；恢復須由獨立 CLI／人工確認流程完成。
- Backend admin/auth/HTTP tests 與 Console `/backups` 4/4 tests pass；strict TypeScript/Vite build、
  OpenAPI contract-check 驗證見 goal-progress。2026-11-25 browser acceptance verified `not_configured`
  and null timestamps without archive/path/download controls. OPS-01 backup automation/restore drill
  remains unimplemented.

### ADMIN-04 notification status

- `/notifications` 先確認 `/admin/access/me` 與 `admin.notifications.read`，再請求聚合健康端點；
  exact DTO 僅接受 `provider/queue_depth/failed_5m/generated_at`。
- UnifiedPush 是 Orbit 唯一且必要的 provider；缺少部署設定時 Server
  fail-closed，健康 DTO 可回報 `provider=not_configured` 作為診斷狀態；
  0 計數不代表外部供應商健康或曾傳送通知。
- Console 不顯示訊息本文、收件人、位置或憑證，也沒有測試傳送控制。匿名/User 拒絕、capability-first、
  extra-field/privacy、未知 provider 拒絕與未設定提示有 5/5 專項測試；Console suite 51/51、
  strict TypeScript/Vite production build 與 OpenAPI contract-check（46 warnings）PASS。
  2026-11-25 isolated Owner/Admin browser acceptance verified `not_configured` and internal-queue-only counts.

### ADMIN-04 sanitized logs feed

- `/logs` 先檢查 `/admin/access/me` 與 `admin.logs.read`，再以 cookie/no-store 讀取
  `/admin/logs?limit=50&cursor=...`。API 僅輸出白名單 event code、level、time、ID 與有限 request duration；
  raw message 和任意 slog attributes 永不進入管理 feed。
- 最多保留 process-memory 500 筆，重啟即清空；頁面明確提示不是 durable logs、監控或 alerting，
  stdout 仍需部署端收集。頁面不呈現 request path、body、user identity、credentials 或位置資料。
- `admin.logs.read` Owner/Admin capability、匿名/User denial、strict parser、pagination/privacy tests
  與 Console `/logs` automation 通過；2026-11-25 isolated Owner/Admin browser acceptance verified allowlisted
  event/duration only, with no raw messages. OPS-02 structured logging/retention remains unimplemented.

| 路由 | 顯示內容 | 角色 | 不可顯示 |
|---|---|---|---|
| `/login` | 登入、MFA 流程 | 未登入 | 認證洩漏細節 |
| `/` | 在線裝置總數、定位上報速率、API/WS 健康、儲存概況 | owner/admin | 精確位置 / 私人地址 |
| `/users` | 會員帳號狀態、建立時間、停權/解禁 | owner/admin | 歷史路線 / 精確座標 |
| `/devices` | 匿名裝置參照、註冊狀態、同意分享的電量、版本、最後回報 | owner/admin + `admin.devices.read` | 使用者/裝置識別資料、位置座標 |
| `/services` | API/PostgreSQL/Redis 狀態與檢查時間 | owner/admin + `admin.services.read` | DSN / 連線錯誤 / 憑證 |
| `/logs` | 有界記憶體白名單事件碼、等級、時間與請求耗時 | owner/admin + `admin.logs.read` | 原始訊息/attrs、使用者識別、路徑/body、憑證、位置 |
| `/notifications` | 推播設定與聚合內部佇列狀態；未設定時明示 `not_configured` | owner/admin + `admin.notifications.read` | 私人訊息、收件人、位置、憑證、測試傳送 |
| `/audit` | 管理事件 ID、actor/action/target/result、請求 ID、時間 | owner/admin + `admin.audit.read` | 自由文字理由 / metadata / credential / token / 座標 |
| `/invitations` | 「註冊與邀請」區塊（私人邀請／開放註冊／停止註冊；私人邀請時選擇白名單或所有使用者可邀請）、建立一次性邀請並顯示本機 QR 與 `orbit://invite` 連結、本人邀請清單與撤銷 | owner/admin + `admin.invitations.manage`；改註冊方式僅 Owner | 已建立邀請的 code（只在建立當下顯示一次）、受邀者 email |
| `/settings` | 非密鑰部署設定/configured 狀態；標示需重新部署 | owner/admin + `admin.settings.read` | invite code、MFA/DB/push secret 明碼 |
| `/backups` | 備份狀態與可驗證時間；未設定時明示 `not_configured` | owner/admin + `admin.backups.read` | archive/path、下載、一鍵還原、明文位置資料 |

> Dashboard 的「位置事件」只顯示整體計數，不提供「全員即時定位圖」。因為管理員不自動具有好友的私人位置授權。

## 主要 UI 狀態

- Loading：skeleton；Empty：插畫不必要，給出可操作引導；Error：Snackbar + retry；Offline：系統不可達提示；Forbidden：403 專用頁；MFA Expired：導回登入。
- Table：Server-side pagination/filter/sort；有明確 loading、empty；敏感欄位盡量脫敏；破壞性操作 Dialog 再確認，要求 reason。
- Service charts：只有真實 API 指標才繪製，不可假造展示數字；圖上標示刷新時間和時間區間。

## 示意資訊架構

```text
AppShell
├── TopAppBar: 服務名稱、環境、目前帳號、登出
├── NavigationRail / Drawer
│   ├── Overview
│   ├── Users
│   ├── Devices
│   ├── Services
│   ├── Logs
│   ├── Notifications
│   ├── Audit
│   ├── Settings
│   └── Backups
└── MainContent
    ├── PageHeading
    ├── Filters/Actions
    ├── Cards/DataTable/Charts
    └── Snackbars + ConfirmationDialogs
```

## Access Control

- 僅 `owner`/`admin` 可登入；`user` 即使知道正確帳密也不能建立 Console session。Owner 可指派 Admin，Admin 只操作 User；依 `docs/25-rbac-access.md` 驗證 capability。
- 對所有 API 以 server session 決策權限，不能透過變更 JS state 提權；需 401/403 測試。
- 高風險操作 MFA re-auth / recently-authenticated gate；console session 設置 idle timeout。

## Console 品質要求

- WCAG 2.2 AA 作為設計目標；焦點可見、keyboard navigation、focus trap、toast `aria-live`、表格 caption/header。
- 360–1920px 響應式，支援 200% 字級縮放；色盲狀態有圖示/文字輔助。
- E2E 測試：登入、RBAC 拒絕、停權確認、服務無資料、Token 過期、斷線重試。


## v0.4 統一帳號／雙端權限

- Console Login 使用和 Android 相同 `users` 帳密資料，**不是另一套 Admin 帳號庫**；完成強制 MFA 後才建立 Cookie Session。
- 所有管理頁都顯示本 Instance 名稱/ID（縮寫）和目前角色，不能因手機已登入 A Instance 就自動登入 B Instance 的 Console。
- Owner 專屬 `Roles` 設定頁支援 User→Admin、Admin→User（必須 recent MFA、操作理由與 audit）；轉移 Owner 提供獨立高風險確認流程。Admin 不顯示也不得呼叫角色操作；User 連 Console 起始 Dashboard 都不能載入。
- 同源 Cookie CSRF + SameSite + Origin validation；不要把 access token 存 localStorage。所有表格與 API 禁止包含私人 Place 或 lat/lon。
- App `feature/admin` 使用同一套能力矩陣，但 session 型態不同；Web React/TypeScript 與 Android Kotlin 主題和語意完全遵循 `design/mocha.tokens.json`。
