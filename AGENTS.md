# AGENTS.md — Orbit（Coding Agent 根指令）

> 此檔是本 Repository 中所有 Coding Agent 的最高優先級專案規範。若任務指令與本檔衝突，先遵守安全、資料保護、授權規則；其他衝突記錄於 `docs/13-decisions-and-assumptions.md`。不得任意擴大產品範圍。

## 0. 產品識別（強制）

本產品唯一名稱是 **Orbit**。Android 顯示 **Orbit**，TypeScript 管理介面顯示 **Orbit Console**，Go 後端服務稱 **Orbit Server**，API 名稱為 **Orbit API**。`orbit` 為建議 Git Repository 名稱。遵守 `docs/23-branding-naming.md`；不得重新使用舊專案名稱，也不得自行確定未授權的正式網域、商標或套件識別碼。

## 1. 任務

建立 **Self-Hosted、使用者明確同意分享的好友定位平台**。產品包括：

1. `android/`：Kotlin + Jetpack Compose + Material 3 的 Android 原生 App。
2. `backend/`：Go + Chi + PostgreSQL/PostGIS + Redis 的 API / WebSocket 伺服器。
3. `console/`：React + TypeScript + Vite 的 Web 管理控制台。
4. `design/`：Android / Web 共用的 **Material Design 3（MD3）語意規則 + Catppuccin Mocha** 設計 Token。
5. `infrastructure/`：Docker Compose + Caddy + 備份、觀測、健康檢查。

禁止開發任何隱藏定位、繞過裝置定位授權、偽裝系統提示、管理員無授權窺視好友位置、或遠端強制啟動定位的能力。原始截圖僅作為功能與資訊層級參考，不得複製品牌、頭像、真實姓名、位置地址、圖示素材。

## 2. 不可變更的決策

- **主要語言**：Android = Kotlin；Backend = Go；Console = TypeScript（React）。
- **視覺**：兩端統一 Catppuccin Mocha 深色模式 + MD3 語意、形狀、動畫與可及性；不使用動態調色覆寫主色。
- **資料**：PostgreSQL + PostGIS（歷史與空間查詢），Redis（可重建的最新在線資料、Pub/Sub）。
- **地圖**：Android 使用 Google Maps SDK（API key 由環境變數/Gradle property 注入，不提交金鑰）；Web 用 MapLibre GL JS，Web 圖磚與 style 可自架。
- **通訊**：HTTPS JSON API + WebSocket；OpenAPI 為 HTTP 契約來源。
- **部署**：一台 Linux 主機可透過 Docker Compose 啟動；預設經 Cloudflare Tunnel 對外（TLS 於 Cloudflare 邊緣終止，Caddy 仍負責路由與安全標頭），另保留 Caddy 直接管理 TLS 的模式（ADR 0026）。
- **隱私預設**：好友關係 ≠ 自動分享；每位使用者對每位好友的分享須明確開啟；歷史儲存預設關閉。
- **管理員不可預設讀取座標**：控制台只見系統健康、匿名或最小化的設備狀態；查詢精確位置僅由獲授權的分享接收者執行。

## 3. 先讀文件順序

1. `README.md` 與 `docs/23-branding-naming.md` — 專案介紹、命名與目錄。
2. `docs/00-product-brief.md` — 產品與使用者故事。
3. `docs/01-scope-milestones.md` — MVP 邊界與階段。
4. `docs/09-security-privacy.md` — 權限、保留、威脅模型（**寫資料層之前必讀**）。
5. `docs/02-architecture.md`、`docs/03-domain-model.md`、`docs/16-database-spec.md`。
6. `docs/04-api-contract.md`、`contracts/openapi.yaml`、`docs/05-realtime-protocol.md`、`contracts/ws-events.schema.json`。
7. `docs/08-design-system.md` 與 `design/mocha.tokens.json`。
8. 對應端：`docs/06-android-app.md` 或 `docs/07-admin-console.md`。
9. `docs/24-custom-servers.md`、`docs/25-rbac-access.md`、`docs/26-location-state-place-overlay.md`（新增需求，必讀）。
10. `docs/11-quality-acceptance.md`、`docs/20-test-cases.md`、`docs/21-admin-api-contract.md`、`docs/12-backlog.md`。

## 4. 工作規則（強制）

- 以 **垂直切片** 實作；一個切片含 DB migration、Go domain/service/API、測試、Android/Console 必要接線、文件更新。
- 依 `docs/12-backlog.md` 編號順序實作。每次任務只做明確範圍；跨階段依賴須在 PR 說明。
- 規格未明示的重大安全、API、資料模型決策，新增 ADR 到 `docs/adr/`，不可悄悄改規格。
- 使用者提供截圖中的個資絕不寫入 fixtures、demo seed、測試或文件；全部使用合成帳號與虛構座標。
- 所有地點與座標功能在後端逐次驗權；不得相信前端隱藏 UI 就能阻止存取。
- 新增 endpoint 須同步更新 `contracts/openapi.yaml`、`docs/04-api-contract.md`、授權測試。
- 新增 WebSocket event 須同步更新 `docs/05-realtime-protocol.md`、事件 schema、整合測試。
- 新增 UI 顏色、圓角或字型須先更新 `design/mocha.tokens.json`，再同步兩端；禁止散落 hard-coded HEX。
- 不記錄 JWT、refresh token、精確座標、完整 IP、密碼或個資於一般 log；錯誤回應不洩漏內部堆疊。
- 不宣稱 Android 背景秒級定位或推播 100% 即時；所有背景行為應符合 Android 平台限制，並顯示清楚的狀態。
- 不要提交 `.env`、私鑰、推播密鑰、真實位置資料；提交 `.env.example`。
- 實作時優先採穩定且有維護的相依版本，鎖定版本並附註版本選擇；不要在沒有驗證下假設新 API 可用。

