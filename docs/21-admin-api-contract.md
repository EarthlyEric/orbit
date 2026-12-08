# 21 — Admin Console 營運 API 與 RBAC 契約（M3）

## 原則

- 路徑前綴 `/api/v1/admin`。所有請求必須有已完成 MFA 的管理 session（Console Cookie 或 Android 短效 elevation），並依 operation 驗證角色。
- Console Cookie 的可寫操作需 CSRF token（Android Bearer elevation 以 token/session binding 與 Origin 適用規則防護）；敏感操作（停權、改保留策略、備份/還原）要求近期完成 MFA re-auth 或重做密碼/MFA。
- 不提供任意使用者 `lat/lon`、地圖回放、家庭住址或位置歷史 endpoint；Admin Overview 只讀取聚合資訊。
- 管理操作寫 `audit_events`（actor/action/target/result/request_id），不能把 secrets 或原始位置放到 metadata。

## API 表

| Method | Route | Role | 返回 |
|---|---|---|---|
| GET | `/admin/overview` | owner/admin + `admin.overview.read` | `active_devices`（近 2 分鐘有回報）、目前已認證 WS 連線、去重後近 5m 上報總量及 `generated_at`；僅聚合，不含 user ID/座標/速度/Place |
| GET | `/admin/users?limit=50&cursor=...` | owner/admin + `admin.users.status` | 只列 `role=user`；欄位嚴格限 `id`, `display_name`, `status`, `created_at`，不含 email、role、位置或位置衍生資料；以 UUID cursor 分頁 |
| POST | `/admin/users/{id}/suspend` | owner/admin + `admin.users.status` + recent MFA | target 必須為一般 User；`reason` 必填且 5–250 字；成功後遞增 `auth_revision`、撤銷該 User sessions 並寫 audit，204 |
| POST | `/admin/users/{id}/reactivate` | owner/admin + `admin.users.status` + recent MFA | target 必須為一般 User；`reason` 必填且 5–250 字；寫 audit，204 |
| GET | `/admin/devices?limit=50&cursor=...` | owner/admin + `admin.devices.read` | 伺服器分頁的匿名裝置健康摘要：SHA-256 `device_ref`、platform、app_version、status、last_seen_at、battery_pct（僅 `battery_shared=true`）；不含 raw device UUID/name、user ID/name/email、座標、速度或 Place。`active` 是註冊狀態，不代表在線；read 不要求近期 MFA |
| GET | `/admin/services` | owner/admin + `admin.services.read` | `api`, `postgres`, `redis` 的 `name, status, updated_at`；探針錯誤、DB/Redis 連線字串與憑證均不回傳 |
| GET | `/admin/settings` | owner/admin + `admin.settings.read` | 非密鑰有效部署設定及 configured 狀態；read-only，不要求 recent MFA |
| PATCH | `/admin/settings` | Owner `admin.settings.write` / Admin `admin.settings.write.limited` + recent MFA + Cookie CSRF | 嚴格 whitelist/value validation；目前部署設定回 `409 REDEPLOY_REQUIRED`，不做無效寫入 |
| GET | `/admin/backups` | owner/admin + `admin.backups.read` | 僅備份狀態、上次成功時間、大小（可選）、過期時間；不提供 archive/path/下載。Repo 尚無 runner/manifest 時回 `not_configured` 與 null 時間；不推論外部備份不存在 |
| GET | `/admin/notifications` | owner/admin + `admin.notifications.read` | 推播狀態聚合；尚未設定 provider 時回 `not_configured`，不得宣稱外部供應商健康或傳送成功 |
| GET | `/admin/logs?limit=50&cursor=...` | owner/admin + `admin.logs.read` | 僅讀取 bounded process-memory allowlisted event code、level、time、request duration；不回 raw message/attrs；最多保留 500 筆且重啟清空，不替代 OPS-02 durable logs |
| GET | `/admin/audit-events?limit=50&cursor=...` | owner/admin + `admin.audit.read` | 分頁 ID/Actor/Action/Target/Result/Request ID/時間；bigint ID 與 cursor 為十進位字串，交易內重驗目前 Instance 與 session/elevation。嚴格 DTO 不回傳自由文字 `reason`、metadata、憑證、request body 或位置資料 |
| GET | `/admin/registration-policy` | owner/admin + `admin.invitations.manage` | `{registration_mode, invitation_creators}`；不含 invite code |
| PUT | `/admin/registration-policy` | owner/admin + `admin.invitations.manage` + recent MFA + Cookie Origin/CSRF；改 `registration_mode` 另需 Owner `admin.settings.write` | 嚴格 body `{registration_mode, invitation_creators, reason}`；無變更不寫入；有變更寫 `admin.registration_policy.changed` audit（target `server_settings`），即時生效、免重啟（ADR 0025） |
| POST/DELETE | `/admin/users/{id}/password-reset-codes` | owner/admin + `admin.users.password_reset` + recent MFA + Cookie Origin/CSRF（或 Android elevation）；Owner→Admin/User、Admin→User；不可對自己或 Owner | POST 嚴格 body `{reason}`，201 `{code, expires_at}`（no-store、30 分鐘、單次）；DELETE 撤銷未用碼（204/404）；audit `admin.user.password_reset_issued`／`_revoked`（ADR 0030 §3、ACCOUNT-03） |
| PUT | `/admin/users/{id}/role` | Owner + recent MFA + reason | user/admin 角色變更；原有 session/elevation 立即撤銷，寫入 audit |
| POST | `/admin/owner/transfer` | Owner + recent MFA + target Admin password/TOTP + explicit confirmation | 原子轉移 Owner、revocation 與 audit |

