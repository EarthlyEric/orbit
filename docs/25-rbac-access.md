# 25 — 單 Instance 三角色 RBAC / 跨端管理驗證（M1–M3）

## 唯一有效角色集合

角色 Enum 固定為 `owner`、`admin`、`user`（UI 分別顯示 Owner、Admin、User）。使用者原文的 `Owener` 視為 `Owner` 拼字修正。**不再使用** v0.3 的 `operator` / `auditor` 獨立登入角色；維運與稽核能力以 Owner/Admin 內部操作權限表表示。每個使用者在**所屬 Instance** 有且只有一個有效角色。角色不是跨伺服器的。

| Capability | Owner | Admin | User |
|---|:---:|:---:|:---:|
| Android 一般定位／好友功能 | ✓ | ✓ | ✓ |
| 以相同帳密登入 Orbit Console（再通過 MFA） | ✓ | ✓ | ✗ |
| Android App 顯示管理入口＋通過 step-up 後使用 | ✓ | ✓ | ✗ |
| 服務健康狀態（`admin.services.read`）、匿名化裝置摘要（`admin.devices.read`） | ✓ | ✓ | ✗ |
| 推播聚合狀態（`admin.notifications.read`） | ✓ | ✓ | ✗ |
| 系統日誌白名單 feed（`admin.logs.read`） | ✓ | ✓ | ✗ |
| 管理一般 User（停用、啟用） | ✓ | ✓ | ✗ |
| 查看去識別化稽核日誌 | ✓ | ✓ | ✗ |
| 查看非密鑰部署設定（`admin.settings.read`） | ✓ | ✓ | ✗ |
| 動態設定寫入 | 尚未啟用；目前部署設定 PATCH 回 409 需重新部署 | 尚未啟用；`.write.limited` whitelist 尚未定義 | ✗ |
| 指派／移除 Admin | ✓ | ✗ | ✗ |
| 轉移 Owner、修改高風險全域設定 | ✓（再驗證） | ✗ | ✗ |
| 備份狀態／操作演練資訊 | ✓ | ✓（唯讀） | ✗ |
| 以管理身分讀取他人精確位置／歷史／家地址 | ✗ | ✗ | ✗ |
| 設定一般 User 的註冊邀請權限 | ✓ | ✓ | ✗ |
| 發出／撤銷一次性密碼重設碼（`admin.users.password_reset`；Owner→Admin/User、Admin→User，不可對自己或 Owner；兌換後該帳號 inbound 分享暫停，ACCOUNT-03） | ✓ | ✓（僅 User） | ✗ |

**重要**：最後一行不妨礙 Owner/Admin 以**一般好友身分**取得分享人明確授權的資料；此時必須通過與 User 完全相同的 SharingGrant/Place scope 檢查，不能藉管理角色繞過。

## Owner 初次建立與角色生命週期

1. 全新 Instance 初次啟動時沒有 Owner，不能用公開註冊自動奪取 Owner。部署者可從 exact
   `server_settings.console_origin` 的 Console `/setup` 使用一次性的 `ORBIT_BOOTSTRAP_TOKEN`
   完成 Owner email、強密碼與 MFA enrollment；也可使用交互 CLI `orbitctl owner init`
   作為 TTY fallback。兩者都禁止環境變數預設密碼或固定 demo 管理帳號；Console challenge
   不自動登入，TOTP secret 只會以 `ORBIT_MFA_ENCRYPTION_KEY` 加密後儲存。RBAC-01
   保留一次性 bootstrap 與 TTY fallback；RBAC-03 Console authentication shell 與 live
   Chrome browser acceptance 均已通過。
2. Bootstrap 後實例只有一位有效且已 enrollment MFA 的 Owner。資料庫約束不允許刪除、停權、降級最後一名 Owner 或移除其 MFA。RBAC-05 Owner transfer 已由獨立高風險交易實作；資料庫仍以延遲約束維持恰一位 active Owner 與 MFA。
3. RBAC-02 已提供內部 Owner-gated User↔Admin role transition；不允許指定 Owner 或自我變更。
   初次 Admin provisioning/MFA enrollment 仍須由 Owner 使用 TTY
   `orbitctl admin provision`（或 `orbitctl admin mfa enroll`）完成，不提供 self-enrollment。
   M3 RBAC-05 另提供 Owner-only role HTTP route；角色異動不代替初次 MFA enrollment。
   Console 管理資料/API 仍屬 M3 後續切片。
