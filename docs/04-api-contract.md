# 04 — REST API 規約

> 實作狀態：M0 discovery/health 與所列 M1 AUTH/SERVER/RBAC/FRIEND/SHARE/ADMIN
> 任務已完成；M1-ACCEPT 的位置授權/撤銷 E2E 已由 LOC-02 PostGIS 測試補足。
> M2 LOC/WS/Android/MOTION 程式及自動測試已交付；M2-ACCEPT 的兩台實體 Android
> 裝置驗收 BLOCKED（目前只有 API37 AVD），不宣稱硬體通過。M5 Place 判定、geofence、
> inbox/SOS backend routes、Android interaction UI 與 API37 acceptance 已完成；仍保留
> physical device、production/live WebSocket 與外部 push provider 的明確限制。Console
> 首次 Owner bootstrap 另由 ADR0022 與下列 public setup endpoints 定義。
> RBAC-05 Owner role-change 與 Owner-transfer routes 已實作並通過 PostGIS/HTTP integration tests；
> ADMIN-02/03/04 管理 API 與 Console pages 已實作並通過自動測試；2026-11-25 使用隔離的最新版本
> 環境完成 Owner/Admin live-browser acceptance。M3 仍未完成：Android 管理資料頁、OPS-01/02 與 M3-ACCEPT 待辦。
> 其他未實作路徑仍回應 404。
> 所有回應設 `Cache-Control: no-store`。Discovery 的 `api_base_path=/api/v1`
> 必須相對部署 base prefix 組合，不能忽略 prefix。持久化驗收狀態見 `goal-progress.md`。

**Base**：`/api/v1`（唯 `/health/live`、`/health/ready` 直接位於根路徑）；**內容**：`application/json; charset=utf-8`；**規格源**：`../contracts/openapi.yaml`。所有時間採 RFC3339 UTC，座標採 WGS84 `lat`、`lon`（十進位），內部 DB PostGIS 以 `(longitude, latitude)` 建點。JSON 欄位以 `snake_case`。

## 驗證、授權與識別

- AUTH-01 API：公開註冊永遠建立 `user`，不接受 client role；`invite_only` 使用
  Instance-bound、hash-only、一次性動態邀請並在同一交易消耗。Registration mode 與 invitation
  policy 由 PostgreSQL `server_settings`/migration 015 管理，production 不接受環境變數
  static invite fallback。`open` 不需 code，`disabled` 拒絕註冊。Registration policy
  （mode + `invitation_creators`）每次請求從 DB 讀取，Console 變更免重啟（ADR 0025）。
  Discovery `registration_mode` 與 `/me` 的 `can_invite_users` 只是 UI 提示，後端逐次驗權。
- AUTH-01 密碼使用 Argon2id PHC（`m=19456 KiB,t=2,p=1`）；access/refresh 是獨立
  256-bit opaque Bearer tokens，資料庫只存 SHA-256 hash。Access 有效 15 分鐘；
  refresh/session 固定最長 30 天，rotation 不延長 session expiry。重用已輪換 refresh
  會立即撤銷該 session 並記錄最小化安全事件；logout 需當前有效 access token，立即撤銷該 session。
- 帳號識別為 `username`（ADR 0030、ACCOUNT-01）：ASCII 3–32 字元、小寫正規化、保留字與他人
  retired 名稱一律回 409 `USERNAME_UNAVAILABLE`（不區分原因）；Server 不再收集 email。migration
  018 後一個版本內 `/auth/login` 與 `/admin/auth/login` 的 `username` 欄位仍接受舊 email。
- Login 對正規化登入識別（username／過渡期 email）套用 process-local 5 次／15 分鐘節流；它不依賴可偽造的
  forwarded IP，重啟會重置，且不是多副本／網路層 DDoS 防護。
- Auth JSON 僅接受單一 JSON object、拒絕未知欄位，body 上限 8 KiB。認證端點回應皆
  `Cache-Control: no-store`；不得把 password/token 放 URL、一般 log 或明碼資料庫欄位。
- AUTH-01 的 Go API 與 AUTH-02 所需 `GET /me` 已完成；Android AUTH-02
  auth repository、Keystore token store、login/logout/session-expired UI 與 wire-contract
  tests 已實作。App 尚無已選取的 server profile；登入明確維持 disabled，待 SERVER-01
  接上使用者明確設定的 HTTPS server。沒有宣稱 Android 已連上實際 Orbit Server。
  Owner init/Console first-install bootstrap 與 M1 Console login/MFA shell 已交付；Android step-up backend/HTTP client/repository
  與 RBAC-04 Owner/Admin 管理入口/elevation lifecycle UI 已實作；`/devices` API 已交付；
  RBAC-05 role/Owner transfer 已交付，其餘 M3 管理資料功能未交付。