## 典型回應（合成數字示意）

```json
{
  "active_devices": 12,
  "ws_connections": 9,
  "location_ingest_5m": 35,
  "generated_at": "2026-11-20T07:00:00Z"
}
```

這些是**僅供契約示例的數字**，正式控制台在無真實數據時須顯示 Empty / 未知，不能使用示例填充。

`GET /admin/overview` 已於 ADMIN-02 backend slice 實作。所有值由服務端聚合；在線窗口為 2 分鐘、
上報窗口為 5 分鐘，WebSocket 數值只計算目前通過認證的連線。資料庫查詢不讀取位置欄位。
Owner/Admin 每次請求都由服務端重新計算 role/capability；Console Cookie 使用同源 GET，Android
使用目前 Instance 綁定的 elevation bearer。其他管理資料 endpoints 和 Console Dashboard 尚未完成。

```json
{
  "items": [
    {"name": "api", "status": "healthy", "updated_at": "2026-11-20T07:00:00Z"},
    {"name": "postgres", "status": "healthy", "updated_at": "2026-11-20T07:00:00Z"},
    {"name": "redis", "status": "degraded", "updated_at": "2026-11-20T07:00:00Z"}
  ]
}
```

## 設定變更保護

- 更新時 server 嚴格 whitelist key；禁止 JSON 任意 merge 到 config。
- Registration mode 由 `/admin/registration-policy` 動態管理（見 ADR 0025）；`/admin/settings` GET 回傳的 `registration_mode` 與其同源。其餘 map style 等仍來自部署設定，history retention 尚未由 M4 history subsystem 消費，push provider 尚未有 runtime adapter。GET 只回非密鑰值、invite-code configured boolean、history/provider configured flags 與 `requires_redeploy=true`；絕不回傳 invite code 或其他 secret。
- 目前 `PATCH /admin/settings` 驗證 role capability、recent MFA、Cookie CSRF、允許欄位與值域後，明確回 `409 REDEPLOY_REQUIRED`，提示更新部署設定並重新部署；不把值寫入 DB 或回報假成功。啟用任何動態寫入前，須先接上實際 runtime consumer 並另行驗收。
- Admin 的 `.write.limited` 欄位白名單尚未啟用；在提出有實際 runtime effect 且安全界線明確的 ADR 前，不授予 Admin 動態設定寫入。
- `map_style_url` 只做 syntactically safe HTTPS URL 驗證；server 不會 dereference/fetch 此 URL，因此允許 operator 自架 host。不得在後端任意抓取 URL。Android M2 使用 Google Maps SDK，忽略此欄位。
- `history_retention_max_days` 降低上限時，後台執行合規清理；提升上限不自動幫任何使用者啟用歷史。
- 任何還原備份都須由獨立 CLI/人工確認流程完成；M3 Web 控制台僅提供「備份狀態及演練資訊」，不提供一鍵還原危險按鈕。

### 備份狀態可見性

- 目前 repository 尚無 backup runner 或 server-visible state manifest。`GET /admin/backups` 因此回
  `status=not_configured`、`last_success_at=null`、`expires_at=null`；這只表示 Orbit Server 無可驗證的備份狀態，
  不代表外部備份不存在，也不構成 OPS-01 或 restore drill 驗收。
- API 僅回 strict metadata DTO；不回 archive、filesystem path、DSN、credential、location 或 private data。

## 管理員登入與 MFA

