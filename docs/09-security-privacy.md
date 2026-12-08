# 09 — Security & Privacy by Design（必讀、強制）

## 最高原則

**使用者自主、明確且可撤銷的單向位置分享**，不是伺服器管理員的隱藏監控工具。App 必須讓使用者知道何時定位、分享給誰、紀錄多久、如何暫停和刪除。沒有 UI 上的同意確認、OS 權限與 Server 授權，不得上報或傳送私人位置。

## 資料分類

| 等級 | 範例 | 最低控制 |
|---|---|---|
| 極敏感 | 精確位置、歷史路線、地點名稱、SOS 內容 | 最小化、短保留、TLS、授權檢查、嚴禁一般 log |
| 敏感 | email、裝置 ID、好友關係、電量/在線狀態 | 角色/所有權授權、遮罩、審計 |
| 系統密鑰 | Refresh Token、MFA secret、DB 密碼、Push keys | 雜湊或加密、獨立保存、輪換、嚴禁前端 exposure |
| 一般聚合指標 | 活躍裝置總量、API 延遲、錯誤率 | 小數量組避免可識別個人；無 raw location labels |

## 權限模型

1. **朋友是雙向關係，共享是單向授權**。A 接受 B 的好友邀請不代表 A 分享座標。
2. 每個 `SharingGrant` 一個獨立 viewer，scope 至少 `latest` / `battery` / `history` / `geofence`，預設全 false；A 主動授權 `latest`。
3. viewer 不能設定 owner 的位置上報，不能遠端喚醒 owner 的 GPS，不能自行開啟 owner 歷史。
4. location `GET` 和 WS fan-out 必須即時驗 share grant、friendship、blocked、user/device enabled 與 scope；不因有先前連線而免驗。
5. 撤銷後禁止新的座標回應/推送；清除 Cache 和 Client 之前的顯示資料。若曾合法取得資料，無法從對方截圖或外部儲存中回收；UI 需如實說明。
6. 管理員 RBAC **無座標 read privilege**；管理端不得設計「所有好友位置總覽」、「指定帳號軌跡」或未經明確授權的定位查詢。
7. SOS 由本人主動觸發，僅發送給本人預先設定的聯絡人；不提供隱形 SOS 遠端啟動。

## 認證與 Session

- 密碼使用 Argon2id（具備合理 RAM/time cost 與基準測試），不儲存明碼、不可逆雜湊；登入需 rate limit 與防暴力破解。
- Access token 目標 ≤ 15 分鐘，refresh rotation、reuse detection、登出吊銷；Web admin 用 HttpOnly + Secure + SameSite Strict 的 cookie/session，操作需 CSRF 防護。
- Admin MFA（TOTP 或 passkey）必須啟用，登入異常、重要操作記錄 AuditEvent；若初版未完成 MFA，不得將 console 暴露公網作正式環境。
- RBAC-01 的 `orbitctl owner init` 以 TTY 隱藏輸入密碼、確認密碼及 TOTP code；
  MFA secret 不得經 argv/env 傳入。`ORBIT_MFA_ENCRYPTION_KEY` 是獨立 32-byte Base64
  系統金鑰，須與 DB 備份分開管理；API 在已有 MFA credential 時若無法解密必須拒絕啟動。
- 已實作 Owner 初次 TOTP enrollment、AES-256-GCM at-rest 保護，以及 RBAC-03
  Owner/Admin Console 密碼→TOTP challenge→獨立 cookie session；Admin MFA 僅能由
  Owner 核准的 TTY `orbitctl admin provision`（User 原子升 Admin 並 enrollment）或
  `orbitctl admin mfa enroll`（既有 Admin）設定。User 即使密碼正確仍 generic-deny。
- ACCOUNT-04：Owner 復原只走主機 TTY `orbitctl owner reset-password`（新密碼兩次）與
  `orbitctl owner mfa reset`（先驗 MFA 金鑰與目前密碼，再以新驗證器 code 完成 enrollment），
  只作用於 active Owner；同交易遞增 `auth_revision`、撤銷全部 session／admin session／
  elevation／MFA challenge 並寫 audit。密碼、TOTP secret、URI 不經 argv/env/logs。
- ACCOUNT-05（ADR 0030 §5）：任一密碼重設後 24 小時 cooldown（`users.recovered_at`），期間
  不可新增好友邀請、建立／修改／恢復分享、讀取自己的位置歷史、改 username、重新產生復原碼、
  建立註冊邀請（403 `ACCOUNT_RECOVERY_COOLDOWN`），停止分享仍可。被撤銷的 token 得到
  401 `SESSION_REVOKED`（reason `password_reset`），分享者收到不含座標的通知並可一鍵停止／恢復。
  每次請求由 Go service 讀資料庫判斷，查詢失敗即拒絕（fail closed）。
  Live browser-to-server acceptance 尚未完成，不得公開 production Console。