- Android AUTH-02：登入後短效 Bearer access token；refresh rotation；Android
  Keystore 加密儲存；登入資料只在記憶體處理。API context 未配置時不得顯示可用登入。
- Console：M1 RBAC-03 對 Owner/Admin 強制 MFA，使用 Secure/HttpOnly/SameSite=Strict
  `__Host-` cookies；challenge/session 不回傳 token，logout 驗證精確 `Origin` 與 CSRF。
  M3 state-changing 管理 API 仍須逐 endpoint policy authorization。
- 每個要求帶 `X-Request-ID`（可由 server 產生）；不可從 URL/query 傳 token。
- 非本人的資源必須 policy authorize，不只靠 UI 隱藏。管理 API 要求 `owner/admin` 角色與行動級權限（User 無權管理）；Console 需 Cookie + MFA，Android 需短效 admin step-up token。

## 共通回應

成功：2xx；建立：201；無內容：204；驗證失敗：400；未登入：401；已登入但無權限：403；資源不存在：404；重複/狀態衝突：409；速率過量：429；服務錯誤：5xx。

```json
{
  "error": {
    "code": "FORBIDDEN",
    "message": "Not permitted",
    "request_id": "req_example"
  }
}
```

錯誤不包含座標、token 或內部 SQL；404/403 用於隱藏資源存在性需一致化（依安全評估）。列表採 `limit`（預設 50、最大 100）和 `cursor`，回傳 `items` + `next_cursor`。

## HTTP 端點總覽（M0–M5）