M1 RBAC-03 已交付以下 authentication routes：`POST /admin/auth/login` 驗證共用 users
帳密並建立短效 MFA challenge（不得給 privileged session），`POST /admin/auth/mfa/verify`
驗證 challenge 與 TOTP，成功後設定 session；`GET /admin/access/me` 只回傳 role 與
server-calculated capability hints；登出 `POST /admin/auth/logout` 撤銷 cookie session。
新 Admin 必須由 Owner 使用互動 TTY `orbitctl admin provision` 原子升權並 enrollment
TOTP；既有 Admin 可由 Owner 使用 `orbitctl admin mfa enroll` enrollment。兩個 command
都要求 Owner password+fresh TOTP，target Admin/User 必須驗證新 TOTP，且不提供 HTTP
role mutation 或 password-only self-enrollment。Owner 忘記密碼或遺失驗證器時只能在主機 TTY
執行 `orbitctl owner reset-password`／`orbitctl owner mfa reset`（ADR 0030 §4、ACCOUNT-04），
沒有任何網路路徑可重設 Owner；兩者撤銷 Owner 全部 session／admin session／elevation，並寫
`auth.password_recovered`（reason `host_cli`）或 `auth.mfa_reset` audit。使用者在 App 核准新裝置
（ACCOUNT-06）寫 `auth.device_link.approved`（actor=target=本人、固定 reason，不含代碼或裝置名稱），
稽核頁顯示「使用者核准新裝置登入」。

- MFA challenge cookie：`__Host-orbit-admin-mfa`，Secure、HttpOnly、SameSite=Strict、
  Path=/、無 Domain，最多 120 秒；challenge token 只以 SHA-256 hash 存資料庫，回應不含 token。
- Admin session cookie：`__Host-orbit-admin-session`，Secure、HttpOnly、SameSite=Strict、
  Path=/、無 Domain；絕對期限 8 小時、閒置 30 分鐘，伺服器每次檢查 active role、
  `auth_revision`、revocation 與 expiry。
- CSRF cookie：`__Host-orbit-admin-csrf`（非 HttpOnly、Secure、SameSite=Strict），
  logout 必須提交相同 `X-CSRF-Token` 並通過精確
  `Origin == server_settings.console_origin`。
  Login/MFA/logout 均檢查 exact Origin；不得信任任意 Host/X-Forwarded headers。
- M1 只含 authentication shell 與 App step-up UI；dashboard 與使用者/裝置/稽核/設定/備份等
  admin data APIs 仍屬 M3。Console `/403` 是不執行 API 查詢的通用拒絕頁。RBAC-04 App 管理
  導覽、memory-only elevation lifecycle UI 與 live Chrome acceptance 已完成；見
  `docs/goal-progress.md`。此不代表 M3 管理資料 API 已交付。


## v0.4 管理端身份規則

- 管理端 `owner/admin`，沒有 `operator`、`auditor` role；既有營運 read 操作由 owner/admin 負責，Owner 專有高風險 mutation。User 不能取得管理 session。
- Console 憑同一 users 帳密驗證後強制 MFA，設定安全 Cookie；Android App Admin 以 `POST /admin/access/step-up` 同帳密+MFA 換取 TTL ≤5m 的 device/session-bound elevation Bearer；兩者共享 Policy 而非同一 Session 儲存方式。
- `GET /admin/access/me` 返回 role/capabilities，用作 UI 能力呈現；不得信任 Client 提供 role。`PUT /admin/users/{id}/role` Owner-only 且只能指定 user/admin；`POST /admin/owner/transfer` Owner-only、recent MFA、二次確認、transaction 和 audit。
- `PUT /admin/users/{id}/role` 僅 Owner 可呼叫；Cookie 必須 exact Origin + double-submit CSRF，
  Android 必須使用本 Instance 的 elevation Bearer。伺服器在角色異動交易內重新驗證 active Owner、
  session/revision、MFA session/elevation 建立於最近 5 分鐘、目標角色與審計資料；不得透過此端點指派 Owner。
- `POST /admin/owner/transfer` 除 Owner recent MFA 外，要求目標既有 Admin 重新輸入自己的密碼與
  fresh TOTP，以及 `confirmation: "TRANSFER_OWNER"`。同一交易消耗目標 TOTP step、交換兩方角色、
  遞增 auth revision、撤銷兩方 sessions/elevations/challenges、寫入 audit；資料庫延遲約束確保始終恰有一位 active Owner。
- ADMIN-03 user list/status API 由目前 Owner/Admin capability、Console session 或 Instance-bound
  elevation 授權；讀取只列一般 User 的最小欄位，不要求 recent MFA。status mutation 在 DB transaction
  重新驗證 session/elevation/revision/device 與 5 分鐘 recent MFA，且只允許 `role=user` 的
  active↔suspended 轉換；Console Cookie mutation 必須 exact Origin + double-submit CSRF。
  停權會更新 `auth_revision`、撤銷該 User credentials 並 audit；此 API 不讀取或回傳位置、速度、
  Place、行程。
- 任何 admin API 的授權範圍都排除任意查看私人座標、速度、Place、行程。詳 `docs/25-rbac-access.md`。
