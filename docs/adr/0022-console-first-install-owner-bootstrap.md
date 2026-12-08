# ADR 0022: Console 首次安裝 Owner 初始化與環境金鑰持久化

- Status: Accepted
- Date: 2026-11-26

## Context

目前新 Instance 的 Owner 初始化只能由部署者在互動 TTY 執行
`orbitctl owner init`。Console 的 `/login` 需要既有 Owner/Admin 帳號，
因此無法協助首次安裝；`/admin/settings` 也只是已登入後的唯讀部署設定狀態頁。

使用者希望首次安裝可以由 Console 引導，並以容器環境變數保存 MFA 相關的
持久化金鑰。這裡必須區分兩種不同的 secret：

- `ORBIT_MFA_ENCRYPTION_KEY`：32-byte Base64 的獨立加密金鑰，用來以
  AES-256-GCM 加密 PostgreSQL 內的每位使用者 TOTP seed。
- TOTP seed：Owner 實際驗證器的 secret。它不是部署設定，不得放入容器
  環境變數、命令列、URL、log 或前端持久化儲存。

若把 TOTP seed 本身放進環境變數，任何能讀取容器 inspect、process
environment、支援 dump 或備份環境設定的人都能直接複製 MFA；這也會繞過
現有 ADR 0011 的加密資料庫與最後 Owner MFA 保護。因此本 ADR 將「MFA
Secret 用環境變數持久化」解釋為持久化 `ORBIT_MFA_ENCRYPTION_KEY`，而不是
明文保存 TOTP seed。

## Decision

### 1. 部署者先準備持久化環境設定

首次啟動前，部署者在主機受限檔案（例如權限 `0600` 的 Compose `.env`，
不放入 image 或 Git）設定：

```dotenv
ORBIT_MFA_ENCRYPTION_KEY=<32-byte Base64 value>
ORBIT_BOOTSTRAP_TOKEN=<32-byte random Base64 value>
```

`ORBIT_MFA_ENCRYPTION_KEY` 必須由部署者另行備份，且與 PostgreSQL backup
分開保存；容器重建、更新或恢復時必須提供相同值。`ORBIT_BOOTSTRAP_TOKEN`
是另一把只用於首次安裝的 gate，不能重用 MFA encryption key，也不能從
encryption key 衍生。Owner 完成初始化後，部署者應從 Compose 環境移除
`ORBIT_BOOTSTRAP_TOKEN` 並重新部署；資料庫的 initialized 狀態本身仍是
最終關閉條件。部署者應在 PostgreSQL `server_settings.console_origin`
設定 Console HTTPS origin；它不是 secret，也不應放在 Compose environment。

現有 TTY `orbitctl owner init` 保留為離線/救援路徑。此設計不會以
環境變數提供預設 Owner 密碼、TOTP seed 或固定管理帳號。

### 2. 首次安裝頁面是獨立的 public setup route

Console 新增 `/setup`，但只在 server 回報未初始化時顯示。它不會載入
workspace toolbar、管理資料、位置、Place 或既有登入 session。

首次流程：

1. `/admin/bootstrap/status` 回傳不含 secret 的
   `setup_required` 或 `initialized` 狀態。
2. 部署者/安裝者在 `/setup` 輸入 bootstrap token、Owner email、
   display name、password 與確認密碼。
3. Console 呼叫 bootstrap challenge endpoint。Server 驗證 exact
   `server_settings.console_origin`、token、輸入格式、rate limit 與尚未 initialized
   狀態，產生短效一次性 challenge，並產生隨機 TOTP seed。
4. Response 只在 HTTPS、`Cache-Control: no-store` 下回傳一次性
   `otpauth://` provisioning URI 與 opaque challenge token。Console 以
   記憶體狀態顯示 QR/URI；不寫 localStorage、IndexedDB、analytics 或 URL。
5. 使用者把 URI 加入 authenticator，輸入目前 6 位數 code。Console 呼叫
   complete endpoint。
6. Server 驗證 challenge、TOTP window/replay barrier，使用
   `ORBIT_MFA_ENCRYPTION_KEY` 將 seed 加密後，與 Owner、密碼 hash、
   `owner_bootstrap_state.initialized_at` 在同一個交易中提交。
7. 完成後 challenge 與 bootstrap gate 立即失效，回到一般 `/login`；
   不自動建立管理 session，也不把 provisioning URI 當作 login credential。