| 方法 | 路徑 | 角色/守則 | 里程碑 |
|---|---|---|---|
| GET | `/health/live` | 公開，無敏感細節 | M0 |
| GET | `/health/ready` | 內網或管理存取，含依賴健康 | M0 |
| PUT | `/me/username` | Bearer＋目前密碼；確認或更換 username；已確認帳號 30 天一次（409 `USERNAME_CHANGE_TOO_SOON`），舊名保留給本帳號 | ACCOUNT-01 |
| POST | `/auth/register` | 依註冊策略；body 用 `username`；role 固定 `user`；`invite_only` 先驗邀請碼才雜湊密碼，同時最多 1 個註冊佔用 Argon2，超出回 429 `RATE_LIMITED`（ADR 0029）；201 回應附 `recovery_codes`（10 組一次性碼，僅此一次；發碼失敗時省略，登入後重新產生） | M1 AUTH-01／ACCOUNT-02 |
| POST | `/me/recovery-codes` | Bearer＋目前密碼（錯誤 403）；刪除舊批次未使用的碼並回傳 10 組新碼一次（201）；同交易寫 `auth.recovery_codes.regenerated` audit；`GET /me` 的 `recovery_codes_remaining` 為剩餘數量 | ACCOUNT-02 |
| POST | `/auth/recover` | 公開；`{username, recovery_code, new_password}`；每個 username 15 分鐘 5 次＋共用未驗證 Argon2 slot；先驗碼再雜湊新密碼；任何失敗（未知帳號、錯碼、已用、他人碼、停權）一律 400 `RECOVERY_FAILED`；成功 204，消耗該碼、更新密碼、遞增 `auth_revision`、撤銷全部 session／admin session／elevation，寫 `auth.password_recovered` audit | ACCOUNT-02 |
| POST | `/admin/users/{id}/password-reset-codes` | Console Cookie/MFA（5 分鐘內）＋Origin/CSRF 或 Android step-up；capability `admin.users.password_reset`；Owner→Admin/User、Admin→User，不可對自己（403）或 Owner；目標須 active（否則 409）；嚴格 body `{reason}`（5–250）；201 `{code, expires_at}` 僅回一次、`Cache-Control: no-store`；TTL 30 分鐘、單次使用，重發即撤銷前一組；寫 `admin.user.password_reset_issued` audit（reason 不經 audit API 回傳）。伺服器不回傳連結，Console／App 以已知伺服器 URL 自組 `orbit://reset?server=&instance_id=&code=` 並本機產生 QR | ACCOUNT-03 |
| DELETE | `/admin/users/{id}/password-reset-codes` | 同上授權；撤銷尚未使用且未過期的碼（204；無則 404）；寫 `admin.user.password_reset_revoked` audit | ACCOUNT-03 |
| POST | `/auth/password-reset` | 公開；`{username, code, new_password}`；與 `/auth/recover` 共用每 username limiter 與未驗證 Argon2 slot，先驗碼再雜湊，任何失敗一律 400 `RECOVERY_FAILED`（含發碼者已停權、失去 capability 或角色規則不再成立）；成功 204：消耗碼、更新密碼、撤銷全部 session／admin session／elevation、**此帳號為 viewer 的 active grant 全部改為 `paused`（`pause_reason=viewer_recovered_by_admin`）並推送 `sharing.revoked`**，寫 `auth.password_recovered` audit（reason `password recovery (admin_code)`） | ACCOUNT-03 |
| POST/GET | `/registration-invitations` | App 使用 Bearer；Console 可用 Cookie/MFA。建立需帳號 active 且 mode=`invite_only`（否則 409 `REGISTRATION_NOT_INVITE_ONLY`），並且為 Owner/Admin、或 `invitation_creators=all_users`、或本人 `can_invite_users=true`（白名單）；list 僅本人 metadata | M3/INVITE-01/02/05 |
| DELETE | `/registration-invitations/{id}` | App 使用 Bearer；Console Cookie/MFA mutation 需 Origin/CSRF；僅建立者，可撤銷未使用邀請 | M3/INVITE-01 |
| PUT | `/admin/users/{id}/invitation-permission` | Console Cookie/MFA 或 Android step-up；Owner/Admin capability + audit；只在 `allowlist` 模式影響一般 User | M6 INVITE-02 |
| GET/PUT | `/admin/registration-policy` | Owner/Admin + `admin.invitations.manage`；PUT 需 recent MFA、Cookie Origin/CSRF、理由 5–250 字；變更 `registration_mode` 另需 Owner 的 `admin.settings.write`；寫 audit | INVITE-05 |
| POST | `/auth/device-links` | 公開；QR 裝置連結第 1 步（ADR 0030 §6）：嚴格 body `{device_name?}`（1–80 字、無控制字元，僅給核准端看、不可信）；201 `{code, claim_token, expires_at, poll_interval_seconds}`、`Cache-Control: no-store`；只存兩者 SHA-256；TTL 3 分鐘；全伺服器未過期未領取上限 200，超過 429（密碼登入不受影響）。伺服器不回傳連結，新裝置以已知伺服器 URL 自組 `orbit://device-link?server=&instance_id=&code=` 並本機產生 QR；`claim_token` 不得離開新裝置 | ACCOUNT-06 |
| POST | `/me/device-links/approve` | Bearer（App）；嚴格 body `{code}`；核准本人帳號、未過期且未核准的請求，記錄核准 session 與 `auth_revision`，同交易寫 `auth.device_link.approved` audit；200 `{device_name, approved_at}`；未知／過期／已核准一律 400 `DEVICE_LINK_FAILED`；每帳號 15 分鐘 5 次（成功清除）；重設密碼後 24 小時內 403 `ACCOUNT_RECOVERY_COOLDOWN`。App 只對 `instance_id` 與目前選定伺服器相同的連結開啟核准頁 | ACCOUNT-06 |
| POST | `/auth/device-links/claim` | 公開，憑 256-bit `claim_token`；未核准 202 `{status:"pending"}`；核准後 200 回新 token pair（僅一次，`no-store`）。領取時須核准 session 仍有效（未登出、未過期）、帳號 active 且 `auth_revision` 未變，否則與未知／過期／已領取同為 400 `DEVICE_LINK_FAILED`。不改密碼、不建立 admin elevation 或 Console session | ACCOUNT-06 |
| POST | `/auth/login` | 節流、防暴力破解（每帳號 5 次/15 分；節流表滿時淘汰最舊未鎖定 bucket，不拒絕全部新帳號，ADR 0029） | M1 AUTH-01 |
| POST | `/auth/refresh` | 旋轉 refresh；重用舊 token 撤銷 session | M1 AUTH-01 |
| POST | `/auth/logout` | 以 Bearer 使目前 session 立即失效 | M1 AUTH-01 |
| GET | `/me` | 有效 Bearer 的本人；只回傳本人 profile；重設後 24 小時內附 `recovery_cooldown_until`（僅 UI 提示） | M1 AUTH-02 prerequisite／ACCOUNT-05 |
| GET/POST | `/devices` | 本人 | M1 |
| DELETE | `/devices/{id}` | 所有者 | M1 |
| GET | `/friends` | 本人 | M1 |
| POST | `/friends/invitations` | 發出邀請 | M1 |
| POST | `/friends/invitations/{id}/accept` | 受邀者 | M1 |
| POST | `/friends/invitations/{id}/decline` | 受邀者 | M1 |
| DELETE | `/friends/{id}` | 任一好友；吊銷 grants | M1 |
| POST | `/friends/{id}/block` | 任一參與者；封鎖並撤銷雙向 grants | M1 |
| PUT | `/sharing/grants/{viewer_id}` | **僅位置所有者**建立或修改；對 `paused` grant 重新儲存即恢復分享（ACCOUNT-03）；本人在重設後 cooldown 內一律 403 `ACCOUNT_RECOVERY_COOLDOWN`（含縮小 scope，停止分享用 DELETE） | M1／ACCOUNT-05 |
| POST | `/sharing/grants/{viewer_id}/resume` | **僅位置所有者**；無 body；把 `paused` grant 以原 scope 恢復為 active（geofence 訂閱維持停用），寫 `resumed` grant event 並推 `location.changed`；無 grant 404、非 paused 或好友關係已非 accepted 409；呼叫者自身在 cooldown 內 403 `ACCOUNT_RECOVERY_COOLDOWN`。ADR 寫作 `/sharing-grants/{id}/resume`，Orbit 以 viewer_id 定址（docs/13） | ACCOUNT-05 |
| DELETE | `/sharing/grants/{viewer_id}` | **僅位置所有者**撤銷 | M1 |
| GET | `/sharing/grants` | 本人 | M1 |
| POST | `/locations` | 本人設備，含唯一 event ID | M2 |
| GET | `/locations/friends/latest` | 僅授權好友 | M2 |
| GET | `/locations/me/latest` | 本人 | M2 |
| POST | `/realtime/ticket` | 已交付：30 秒內一次性、session/device/Instance-bound ticket | M2 |
| GET | `/api/v1/ws` | 已交付：ticket first-frame、固定 `friends.latest` 訂閱；見 `docs/05-realtime-protocol.md` | M2 |
| POST | `/admin/auth/login` | 管理員登入第一步，尚未授予管理權限 | M1 |
| POST | `/admin/auth/mfa/verify` | 管理員 MFA 驗證，設定 HttpOnly Cookie | M1 |
| POST | `/admin/auth/logout` | 結束管理員 session | M1 |
| GET | `/admin/bootstrap/status` | exact Console Origin；只回 `setup_required`/`initialized`，不回 secret | OPS-01 |
| POST | `/admin/bootstrap/challenge` | 一次性 `X-Orbit-Bootstrap-Token` + exact Origin；回短效 provisioning URI，不建立 session | OPS-01 |
| POST | `/admin/bootstrap/complete` | bootstrap token + challenge + TOTP；原子建立唯一 Owner，成功 204 | OPS-01 |
| DELETE | `/me` | 本人刪除帳號；清除位置與授權、使 sessions 失效 | M3 |
| PATCH | `/devices/{id}` | 僅本人更換主要定位裝置與電量分享設定 | M2 |
| GET | `/admin/overview` | owner/admin，聚合數據 | M3 |
| GET | `/admin/users` | admin（不含座標） | M3 |
| GET | `/admin/devices?limit=50&cursor=...` | owner/admin + `admin.devices.read`；匿名裝置摘要、電量需明確 opt-in | M3 |
| GET | `/admin/audit-events` | owner/admin + `admin.audit.read`，分頁最小欄位且不含自由文字 reason/metadata/位置 | M3 |
| GET | `/admin/services` | owner/admin + `admin.services.read`；僅回傳服務健康與時間、不含連線錯誤/憑證 | M3 |
| GET | `/admin/settings` | owner/admin + `admin.settings.read`；只讀非密鑰部署設定 | M3 |
| PATCH | `/admin/settings` | role-specific write capability + recent MFA + CSRF；目前明確回 409 `REDEPLOY_REQUIRED` | M3 |
| GET | `/admin/backups` | owner/admin + `admin.backups.read`；只回 metadata，不提供 archive | M3 |
| GET | `/admin/notifications` | owner/admin + `admin.notifications.read`；聚合狀態，不含通知內容；尚未設定 provider 時回 `not_configured` | M3 |
| GET | `/admin/logs?limit=50&cursor=...` | owner/admin + `admin.logs.read`；僅白名單事件碼/等級/時間/請求耗時，不提供原始訊息或 attrs | M3 |
| POST | `/admin/users/{id}/suspend` | admin；理由必填 | M3 |
| POST | `/admin/users/{id}/reactivate` | admin；理由必填 | M3 |
| GET/PUT | `/me/location-history/preferences` | 本人讀取/設定歷史 opt-in 與保留天數；預設關閉 | M4 |
| GET | `/me/location-history?from=...&to=...` | 本人讀取衍生旅程摘要；from 含、to 不含 | M4 |
| GET | `/me/location-history/{tripID}/route` | 本人分頁讀取旅程樣本路線 | M4 |
| DELETE | `/me/location-history` | 本人立即清除樣本與旅程群組，不改變 opt-in | M4 |
| GET | `/users/{ownerID}/location-history?from=...&to=...` | 好友需 accepted/unblocked、當前 `can_view_latest` + `can_view_history` | M4 |
| GET | `/users/{ownerID}/location-history/{tripID}/route` | 好友每頁重新驗證當前分享權限 | M4 |
| GET/POST | `/places` | 僅本人建立/列出私人地點；不對好友或管理員公開 | M5 |
| PATCH/DELETE | `/places/{id}` | 僅 Place 所有者；修改座標須同時提供 `lat` 與 `lon` | M5 |
| GET | `/users/{ownerID}/geofence-options` | 好友需 accepted/unblocked、`can_view_latest` + `can_receive_geofence`；只回 Place ID | M5 |
| GET | `/users/{ownerID}/geofence-subscriptions` | 同上；只回 viewer alias，不回 owner Place 名稱/座標/半徑 | M5 |
| PUT/DELETE | `/users/{ownerID}/geofence-subscriptions/{placeID}` | 好友管理自己的 alias/subscription；每次重新驗權 | M5 |
| GET | `/notifications?limit=20` | 本人 inbox，limit 1–50；僅 allowlisted metadata | M5 |
| POST | `/notifications/{notificationID}/read` | 僅通知收件者；其他人的 ID 回泛化 404 | M5 |
| POST | `/notifications/{notificationID}/ack` | UnifiedPush 收到 opaque ID 並成功重新抓取 inbox 後呼叫；僅本人，204，不代表已讀 | M5 |
| POST | `/sos` | 本人明確確認並選 1–10 位收件人；限 allowlisted message key | M5 |
| GET | `/sos/{sosID}` | 僅 SOS 發起者查看 server/recipient status | M5 |
| POST | `/friends/{recipientID}/quick-messages` | 好友關係仍有效；限固定訊息鍵且需確認，不接受自由文字 | M5 |