- Admin challenge/session cookie 使用 `__Host-`、Secure、HttpOnly（CSRF cookie 除外）、
  SameSite=Strict、Path=/；登入/MFA/logout 驗證與 PostgreSQL
  `server_settings.console_origin` 完全相同的 HTTPS Origin，
  logout 還需 double-submit `X-CSRF-Token`。challenge/session 只存 hash；角色變更與
  revision 會撤銷 session。`/admin/access/me` capabilities 僅是 UI hints，不是授權依據。
- v0.4 M1 包含 Android App step-up（正常 bearer session + 同帳密 + fresh TOTP，
  最長 5 分鐘）；M3 RBAC-05 後續交付 Owner-only role mutation / Owner transfer backend，
  由 recent MFA、target re-auth、audit、role revision 與 session/elevation revocation 保護。
  其他 Admin data APIs/dashboard 與管理 UI 仍屬 M3 未完成範圍；不得宣稱未完成的 UI/API
  已實作。
- API Bearer/WS ticket 不出現在 URL、Log 或 crash report；Android 保存於安全儲存機制；token 不在一般資料庫欄位明文保存。
- `device_id` 不能單獨當成身份憑據；後端需檢查它是否屬於目前 session 的 user。
- RBAC-02 的 `/me` capabilities 是伺服器計算的 UI hints，不能授權請求。role mutation
  必須從資料庫驗證目前 Owner、有效 session 與 auth revision，並以單一交易遞增目標
  `auth_revision`、撤銷其所有 sessions；不能信任 request/JWT 中的 role。

Owner MFA encryption key 遺失會使 Owner MFA credential 無法解密；DB 備份與獨立 key
必須一併納入受控復原流程。不可藉由清除 migration state、移除 MFA row 或直接
修改 Owner role 繞過 `migrate down` 的保護。

- OPS-01 daily Compose backup containers receive only the database connection and public age
  recipient; they have no Docker socket, age identity, or `ORBIT_MFA_ENCRYPTION_KEY`. During a
  restore drill, a separate network-isolated age utility container gets read-only mounts of the
  identity and ciphertext and streams plaintext directly to the isolated restore database (no
  plaintext dump file). The host-only `/etc/orbit/backup.env` contains scheduler paths, while the
  root-owned Compose environment file holds deployment settings. Keep the private age identity
  root-controlled outside the repository and backup mount. `ORBIT_MFA_ENCRYPTION_KEY` is a
  separate encryption key: production restore requires both key families, and loss of either may
  make retained backup data unrecoverable. Key rotation must preserve decryptability for every
  retained archive and be proven by a restore drill before old keys are retired.

## 資料保留和刪除

| 資料 | 預設行為 | 可設定 |
|---|---|---|
| 最新座標 `latest_locations` | 僅本人持續使用/明確定位功能時更新；離線後顯示為過期 | 過期清理，超過 24h 清除 precise coords |
| 歷史樣本 `location_samples` | **不儲存（預設 opt-out）** | 本人 opt-in 後預設 30 天，可設 1–90 天，受伺服器上限約束 |
| 行程 `trips` | 未啟用歷史不產生 | 隨歷史樣本到期/刪除 |
| 通知事件 | 30 天 | 1–90 天伺服器策略 |
| 最小化安全 audit | 90 天 | 可依營運與法規需求調整；嚴禁座標進 audit |
| Session | 失效即不可再用 | 定期清理失效紀錄 |

- 使用者要求刪除歷史時，在合理時間內刪除 DB 資料及 Cache；備份依保留循環自動過期。文案說明備份中殘留資料在備份到期前的限制。
- 歷史 opt-in 明確綁定帳號；新增偏好預設 `enabled=false`、保留 30 天，使用者只能選 1..Server cap（上限 90 天）。拒絕同意時只更新 latest，不寫 `location_samples`；opt-out、清除及降低保留天數會立即交易刪除不可保留的 samples/trips，不等待週期清理。
- 歷史清理於服務啟動及每 15 分鐘執行，依樣本 `expires_at`、owner 當前 retention 與部署 cap 清除 samples，並移除孤兒 trips。所有 trip/route 查詢也即時套用 owner 當前 retention，不能因 cleanup 延遲而讀到超期資料。精確座標不放 Redis/cache；備份中的已刪資料只能隨備份保留週期到期。
- Trip 僅保留分組 metadata；摘要與路線依仍有效 samples 推導。相鄰記錄相差超過 2 分鐘時標示缺口，距離不跨缺口累加，UI 不插值。M4 不查詢或推斷 Place；route DTO 不含 Place 欄位。
- 使用者刪除帳號需處理 associated sessions、grants、friends、samples、places、notifications；Audit 可保留去識別化必要記錄。
- 儲存精確座標前要明確有必要性；不為了 metrics 額外複製位置。

## 傳輸與儲存