4. Owner 本人的密碼或驗證器遺失時沒有網路復原路徑（管理員重設碼不可指定 Owner）；只能由
   具主機與資料庫存取權者以 TTY `orbitctl owner reset-password`／`orbitctl owner mfa reset`
   重設（ACCOUNT-04），兩者撤銷 Owner 全部 session 並寫 audit。
   Backend step-up endpoint、Android auth client 與 RBAC-04 App 管理導覽/elevation lifecycle UI
   已交付；live Chrome checkpoint 已通過。UI 不提供尚未交付的 M3 管理資料 API。
4. `PUT /admin/users/{id}/role` 會在同一 transaction 重新驗證 current Owner、
   recent MFA（≤5 分鐘）及 target，更新 `auth_revision`、撤銷目標 sessions/elevations/challenges，
   並寫入 `admin_audit_events`。不可透過此路由指定 Owner 或變更自己。
   Console Cookie 請求需 exact Origin + double-submit CSRF；Android 請求需本 Instance elevation。
5. `POST /auth/register` 永遠建立 `user`。後端不接受 request-body role、JWT 中由客戶端指定的 role、或 Android 端本地角色寫入作為授權依據。
6. 動態註冊邀請使用獨立的 `can_invite_users` 使用者權限，預設關閉並由目前有效的 Owner/Admin 設定。建立邀請時後端逐次驗權；邀請不建立好友、分享或位置權限。完整決策見 ADR 0023。

## 同一帳號密碼，跨端不同 Session

- Android 一般登入使用 `POST /auth/login`（同一份 users / Argon2id hash）。Console 入口使用 `POST /admin/auth/login` 先驗證**同一組 email/password**，`role ∈ {owner, admin}` 才可繼續 MFA challenge；`user` 必須拒絕（401/403 的外部回應遵守不洩漏帳號存在性）。
- Web Console：RBAC-03 已完成同一組帳密 + Owner/Admin TOTP challenge，建立獨立
  `__Host-` Secure/HttpOnly/SameSite=Strict Cookie session；logout 驗證精確
  `server_settings.console_origin` 與 double-submit CSRF。Live Chrome DevTools 驗收確認 User generic HTTP 401、
  Admin login+MFA、cookie flags、logout/revocation 與 accessible `/403`；Owner 同帳密 Console
  login/MFA 由 `TestOwnerCanCompleteConsoleLoginWithSameAccountAndMFAIntegration` PostGIS integration test 驗證。
  M3 敏感管理操作仍需 recent step-up。不能把 Android refresh token 轉貼到 Web。
- Android：登入後 Owner/Admin 看到「管理功能」入口；點擊需以**同一帳號的密碼 + MFA** 進行近期 step-up（`POST /admin/access/step-up`），得到短效且僅可存於記憶體的 elevation token，綁定使用者、裝置、Instance、session，TTL ≤ 5 分鐘；不得把一般 access token 視為管理憑證。App 每 5 秒以 `GET /admin/access/me` 重新驗權；到期、Activity 進入背景、離開管理頁／登出／切換 Server 或伺服器撤權時清除 elevation 並鎖定。可選擇在已完成 step-up 的同一裝置中再用生物辨識解鎖**UI**，但不得只靠指紋略過伺服器授權。
- App 內管理 API 必須檢查短效 admin elevation Bearer + 當前角色/操作 capability；Console 管理 API 檢查管理 Cookie。兩者權限判斷共享同一 Go Policy 層。
- App 管理區到期／登出／切換 Server／鎖屏時間逾限／降權時立即鎖定並清除 elevation；敏感操作還需再驗證，避免 MFA 只在首次登入被使用。
- 使用者管理頁／App 導航的隱藏僅是 UX，**不能取代後端每次請求授權**。

## 建議 API（HTTP contract 於 `contracts/openapi.yaml`）

- `GET /api/v1/me` 增加 `role`、`capabilities`（僅提供 UI 可用能力，最終仍以 server policy 為準）。
- `POST /api/v1/admin/access/step-up`：Android 管理解鎖，同一帳密與 TOTP，受 rate limit 與 MFA policy 保護。
- `GET /api/v1/admin/access/me`：返回目前管理 session 的 role/capabilities，不含 secrets；可用 Cookie 或 elevation Bearer。
- `GET /api/v1/admin/users`、`POST /api/v1/admin/users/{id}/suspend|reactivate` 等管理 API；capability 按角色判斷。
- `PUT /api/v1/admin/users/{id}/role`：只可由 Owner 使用 recent MFA、必須有理由，不能將任何人設為 Owner；Owner 轉移走獨立高風險流程（M3）。
- `POST /api/v1/admin/owner/transfer`：Owner 專用，須 recent MFA + target Admin 密碼與 fresh TOTP；需明確二次確認，交易原子性與 audit。
- RBAC-03 已實作 `POST /api/v1/admin/auth/login`、`POST /api/v1/admin/auth/mfa/verify`、
  `POST /api/v1/admin/auth/logout`、`GET /api/v1/admin/access/me`，延用同一份憑證資料庫。
  新 Admin 的初次升權/MFA enrollment 與既有 Admin 的補 enrollment 維持 Owner TTY 流程；
  RBAC-05 HTTP role route 只變更角色，不會替目標建立 MFA。Full admin data APIs/UI 仍屬 M3。