### 重設後保護（ACCOUNT-05、ADR 0030 §5）

- 三條重設路徑（`/auth/recover`、`/auth/password-reset`、`orbitctl owner reset-password`）在同一交易：設 `users.recovered_at`、以 `revoked_reason=password_reset` 撤銷所有 session、寫入通知並排入 opaque push。`orbitctl owner mfa reset` 不屬密碼重設，不觸發。
- 被撤銷的 access／refresh token 呼叫任何 Bearer API 或 `/auth/refresh` 得到 401 `SESSION_REVOKED`，error 物件另含 `reason: "password_reset"` 與 `revoked_at`；其他失效仍為 401 `UNAUTHORIZED`。
- 通知：本人收到 `password_reset`；每位對此帳號有 active grant 的分享者收到 `viewer_password_reset`（管理員路徑為 `viewer_password_reset_paused`，grant 已暫停），`subject_user_id` 為重設密碼的好友，用於一鍵停止（`DELETE /sharing/grants/{viewer_id}`）或恢復（`POST .../resume`）。不含座標、Place、username 或密碼。
- Cooldown 24 小時：`PUT /me/username`、`POST /me/recovery-codes`、`POST /friends/invitations`、`PUT /sharing/grants/{viewer_id}`、`POST /sharing/grants/{viewer_id}/resume`、`GET /me/location-history`、`GET /me/location-history/{tripID}/route`、`POST /registration-invitations` 回 403 `ACCOUNT_RECOVERY_COOLDOWN`，error 物件含 `retry_after`（秒），並帶 `Retry-After` header。刪除帳號尚無端點；匯出歷史目前即讀取歷史。