- 全部 API、WS 走 HTTPS/TLS；反向代理強制 HSTS（先確認部署域名）、secure headers。
- 預設 Cloudflare Tunnel 部署中，TLS 於 Cloudflare 邊緣終止，Cloudflare 可看到傳輸中的 credentials、token 與座標；部署者須把 Cloudflare 列為資料處理者並告知使用者，無法接受時改用 Caddy 直接 TLS 模式（ADR 0026）。`cloudflared` 只能連到 Caddy，不可加入 API/DB/Redis 所在的 private network；授權仍完全在 Go 後端執行。
- 資料庫只在內網；DB Role 最小權限；正式環境磁碟/備份加密，備份金鑰不與備份同儲存。
- 盡量避免在 Redis 存座標；若為 latest cache 需求，設定短 TTL、權限隔離、撤銷清除、不得作長期儲存。
- 日誌採結構化、遮罩，禁止 `lat/lon`、refresh token、完整 credential；不儲存原始 request body。
- 外部推播 payload 不含精確座標；可只含 opaque notification ID，App 經授權 API 拉內容。

## 第三方地圖與地址查詢

- Android Map/Home 使用 Google Maps SDK 顯示由 Orbit REST 已授權的 marker；首次載入前需顯示第三方地圖資料說明並由使用者確認。Google Maps SDK 會處理地圖/視野服務請求；App 將 marker 座標交給 SDK 呈現。不得傳送 Orbit Bearer/refresh token、好友憑證或原始 API response 給地圖服務。
- Google Maps API key 會嵌入 APK，**不是祕密**；不得共用未受限 key。依 Android package、簽署憑證 SHA-1 與 Maps SDK for Android API 限制，並設定 quota/billing alert。沒有 key 時不載入 Google Maps，仍保留 REST 狀態/資料卡。
- Maps SDK mobile Essentials 目前依 Google 條款/配額為無限量 no-cost，但需 billing project；不可使用 Map ID 觸發不同 SKU。Geocoding API 為獨立服務與計費，不包含在 Maps SDK 無限量使用內。
- M2 不作座標轉地址、不對好友座標呼叫 Geocoder，`current_place` 固定 null。未來明確地址操作只使用 Android 系統 `android.location.Geocoder`；檢查 `isPresent()`，接受 best-effort/無結果，並揭露裝置 provider 可能使用網路。不得因 Geocoder 結果建立或推斷 M5 Place。

## 威脅模型與測試

| 威脅 | 必須對策 | 代表測試 |
|---|---|---|
| IDOR（改 user_id 看他人位置） | 每個查詢依 session actor + share grant 驗證 | 未授權請求 403/不含座標 |
| 撤銷與 WS race | 交易+revision+送出前 policy check | 撤銷之後 100 次事件均無座標 |
| 管理員濫權 | 管理 API 與定位 API RBAC 分離 | Admin 對私密位置 GET 無權 |
| 被竊 Refresh token | rotation、reuse detection、device revocation | 盜用舊 refresh token 被拒 |
| 位置污染/假裝他人裝置 | token-device binding、time/accuracy validation | 非 owner device 上報拒絕 |
| 推播洩漏 | opaque event ID + API 拉取驗權 | 推播封包無座標 |
| 留存過久 | 定時清理+備份政策 | 超過 TTL 後不存在樣本 |
| 歷史 IDOR/分享撤銷 | 每個 trip list/route page 交易內重新檢查 active users、accepted/unblocked friendship、owner opt-in、primary device，好友另需最新+歷史兩個 scope | 未授權與撤銷後回相同泛化 404，無 trip/route/座標/Place；最新 scope 單獨拒絕 |
| 歷史超出個人保留 | 每次讀取使用當前 owner retention 和 server cap，清理同步縮短 expiry | 低於保留天數的過期資料在 cleanup 前也不可見；cleanup 後 sample/trip 均不存在 |
| 帳號猜測 | rate limit、泛化錯誤訊息 | 爆破測試被節流 |
| 隱藏定位 | 用戶可見控制與通知、遵守 OS API | 暫停/登出立即不再上報 |

## 操作與合規

- 面向真實使用者部署時需提供隱私權說明、條款、資料刪除說明及各地法律要求的處理流程。
- 若未成年人使用需另行法務與隱私評估，不屬初版。
- 禁止加入位置假資料生成以欺瞞分享對象；測試 mock 必須明顯標記為測試環境。


## v0.4 安全新增（必須）

- **跨 Instance 隔離**：自選伺服器只是 Android 本地 profile；切服須停止舊 WS、GPS 上報，清除舊畫面資料與佇列，令 Token/Credentials/Device ID 永不自動傳至不同 `instance_id`。正式環境只用有效 TLS；不能以忽略憑證錯誤解決自架部署。
- **角色範圍**：只允許 `owner/admin/user`；Owner 初始化使用一次性 CLI，User 不可藉 `register` 或修改 JWT 升權。User 禁止登入 Console/App 管理；Owner/Admin 也需要 MFA/short-lived step-up；Admin 不能改 Owner/Admin 角色，最後 Owner 不可刪除或停權。
- **地點隱私**：Place 名稱、圖標和「是否在家」可直接洩漏生活模式；獨立 `can_view_place` 明確授權，預設 false。一般 `can_view_latest` 不蘊含 `can_view_place`，管理員身分也不蘊含；撤銷同時清除 WS/快取/UI 地點資訊。
- **速度與位置**：來源速度、移動狀態、精度、最後回報時間均屬位置衍生敏感資訊；只在既有最新位置授權下對 viewer 顯示。普通 log / dashboard 不得存個人速度／Place。