若 server 在 challenge 期間重啟，challenge 可以失效，安裝者重新開始；
不得為了跨重啟而把明文 seed 或密碼寫入 PostgreSQL。Challenge 可放在
Redis 短 TTL、以 `ORBIT_MFA_ENCRYPTION_KEY` 保護的 ephemeral record，
並以 atomic consume 防止重放；Redis 不得記錄 URI、seed 或密碼明文。

### 3. Implemented HTTP contract

這些 endpoint 已由 `backend/internal/bootstrap`、HTTP router 與 Console `/setup`
實作，並同步 OpenAPI、HTTP negative tests、Console tests 與 deployment docs：

| Method | Path | Security | Purpose |
| --- | --- | --- | --- |
| GET | `/admin/bootstrap/status` | no credential; same-origin GET may omit Origin; supplied Origin must match; no-store response | 回報是否仍需要首次初始化，不回傳 key/config value |
| POST | `/admin/bootstrap/challenge` | `X-Orbit-Bootstrap-Token` + exact Console Origin | 驗證部署 gate、建立短效 challenge、回傳一次性 provisioning URI |
| POST | `/admin/bootstrap/complete` | bootstrap token + challenge token + exact Origin | 驗證 TOTP 並原子建立唯一 Owner；成功後 204 |

Request/response schema 必須 exact-field、拒絕未知欄位，且不接受
`totp_secret`、`mfa_secret`、encryption key 或任何 role 欄位。Bootstrap
token 不放 query string；所有 response `Cache-Control: no-store`。失敗回應
使用泛化訊息，不區分 token、Owner 是否存在或 MFA key 是否正確。

### 4. Security and lifecycle rules

- `/setup` 與三個 endpoint 在 Owner initialized 後永久回傳 generic 404 或
  disabled state；不可透過 migration reset、刪除 row 或重放 request 重開。
- `ORBIT_MFA_ENCRYPTION_KEY` 缺失/格式錯誤時，status 不洩漏詳細原因，
  challenge/complete fail closed；既有 Owner 的 API 仍依現有 startup
  `ValidateMFAEncryptionKey` fail closed。
- Challenge 具 10 分鐘 TTL、有限失敗次數、同一 Instance 單一 active
  challenge；完成與失敗都可 revoke。Owner bootstrap 使用既有 database
  advisory lock、唯一 Owner constraint 與原子 `InitializeOwner` 邏輯。
- Exact Origin（status GET 若瀏覽器未送出 Origin 可省略；若送出則必須完全相同）、HTTPS、同源 cookie policy、request size limit、rate limit、
  no-store、無 raw request logging 必須與現有 Console auth 邊界一致。
- 頁面不顯示或保存 DB URL、Redis URL、encryption key、bootstrap token、
  password、TOTP seed；bootstrap token 只存在使用者輸入欄位與 request
  期間的記憶體。
- 完成後由部署者移除 `ORBIT_BOOTSTRAP_TOKEN`，但保留
  `ORBIT_MFA_ENCRYPTION_KEY`；旋轉 encryption key 必須是另行設計的
  encrypted-MFA migration，不可在 setup UI 中直接改變。

## Non-goals

- 不在 Console 產生或顯示 Docker/DB/Redis 設定。
- 不提供公開 Owner self-enrollment、預設密碼、email magic link 或
  未經部署者 gate 的第一位 Owner。
- 不把 TOTP seed 明文放入容器環境變數。若產品要求的是這個行為，必須
  另開安全例外 ADR 並重新評估現有 ADR 0011；本 ADR 不採用。
- 不改變一般 `/auth/register`：它仍只能建立 `user`，不能建立 Owner/Admin。

## Acceptance and rollout

實作前先完成 API/Console contract review。實作後至少需要：

1. fresh DB：無 token、錯 Origin、錯 token、缺 key、格式錯誤、rate limit
   全部 fail closed。
2. valid flow：challenge → authenticator code → Owner login + MFA；只建立
   一位 active Owner，第二次 bootstrap 永遠失敗。
3. restart flow：以相同 `.env` 重啟後 Owner 可以登入；改變 encryption key
   使 readiness/MFA fail closed，不回傳 seed。
4. replay/race：challenge、complete、token、並行 requests 只能成功一次；
   stale code、unknown fields、query token、log/cache leakage 均被拒絕。
5. `ORBIT_BOOTSTRAP_TOKEN` 移除後，已初始化 Instance 正常運作，未初始化
   Instance 顯示部署設定缺失而不是可被公開接管。

上述 contract、security boundary 與自動測試完成後，Console `/setup` 可作為受
`ORBIT_BOOTSTRAP_TOKEN` 保護的首次安裝入口；`orbitctl owner init` 仍是保留的
TTY fallback。尚未宣稱 physical/production deployment acceptance。