管理員操作帳號停用使用獨立 `/admin/users/{id}/suspend` endpoint，需明確 reason 並寫 audit；不得在 Console 提供讀取私密位置 endpoint。

## M1 好友與單向分享

- `POST /friends/invitations` 的 `addressee_id` 必須是同一 Instance 的有效 User UUID；
  好友關係互惠，但邀請／接受本身不會建立任何 `SharingGrant`。
- `GET /friends` 僅列出目前使用者參與的關係，`display_name` 只供呈現，不可作為授權依據。
  接受邀請僅由 addressee 執行；非參與者不能接受、拒絕、封鎖或移除關係。
- `POST /friends/{id}/block` 和 `DELETE /friends/{id}` 會立即使該 pair 的雙向 grants
  失效，逐筆增加 revision 並記錄最小化事件；封鎖後不得藉由重新邀請繞過。
- Sharing grant 是 owner→viewer 的單向明確 consent。`GET /sharing/grants` 只列出
  Bearer principal 本人的 grants；`PUT /sharing/grants/{viewer_id}` 與
  `DELETE /sharing/grants/{viewer_id}` 的 owner 一律由 Bearer principal 推導，不接受
  request body 的 owner 身分。建立／更新需雙方仍為 active User 且 friendship 已 accepted；
  未接受或已封鎖回 `409`，非授權 principal 回 `403`。