## 5. 架構邊界

- `backend/internal/domain` 不依賴 HTTP/Redis/SQL 具體實作；權限檢查屬 service/policy 層。
- `backend/internal/transport` 僅處理解析、回應、認證中介層與錯誤映射。
- `android/core/*` 提供位置、API、儲存、主題共用能力；`feature/*` 依功能拆分。
- `console/src/features/*` 以功能隔離；`src/design-system/*` 承載 tokens/components；不要把業務邏輯放在通用元件。
- 即時訊息是加速通道；真實授權與持久化以資料庫和 Go Service 為準。

## 6. 完成定義（DoD）

對每個切片，以下全部成立才可勾選完成：

- [ ] 可建置、lint、格式檢查通過；無機密硬編碼。
- [ ] 核心流程有 unit test；API/DB/WS 有 integration test；至少一項失敗授權測試。
- [ ] 新增資料表有可回退 migration；索引、保留與刪除策略明確。
- [ ] API / event 契約及文件同步；破壞性變更有相容策略。
- [ ] Android / Web UI 使用共同 tokens，含 loading、empty、error、permission denied、offline 狀態。
- [ ] 完成可及性基本要求：語意標籤、鍵盤操作（Web）、觸控目標、非僅色彩區分。
- [ ] 有手動驗收步驟與測試證據，尤其是「撤銷分享後立即無法再取得位置」。
- [ ] 更新 `docs/12-backlog.md` 的進度，並說明已知限制。

## 7. Agent 回覆/PR 格式

每次完成任務請報告：`做了什麼`、`改動檔案`、`執行指令及結果`、`安全與權限檢查`、`尚未完成/風險`、`下一個 backlog ID`。不能虛構測試結果；無法執行時明確寫出原因。

## 8. 初始指令

如果 Repository 只有這份 Spec Pack，先執行 `docs/19-agent-handoff.md` 的 Bootstrap 任務，創建源碼專案骨架與 CI；再依 `docs/12-backlog.md` 完成 M0 → M1。**不要一次生成全部功能，避免未測試的大量程式碼。**

## 9. Coding Agent `/goal` 模式

當使用者透過支援該功能的 Coding Agent 設置 `/goal` 時，依 `GOAL.md` 的目標與驗收條件執行；`/goal` **不代表可跳過**本檔安全原則與 DoD。每完成一個可測試 checkpoint，更新 `docs/goal-progress.md` 和 `docs/12-backlog.md`，以實際的命令和 exit code 或測試報告作為證據。不要自行宣稱阻礙已解決；在需要外部憑證、實體裝置或人工核准時標記 BLOCKED / 待人工驗收。預設第一個 `/goal` 僅做 M0，後續獨立設定 M1、M2 等目標。


## 10. v0.4 新需求（強制，優先於 v0.3 舊角色描述）

1. **自選伺服器**：App 登入前可新增／測試／切換 Self-Hosted URL；不同 `instance_id` 的帳號、token、離線定位佇列、cache 全部隔離。實作見 `docs/24-custom-servers.md`。
2. **三角色 RBAC**：唯一角色 `owner|admin|user`（原文 `Owener` 統一拼為 Owner）。不建立 `operator`/`auditor` 角色；原本的維運/稽核工作改由 owner/admin 行動級 capability 管理。參見 `docs/25-rbac-access.md`。
3. **相同帳密**：同一 Server 的 Owner/Admin 使用與 Android 一般登入相同的帳號資料在 Console 登入；Console 仍需 MFA。App 管理區同一帳號進行短效 step-up；User 無權解鎖或登入 Console。所有權限**每次在 Go 後端確認**。
4. **移動資訊**：速度僅於可靠的 `moving + fresh` 顯示；靜止顯示「最後回報 X 前」；失效資料不得標示「現在」。三個維度 `motion_state`、`freshness`、`current_place` 不得混成單一狀態。見 `docs/26-location-state-place-overlay.md`。
5. **Place icon**：可靠且最新的座標位於私人自訂 Place、且 viewer 有額外 `can_view_place` scope 時，地圖 Marker 上方顯示地點類型圖標與名稱。Owner/Admin 管理身分不能存取私人 Place。
6. 新增/修改端點及 event 需同步 `contracts/openapi.yaml`、`contracts/ws-events.schema.json`、`docs/04-api-contract.md`、`docs/05-realtime-protocol.md` 與負向驗權測試；**文檔和程式若互相矛盾，拒絕採用較寬鬆授權**，先修正契約。
7. v0.4 Scope：`M0` 公開 discovery 契約；`M1` 選服／Owner/角色／共用認證；`M2` 速度／回報／狀態 UI；`M3` Console 完整管理；`M5` 私人 Place icon 與圍欄判定（M2 預留 View）。未完成的階段不得標示成已實作。