## 驗收範圍與實作狀態（2026-11-24）

- RBAC-01 已完成註冊固定 `user`、TTY Owner bootstrap/TOTP enrollment、secret 加密、
  恰一 active Owner/MFA DB invariant 及不得移除最後 Owner。
- RBAC-02 已完成三角色 capability policy、`/me` server-computed UI hints、內部 Owner-only
  User/Admin role transition 與 revision/session invalidation。
- RBAC-03 Go/PostGIS/HTTP/Console tests、TTY enrollment 與 live Chrome DevTools acceptance
  均已通過。Live UI 驗證 User generic-deny、Admin password+MFA、cookie/logout/revocation、
  no non-admin APIs 及 `/403` 可及性；Owner 同帳密登入/MFA 另由 `TestOwnerCanCompleteConsoleLoginWithSameAccountAndMFAIntegration`
  驗證。
- RBAC-04 Android entry 與 `AdminAccessPage` 已交付：User direct-route/step-up 被拒且一般 session
  保留；Owner/Admin 同帳密+fresh TOTP 才能取得 ≤5m memory-only elevation；Owner entry、manual
  lock、expiry、Activity background、每 5 秒 server role recheck/demotion 測試通過。後端每次請求
  驗證 elevation/session/role/Instance/revision。Admin data APIs/UI 仍未實作；capability hints 不代表這些管理能力已可使用。
- RBAC-05 role/Owner lifecycle backend PASS：Owner recent-MFA role endpoint（Console CSRF/Origin 或
  Android elevation）、non-Owner/wrong-Origin/revoked-session denial、成功 mutation audit、
  stale-MFA 拒絕、目標 Admin password+fresh-TOTP Owner transfer、單一 Owner invariant、
  原 Owner sessions/elevations/challenges revocation 由 PostGIS integration 驗證。

## 稽核與隱私

日誌記錄 actor、role、capability、target、request_id、result 和時間；不含密碼、MFA code、token、精確位置、私人 Place。針對管理登入、step-up、角色變更、拒絕存取、跨 Instance session 拒絕建立負向測試。Console 不提供私人座標查詢 API。

## 驗收條件

- RBAC-01：註冊永遠建立 User；Owner 只能透過一次性 CLI 初始化並完成 MFA enrollment；
  第二次 bootstrap、移除最後 active Owner 或其 MFA 必須失敗。
- RBAC-02：只有目前有效 Owner session 可變更 User/Admin role；revision 遞增並立即撤銷
  目標 sessions；不能設定 Owner 或自我變更。Capability hints 不是授權。
- RBAC-03：Owner/Admin 使用同一帳密後必須 TOTP；User 即使正確密碼仍 generic-deny；
  challenge/session/cookie/Origin/CSRF/logout 均有 Go/PostGIS/HTTP/Console tests。
- RBAC-04/ADMIN-01：User 不可解鎖 App 管理區；direct-route 失敗不撤銷一般 session；
  Owner/Admin step-up、≤5m expiry、背景/登出/切服/撤權鎖定均有 API37 測試。
- RBAC-05: Owner-only role mutation/Owner transfer backend, recent MFA, target reauthentication,
  audit/revocation and exactly-one-Owner DB invariant are implemented and integration-tested.
- ADMIN-02/03/04 APIs/Console pages have automated coverage and isolated latest-code Owner/Admin
  live-browser acceptance (2026-11-25). User login is denied; role-specific capabilities are enforced;
  User status changes and minimal audit display were browser-verified. M3 remains in progress because
  Android admin data pages, OPS-01/02 deployment/backup/monitoring acceptance and M3-ACCEPT remain.
  Backup `not_configured` is not evidence of a successful backup or restore; notification
  `not_configured` is not evidence of external provider health or successful delivery.
- RBAC-04：Owner/Admin App 入口可見但未 step-up 直接調 Admin API 被拒；過期／登出／切服立即鎖定，已由 API37 UI tests 驗收。
- RBAC-05：角色降級後現有 Console Cookie、App admin elevation 和 WS 訂閱授權失效；無 race 漏洞。
- RBAC-06：Owner/Admin 沒有私人 SharingGrant 仍不得取得他人座標／Place，MFA 和管理角色不創造位置特權。