- `PUT` 必須提供 `can_view_latest: true` 才能建立 active grant；每個 optional scope 預設
  false，且需以 owner 的明確選擇啟用。完全相同的重複 PUT 不增加 revision；實際變更或
  撤銷才增加 revision。撤銷為冪等操作。
- `GET /locations/friends/latest` 每次以單一資料庫快照重新驗證 active viewer/owner、
  accepted 且未封鎖的 friendship、active `can_view_latest` grant、active primary device
  與 24h retention；Admin/Owner 身分不會繞過 sharing consent。`GET /locations/me/latest`
  僅取本人 active primary device。

## M4 歷史與旅程

- `history_preferences` 初始為 `enabled=false`、`retention_days=30`。只有本人以
  `PUT /me/location-history/preferences` 明確同意後，後續成功接受的位置上報才可寫入
  `location_samples`；不得接受客戶端的 `history=true` 欄位作為同意。保留天數必須在
  1 至 Server 回傳的 `max_retention_days` 間。
- 關閉歷史會在同一資料庫交易刪除本人樣本及其 trips；`DELETE /me/location-history`
  清除所有樣本/旅程但不關閉 opt-in。到期清理也刪除沒有樣本的 trips。備份循環到期前
  的殘留限制需向使用者說明。
- 旅程摘要由有效樣本即時計算，不另存座標、完整路徑或 Place。只有樣本數至少 2 且
  估算距離至少 50 公尺才列出；超過 2 分鐘的相鄰回報標記 gap，不累加跨缺口距離，
  Android 回放必須切開線段，不得插值或畫出未回報路徑。
- `from` 為含邊界、`to` 為不含邊界，兩者必填；查詢範圍最多 7 天，且 `from` 不可早於
  90 天前。摘要每頁最多 50 筆，路線每頁最多 500 個樣本；`cursor` 為不透明值。
- 每次讀取 trip list 或 route page 都在同一 PostgreSQL snapshot 重新檢查 viewer/owner
  active、accepted 且未封鎖 friendship、owner opt-in、active primary device，以及 owner
  當下的保留天數/server cap。讀取他人歷史還必須同時擁有 active `can_view_latest` 和
  `can_view_history`；Admin/Owner 角色不繞過同意。權限拒絕與資料不存在均回泛化 404，
  不回 route/座標/Place。WS、Console Admin 不提供歷史讀取。

## M5 私人 Place、geofence、通知與 SOS

- Place 僅由 owner 本人 CRUD；上限 100 筆，名稱最多 80 字，`icon_key` 為
  `home|work|school|custom`，半徑 50–5000m。管理員身分不構成 Place 權限。
- 最新位置 `current_place` 僅是 `{id,name,icon_key}`；不包含 center/radius。本人可見
  自己可信的 current Place；好友還必須同時有當前 `can_view_latest` 與獨立 opt-in
  `can_view_place`。即時資料須 fresh（≤120 秒）且精度 ≤ `min(radius/2, 100m)`；
  stale、未判定、未授權時省略或回 `null`，client 必須清掉先前值，不可推斷 Place。
- Geofence 訂閱另需當前 accepted/unblocked friendship、`can_view_latest`、
  `can_receive_geofence` 與 viewer 主動啟用。viewer alias 與 `can_receive_geofence`
  不代表可看 owner 的 Place 名稱或幾何；選項回應只含 Place ID，訂閱只回
  `{place_id,alias,enabled,updated_at}`。
- 進入/離開需要可信樣本和雙樣本確認；基線不通知。hysteresis 為
  `max(10m,min(radius×10%,50m))`，樣本間距超過 10 分鐘重置候選。預設 300 秒 cooldown，
  dedupe 每一 recipient/事件。撤銷 friendship、latest/geofence scope 或停用訂閱後不再送事件。
