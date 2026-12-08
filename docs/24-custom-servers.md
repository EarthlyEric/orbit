# 24 — 自選伺服器 / 多 Instance 規格（M1）

## 目標與範圍

Orbit Android App 必須在**登入前**讓使用者選擇自己的 Orbit Server。每個自架實例是獨立信任域，不存在強制官方伺服器、跨 Instance 單點登入、跨 Instance 好友關係或自動跨服位置分享。Console 只管理其所屬 Instance，不提供無授權的跨站管理介面。

## 用語與識別

- **Server profile**：僅儲存在 Android 本機的一筆使用者輸入的連線設定，不是由 Server 集中管理的 `servers` SQL 資料表。欄位：`profile_id`（本機 UUID）、`display_name`、`base_url`、`instance_id`（驗證後取得）、`api_version`、`is_default`、`last_connected_at`。
- **Base URL**：部署的 HTTPS 入口，例如 `https://orbit.example.net` 或 `https://example.net/orbit`。尾端去除 `/`，保留合法路徑前綴；不能自動假設網址末尾已含 `/api/v1`。
- **Instance ID**：後端第一次啟動時產生並持久保存的隨機 UUID，不能因更新容器或恢復備份而悄悄變動；跨獨立實例不得相同。`instance_id` 是辨識與隔離用，不是授權憑據。

## 發現／連線測試（M0 契約、M1 UI）

- `GET {base_url}/.well-known/orbit` 公開回傳 `instance_id`、`product: orbit`、`api_versions: [1]`、`api_base_path: /api/v1`（相對 base URL）、`server_version`（顯示版本，如 `0.4.0-release`）、`build_channel`、`build_commit`（僅 release/nightly）、`auth_modes: [password]`；release/nightly App 與 Console 僅在伺服器 `build_channel` 與 `build_commit` 皆相同時連線，debug 建置略過此檢查（ADR 0028，相容性檢查而非授權）；不回傳內網組態、使用者清單、secrets。`Cache-Control: no-store`。
- App 點選「測試連線」先嚴格解析 URL → DNS/TLS 驗證 → discovery → 檢查 `product`、版本與 `instance_id` → 顯示成功或可理解的錯誤。逾時 8 秒，可取消；連線失敗不觸發登入。
- 不跟隨跨 origin 的 30x redirect；不信任 HTTP downgrade；TLS 憑證錯誤必須 fail closed，**不提供忽略憑證錯誤按鈕**。
- 正式 App 僅接受 HTTPS 自訂伺服器；HTTP 僅在明確標示的 debug build 對 `localhost/10.0.2.2/受控區網` 開發用途開放，不得在 HTTP 傳送正式帳密或 token。區網正式部署使用本地可信 TLS。
- 後端 discovery 應支援有 path prefix 的反向代理（例如 `/orbit/.well-known/orbit`），所有 URL 採保守、一次性的 canonicalize（不消除使用者明示 path prefix）。

## Android UI / UX

1. 登入頁頂部顯示目前 Server 名稱/網域和可點擊的「切換伺服器」。首次使用沒有預設遠端服務時先進「新增伺服器」頁。若沒有任何已通過 discovery 的可選 Server，設定流程不可略過或關閉；必須完成新增、TLS/discovery 驗證後才能進入登入／註冊。`orbit://server` 可預填公共 Server；`orbit://invite` 可預填 Server 與一次性私人邀請碼，兩者仍須走相同驗證。
2. MD3 `ModalBottomSheet` 列出最近伺服器（server name、domain、上次連線時間、相容性）；提供新增、編輯名稱/URL、刪除本機 profile、設為預設、測試連線。
3. 登入頁登入按鈕在測試成功且 instance ID 綁定後才啟用；顯示 `已連線 / 無法連線 / TLS 錯誤 / 版本不相容 / Instance 已更換` 等實際狀態。
4. 切換 Instance 前顯示確認，取消正在進行的網路與 WS 請求，停止位置上傳並清除舊 instance 的畫面敏感資料和記憶體 cache；新的 Instance 必須重新登入、重新授權位置共享。M1 對目前已存在的認證請求、session 與登入 UI 執行此規則；後續資源在引入 milestone 一併接線，見 ADR 0010。
5. 已存在相同 URL 但 `instance_id` 改變時，禁止沿用舊 session、裝置身分與資料；顯示「伺服器身分已變更」並要求明確確認以新增另一 profile。
6. 同一 email 與密碼在不同 Instance **不是**同一帳號；不得把 A 的帳密、Token、好友名單或座標傳送給 B。舊 Instance 失聯不代表可以靜默改用其他 Instance。

## 端點與安全

- 公開 discovery 端點：`GET /.well-known/orbit`，部署 prefix 由 Proxy 決定。
- Client profile 保存到 Android DataStore；授權資訊以 `instance_id + canonical base_url + user_id + device_id` 作安全儲存區隔。使用 Jetpack security 能力 / Android Keystore 支援的方式保存密鑰，備份排除 tokens。
- 手動切換 Server 會取消/隔離未上傳的私密 GPS 佇列；絕不可把 A 的 queued sample 發給 B。M1 尚無位置佇列；佇列隔離與測試在 M2 實作時完成，依 ADR 0010。
- 伺服器不得信任 App 傳來的 `instance_id` 作授權。Server 身分僅輔助 UI 與儲存隔離，實際驗證依 session 與 policy。
- 任何可配置的 server URL 不得成為 Go Backend 的開放代理/SSRF 入口；健康檢查由 Android 發給使用者選定的 Server。

## 驗收測試（適用資源必須自動化 + 手動）

- CS-01：兩個不同 Instance 相同 email，切換後不沿用 Token 或資料。
- CS-02：錯誤 TLS、自簽未信任、redirect 到其他 origin、HTTP 正式模式均被拒；憑證正確的私有 HTTPS 可用。
- CS-03：合法 path prefix 下 discovery 與 login 的 URL 正確；版本不相容顯示錯誤。
- CS-04（M2/M5 phase-gated；未通過、未豁免）：M2 引入位置佇列/一般 Marker 時，切換前存在尚未上傳的位置 A queue，切換到 B 時 B 不收到 A 的座標且 UI 不殘留 A 的好友 Marker；M5 Place icon/cache 引入時，同步驗收清除 Place 資訊。自動化與手動測試須在對應資源交付前完成，依 ADR 0010。
- CS-05：同一 URL 替換為另一 `instance_id`，不能重用舊 token。
- CS-06：Offline／無網路下可以管理本機 Server profile，但不能假裝已通過連線驗證。
- CS-07：無已驗證 Server 時強制停留在設定流程；邀請 payload 的 `instance_id` 與 discovery 不一致、非 HTTPS、額外欄位或重放邀請均 fail closed。

**依賴**：`docs/25-rbac-access.md`、`docs/09-security-privacy.md`、`docs/adr/0023-registration-invitations-and-orbit-links.md`、`contracts/openapi.yaml`、`docs/20-test-cases.md`。
