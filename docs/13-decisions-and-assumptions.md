# 13 — 已決定事項、假設與待驗證點

## 已鎖定的選擇

| ID | 決策 | 原因 |
|---|---|---|
| DEC-001 | Android Kotlin + Jetpack Compose | 原生權限、前景服務與 MD3 一致性 |
| DEC-002 | Backend Go + Chi | 輕量單體 API 與即時 I/O |
| DEC-003 | Console React + TypeScript + Vite | 與使用者明確需求一致 |
| DEC-004 | 兩端 MD3 + Catppuccin Mocha | 統一視覺與 Design Tokens |
| DEC-005 | PostgreSQL/PostGIS + Redis | 可靠持久化、地理查詢、在線狀態 |
| DEC-006 | Docker Compose + Caddy；預設經 Cloudflare Tunnel 對外，保留 Caddy 直接 TLS 模式（2026-12-08，ADR 0026） | 一台主機可部署、無需對內連接埠或固定 IP；Cloudflare 會在邊緣解密流量，部署文件需揭露 |
| DEC-007 | Friendship 與分享獨立 | 防止默認未授權監控 |
| DEC-008 | 管理員無預設位置讀取權 | 權限分離與信任邊界 |
| DEC-009 | 歷史資料預設關閉 | Data minimization |
| DEC-015 | Orbit 自有內容採 GPL-3.0-only | 使用者指定 GPL 3.0；不擴張到未來版本，第三方維持原授權，見 ADR 0005 |
| DEC-016 | Android applicationId `dev.destinysoul.orbit` | 使用者於 2026-11-24 指定；Kotlin namespace 保持 `dev.orbit.selfhosted`，見 ADR 0018 |

## 可由 Agent 合理決定但需記錄

- Kotlin / Go / Node / Android SDK 的具體穩定版、依賴版本與 Lockfile。Agent 建專案時應確認可用版本，於 ADR 記錄。
- React UI primitives 可選 Radix/原生語意元件，但應保持 MD3 風格與 keyboard support，不能把 MUI 預設主題直接當 Mocha 完工。
- Go DB driver 可選 pgx，migration 工具可選 goose/atlas 等，但必須可回復、具測試。
- Android DI、HTTP client、local cache 方案可選合理主流穩定堆疊，選定後全專案一致。
- 自架 tiles 可後移至 M6；M0–M3 使用符合政策的開發圖資服務與可配置 URL。
- ACCOUNT-01 的「確認帳號名稱」畫面只在 Android App 顯示（ADR 0030 Migration 段「the app shows」）。Console 管理 Session 是 cookie，沒有 Bearer `/me` 與 `PUT /me/username`，為此新增 Console 專用改名端點會擴大管理面；遷移的 Owner/Admin 以相同帳號登入 App 時完成確認（2026-12-08）。
- ACCOUNT-02 的 `/auth/recover` 只做每個 username 的 limiter＋單一未驗證 Argon2 slot，不做 per-client bucket：伺服器在 Cloudflare Tunnel/Caddy 之後沒有可信的來源位址，信任 `X-Forwarded-For` 反而可被偽造；80-bit 碼使猜測不可行。Owner 首次安裝暫不回傳復原碼（Owner 以 ACCOUNT-04 主機 CLI 找回，可在 App 自行產生）（2026-12-08，ADR 0030 實作註記）。
- ACCOUNT-04 的 audit 不使用 ADR 0030 §4 的 `system.cli` actor：`admin_audit_events.actor_user_id` 是 NOT NULL 的 users FK，新增系統帳號會擴大身分面。改以 actor=target=Owner、固定 reason（`password recovery (host_cli)`／`owner MFA re-enrollment (host_cli)`）與 `request_id=orbitctl-*` 標示主機路徑；MFA 重設另加 `auth.mfa_reset` action（migration 021）。`orbitctl owner mfa reset` 要求目前密碼（兩者皆遺失時先跑 `reset-password`），讓每個指令只更換一個因素（2026-12-08，ADR 0030 實作註記）。
- ACCOUNT-03 把 ADR 0030 §5「管理員協助重設後 inbound 分享 `paused`」提前到本項一起交付：若只交付重設碼，管理員可對一般 User 發碼、接管帳號並讀取別人分享給該帳號的位置，違反「管理員預設不可讀座標」；依 AGENTS.md「文件與程式矛盾時拒絕較寬鬆授權」不接受分階段。恢復暫用既有 `PUT /sharing/grants/{viewer_id}`，通知與專用 resume endpoint 仍屬 ACCOUNT-05。`orbit://reset` 連結改由 Console／App 以已知伺服器 URL 組成（伺服器不知道自己在 Tunnel 後的公開 URL），API 只回 `{code, expires_at}`；撤銷另寫 `admin.user.password_reset_revoked` audit（2026-12-08，ADR 0030 實作註記）。
- ACCOUNT-05 的 resume endpoint 定為 `POST /sharing/grants/{viewer_id}/resume`，不採 ADR 0030 API 表的 `/sharing-grants/{id}/resume`：既有 grant API 全以 viewer_id 定址、grant JSON 沒有 id，另開 id 定址會多一個可列舉面。Cooldown 期間封鎖所有 `PUT /sharing/grants`（含縮小既有 grant 的 scope），而非只擋「新 grant」，避免被接管的帳號擴大分享；停止分享（DELETE）不受限。`orbitctl owner mfa reset` 不視為密碼重設，不啟動 cooldown 也不發通知。Cooldown 查詢失敗時拒絕請求（fail closed）（2026-12-08，ADR 0030 實作註記）。
- ACCOUNT-06 的配對流程定為「新裝置顯示 QR、已登入裝置核准」（ADR 0030 §6 原文方向），並拆成兩個秘密：QR 內只有配對碼，領取 session 需只留在新裝置的 `claim_token`，避免 QR 被拍照即可登入。核准受 ADR 0030 §5 cooldown 限制；未登入端的建立請求以全伺服器 200 筆未過期上限限制（沒有可信 client IP，見 ADR 0029）。App 不內建相機掃描器（避免新增 CameraX／ML Kit 相依），以系統相機掃描觸發 `orbit://device-link` 或手動輸入代碼。