- Inbox 預設 20、最大 50；只含 allowlisted `kind`、可選 viewer alias/message key 和時間。
  推播 adapter 只收 opaque notification ID，且目前未設定 provider 時狀態為
  `not_configured`；不可宣稱推播已送達。SOS 僅表示 `server_received`；recipient 回執
  為 `recipient_viewed`，不代表救援已到達。推播永不包含 GPS、Place 或自由文字。

## 位置上報例子

```http
POST /api/v1/locations
Authorization: Bearer <access-token>
Content-Type: application/json
```

```json
{
  "client_event_id": "5d23b474-6a11-41fe-92db-bcc4d3c035f2",
  "device_id": "f7a9d35e-bd1d-4a8a-bb5d-8b264078f890",
  "recorded_at": "2026-11-20T07:00:00Z",
  "lat": 25.0329,
  "lon": 121.5654,
  "accuracy_m": 22.0,
  "speed_mps": 4.2,
  "speed_accuracy_mps": 0.4,
  "battery_pct": 80,
  "is_charging": false
}
```

示例座標為合成測試值，**不得代表任何真實截圖人物位置**。`device_id` 必須等於目前 Bearer session 綁定且仍 active 的 device；Server 永不接受 client 指定 owner。回應 `202 Accepted` + `{ "event_id": "...", "received_at": "..." }`；重送相同 `client_event_id` 不重複處理。`speed_mps`/`speed_accuracy_mps` 必須成對且只有 Android 有可信值時提供；Server 驗證記錄時間與 GPS 漂移。

## 核心資料保護

- `GET /locations/friends/latest` 回應只包含已授權的 `owner_id`、受控座標、`recorded_at`、`freshness`、motion/speed/last-report；電量和 `is_charging` 同時受 device `battery_shared` 與 grant `can_view_battery` 控制；避免回傳 phone/IP/其他好友。
- 位置歷史需要額外 scope 且 M4 才開啟；Server 不因客戶端傳 history=true 而保存。
- opt-in、清除、trip list、route page 與好友歷史均使用 no-store。好友歷史每次 read
  必須重新驗證 `can_view_latest AND can_view_history`、friendship、blocked 狀態和裝置；
  最新位置 grant 單獨不足以讀取歷史。
- 所有 API 更新後的權限策略需在 `docs/20-test-cases.md` 加負向測試。

## 管理端 API 進階細節

請遵循 `docs/21-admin-api-contract.md` 的 response / role / mutation 規則，並同步維護 `contracts/openapi.yaml`。


## v0.4 API 增補（以 OpenAPI 為準）

| 方法 | 路徑 | 語意 / 權限 | 階段 |
|---|---|---|---|
| GET | `/.well-known/orbit` | 公開唯讀 Discovery；返回 instance_id、版本（`server_version`、`build_channel`、release/nightly 才有的 `build_commit`），無秘密；release/nightly 客戶端需同 channel 與 commit 才連線（ADR 0028） | M0 |
| GET | `/me` | 回傳 role / server-calculated capabilities（命名 enum、僅 UI 提示，非授權依據） | M1 |
| POST | `/admin/access/step-up` | Android Owner/Admin 同帳密 + MFA，取得 5 分鐘內管理 elevation | M1 |
| GET | `/admin/access/me` | 已提升的 App 管理 session 或 Console Cookie | M1 |
| GET | `/admin/overview` | Owner/Admin `admin.overview.read`；僅 2m 在線裝置/WS 連線/5m 去重上報聚合，不含個人或位置資料 | ADMIN-02 (API) |
| GET | `/admin/users?limit=50&cursor=...` | Owner/Admin `admin.users.status`；只列一般 User，欄位限 `id/display_name/status/created_at`，無 email/位置資料 | ADMIN-03 |
| POST | `/admin/users/{id}/suspend` | Owner/Admin `admin.users.status`；僅一般 User，reason 5–250 字、recent MFA、CSRF/Instance elevation、撤銷 session 並 audit | ADMIN-03 |
| POST | `/admin/users/{id}/reactivate` | Owner/Admin `admin.users.status`；僅一般 User，reason 5–250 字、recent MFA、CSRF/Instance elevation、audit | ADMIN-03 |
| PUT | `/admin/users/{id}/role` | Owner only，target user/admin（不可設定 Owner），recent MFA + reason + audit；Cookie 要 CSRF | RBAC-05 |
| POST | `/admin/owner/transfer` | Owner only，recent MFA + target Admin password/TOTP + 二次確認；atomic audit | RBAC-05 |
| POST | `/locations` | 已交付：session-bound device、時間/座標/速度驗證、dedup/rate limit、server motion/freshness | M2 |
| GET | `/locations/me/latest` | 本人最新位置；M5 `current_place` 僅 fresh + 可信 membership 時可出現 | M2/M5 |
| GET | `/locations/friends/latest` | 逐次檢查 friendship/share/device；Place 另驗 `can_view_place`；battery 雙重 opt-in | M2/M5 |
| POST | `/realtime/ticket` | 已交付；一次性、hash-only、session/device/Instance-bound 短效 ticket | M2 |
| GET | `/api/v1/ws` | 已交付；ticket first-frame auth、fixed friends.latest、逐次驗權 | M2 |
| PUT | `/sharing/grants/{viewer_id}` | `can_view_place` 與 `can_receive_geofence` 相互獨立，均預設 false | M5 |
| GET, POST | `/places` | Owner 僅管理自己的私人 Places | M5 |
| PATCH, DELETE | `/places/{placeID}` | Owner-only；座標更新須同時提供 lat/lon | M5 |
| GET | `/users/{ownerID}/geofence-options` | Viewer 需有最新位置與 geofence 授權；只回 Place ID | M5 |
| GET | `/users/{ownerID}/geofence-subscriptions` | 每次重驗 friendship/grant；僅回 ID、viewer alias、enabled/time | M5 |
| PUT, DELETE | `/users/{ownerID}/geofence-subscriptions/{placeID}` | Viewer 明確訂閱/取消；不洩漏 Place 名稱、中心或半徑 | M5 |
| GET | `/notifications?limit=50` | 僅本人 inbox；白名單通知 metadata，無位置 | M5 |
| POST | `/notifications/{notificationID}/read` | 僅本人 notification acknowledgement | M5 |
| POST | `/notifications/{notificationID}/ack` | 僅本人；authenticated inbox refetch 成功後的 delivery acknowledgement | M5 |
| POST | `/sos` | 明確確認、1..10 位已接受好友及固定訊息 | M5 |
| GET | `/sos/{sosID}` | 發送者/收件者查看最小狀態；不代表推播送達或救援到場 | M5 |
| POST | `/friends/{recipientID}/quick-messages` | 已接受好友、固定訊息 key、明確確認；收件者由路徑綁定 | M5 |

RBAC-02 的 capability values 僅供 UI 呈現；後端每次仍須依目前資料庫角色與 session
執行授權。RBAC-05 role/transfer routes 僅允許 current Owner 並在 DB transaction 再驗證
recent MFA；角色變更不允許指派 Owner。Owner transfer 需要目標 Admin 再驗證密碼/TOTP，
交易內更新兩方 revision、撤銷 session/elevation/challenge 並寫 audit。ADMIN-03 user status
routes 使用獨立 Owner/Admin `admin.users.status` capability；清單只回一般 User 的最小欄位，
停權/恢復只可作用於一般 User 並在資料庫再次驗證 recent MFA、credential/session 狀態與 audit。

RBAC-03 已交付四個 Console authentication routes；challenge/session/CSRF cookie 名稱、
精確 HTTPS `server_settings.console_origin`、Origin 與 CSRF 規則見 `docs/21-admin-api-contract.md`
及 ADR 0013。`/admin/access/me` 的 capabilities 僅供 UI 呈現；M1 Admin data APIs
仍屬 M3。Android step-up API 需正常 bearer session、同帳密與 fresh TOTP，elevation
以 hash 儲存且綁定 DB session、role revision、server Instance 及可用的 session device；
Android step-up transport/repository 與 RBAC-04 管理入口/短效 memory-only elevation UI/lock
lifecycle 已交付；live Chrome checkpoint 已通過。M2 位置 API 已交付。ADMIN-02/03/04 APIs 與
Console pages 已通過自動測試，並於 2026-11-25 的隔離最新版本環境完成 Owner/Admin live-browser
acceptance（User Console 登入拒絕、capability 差異、狀態管理與最小化 audit 欄位均通過）。
M3 仍待 Android 管理資料頁、OPS-01/02 與 M3-ACCEPT；`not_configured` 並非備份/推播已成功的證據。

管理端操作不可因 Client 提供 role 或 `instance_id` 而繞過授權。速度與地點狀態定義見 `docs/26-location-state-place-overlay.md`。