## 待驗證但不阻塞 M0 的事項

- Android 最低支援版本：先採 minSdk 26 方向；M2 使用 Google Maps SDK for Android 20.1.0，依賴版本及 API-key 限制見 ADR 0017。
- 實際 VPS 規格、域名、管理帳號、推播 provider、部署地區與隱私法規；均不可硬編碼為實際個人資料。
- 行動端可用定位更新間隔應透過多 OEM 實機測試得到；不可當作 SLA。
- 地圖 style 與字體的離線授權、資產大小和 cache 策略。

## 預設值（可配置）

- 主要介面語言：繁體中文（zh-TW），程式欄位與 API 用英文 snake_case。
- 主題：Mocha dark-only，後續可延伸其他 Catppuccin flavor，但不在 MVP。
- 分享：預設全關閉，啟用 latest 需明確同意。
- 歷史：預設關閉，開啟後預設保留 30 天，上限 90 天。
- 裝置上線：≤ 2 分鐘 fresh、2–15 分鐘 delayed、> 15 分鐘 offline。
- 首次註冊：自架環境預設 `invite_only`，可由管理員配置。

## 不得讓 Agent 自行改成的行為

- 靜默上報位置或假裝持續在線。
- 管理 Console 加入「所有使用者地圖」或「指定 ID 偷查位置」。
- 在 Cookie/URL/Log 明文保存持久 token。
- Android 停止分享後仍回填之前排隊的精確位置。
- 將使用者截圖中的真實帳號、位置或照片放進 seed/demo。


## v0.4 已鎖定增補

| ID | 決策 | 影響 |
|---|---|---|
| DEC-010 | Android 登入前可自選多個 Orbit Server | 本機 profile、TLS 校驗、跨 Instance token/queue/cache 隔離 |
| DEC-011 | 唯一角色 `owner/admin/user` | 廢止 v0.3 的 operator/auditor，Owner-only 權限與 Admin 有區隔 |
| DEC-012 | 同 users/password hash；Console MFA、App step-up | 同一帳密但安全 Session 分離，不用管理角色繞過位置授權 |
| DEC-013 | `freshness`、`motion_state`、`current_place` 獨立 | 移動顯示可信速度，靜止/過期顯示最後回報 |
| DEC-014 | `can_view_place` 預設關閉、獨立於 latest/geofence | 地點名稱與在家狀態敏感，M5 才接通私人 Place overlay |
| DEC-017 | 註冊與邀請政策獨立區塊：mode（私人邀請／開放／停止）＋私人邀請時的邀請者（白名單／所有使用者）；Owner/Admin 一律可邀請；只有 Owner 能改 mode（2026-12-08，ADR 0025） | 修正原本無人能建立邀請；政策存 DB、免重啟；舊版 App 會拒絕含 `registration_mode` 的 discovery，需同步更新 App |
| DEC-018 | 版本字串：正式版 `X.Y.Z-release`、nightly `<最新正式版>-nightly-<短 sha>`、本地 `<最新正式版>-debug`；release/nightly 的 App 與 Console 須與 Server 同 channel、同 commit 才能連線（2026-12-08，ADR 0028） | 新增 `release.yaml`；discovery 新增 `build_channel`/`build_commit`；Server 升級後舊 App 需同步更新 |
| DEC-019 | 帳號識別改為 username，不再收集 email；忘記密碼依序以 recovery codes、管理員一次性重設碼、Owner 主機 CLI 找回；重設後 24 小時 cooldown，管理員協助重設會暫停 inbound 分享直到分享者恢復（2026-12-08，ADR 0030） | 解決未驗證 email 可被搶註；不依賴 SMTP；需 migration 018/019 與兩端登入 UI 調整 |
