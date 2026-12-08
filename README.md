# Orbit

**Self-Hosted、使用者明確同意才分享的好友定位平台。**

Orbit 讓一群人在自己架設的伺服器上分享即時位置。好友關係不等於自動分享：每位使用者對每位好友的分享都必須個別開啟，隨時可以關閉，關閉後伺服器立即拒絕後續讀取。管理員不會因為管理身分而看得到別人的精確座標。

| 元件 | 名稱 | 技術 |
|---|---|---|
| Android App | Orbit | Kotlin、Jetpack Compose、Material 3、Google Maps SDK |
| 後端 | Orbit Server / Orbit API | Go、Chi、PostgreSQL + PostGIS、Redis、WebSocket |
| Web 管理介面 | Orbit Console | React、TypeScript、Vite、MapLibre GL JS |
| 設計系統 | — | Material Design 3 語意 + Catppuccin Mocha（固定深色） |
| 部署 | — | Docker Compose、Caddy、Cloudflare Tunnel（預設） |

> **狀態（v0.4.0，開發中）**：M0–M2、M4、M5 已完成軟體驗收（自動化測試與模擬器），M3（Console）與部署維運仍有未完成項目；尚未經實體裝置與正式環境驗收；推播供應商（UnifiedPush）尚未設定時不會宣稱訊息已送達。各里程碑的實測紀錄與已知限制見 [`docs/goal-progress.md`](docs/goal-progress.md)，待辦見 [`docs/12-backlog.md`](docs/12-backlog.md)，變更紀錄見 [`CHANGELOG.md`](CHANGELOG.md)。

## 功能

- **同意式位置分享**：逐位好友開啟；地圖顯示更新時間、精度與電量；撤銷後立即無法再取得位置。
- **移動資訊**：可靠且新鮮的移動中資料顯示速度；靜止顯示「最後回報 X 前」；過期資料不會標示「現在」。移動狀態、新鮮度、所在地點是三個獨立維度。
- **私人 Place**：自訂地點與到達／離開通知；需好友額外授權才會在 Marker 上顯示地點類型與名稱，通知不含座標。
- **位置歷史**：預設關閉，使用者明確同意後才儲存，並有保留期限與清理。
- **SOS**：分享給預先指定的聯絡人。
- **自選伺服器**：Android 登入前可新增、測試、切換 HTTPS Orbit Server；不同 Instance 的帳號、token、離線佇列與快取完全隔離。
- **三角色 RBAC**：`Owner` / `Admin` / `User`。Owner 與 Admin 用同一組帳密登入 Console（需 MFA），App 管理區需短效 step-up；所有權限由後端逐次驗證。
- **帳號復原**：一次性復原碼、管理員重設碼、Owner 主機端復原指令、QR 裝置連結登入。
- **管理控制台**：使用者、裝置、服務健康、日誌、備份、稽核與地圖設定。只呈現系統狀態與最小化資訊，不提供預設讀取座標的能力。

Orbit **不會**也不允許：隱藏定位、繞過系統定位授權、偽裝系統提示、遠端強制啟動定位。Android 的背景定位與推播受平台限制，App 內會顯示實際狀態，不保證秒級或 100% 即時。

## 專案結構

```text
orbit/
├── android/          Kotlin + Compose App（核心：android/core/*，功能：android/feature/*）
├── backend/          Go 伺服器（domain / service / transport / storage 分層）與 orbitctl 維運指令
├── console/          React + TypeScript 管理介面（src/features/*、src/design-system/*）
├── contracts/        openapi.yaml（HTTP 契約來源）、ws-events.schema.json（WebSocket 事件）
├── design/           mocha.tokens.json — Android / Web 共用設計 Token
├── infrastructure/   Docker Compose、Caddy、Prometheus、備份與 systemd
├── scripts/          token 產生、契約檢查、smoke、備份與安全測試腳本
└── docs/             規格、架構、安全、ADR（docs/adr）、驗收案例
```

## 快速開始

### 需求

Node 22.23.4 / npm、Go 1.27.4、Java 21、Android SDK 37.0（Build Tools 37.0.0）、Docker Compose v2。Gradle 不會自動下載 SDK，請自行安裝。版本選擇見 [ADR 0001](docs/adr/0001-m0-bootstrap.md)、[ADR 0004](docs/adr/0004-target37.md)。

### 建置與測試

```sh
npm ci
npm test
npm run lint
npm run build
npm run contract-check

cd backend
go test ./...
go vet ./...
go build ./cmd/...
```

Android（Windows 使用 `android\gradlew.bat`）：

```sh
android/gradlew -p android assembleDebug assembleDebugAndroidTest lintDebug testDebugUnitTest
android/gradlew -p android connectedDebugAndroidTest   # 需要模擬器或實體裝置
```

`make test`、`make lint`、`make build` 等目標是上面指令的捷徑，完整清單見 [`Makefile`](Makefile)。

### 資料庫整合測試

`ORBIT_TEST_DATABASE_URL`（必要）與 `ORBIT_TEST_REDIS_URL` 只能指向**可丟棄的專用測試資料庫**，測試會重建資料表。也可以使用完全隔離、沒有持久 volume 與公開連接埠的測試 Compose：

```sh
docker compose -f infrastructure/compose.test.yaml up --build --abort-on-container-exit --exit-code-from tests
docker compose -f infrastructure/compose.test.yaml down
```

### 本機啟動

```sh
cp .env.example .env     # 填入唯一的資料庫密碼（需 URL-safe）；.env 不可提交
docker compose --env-file .env -f infrastructure/compose.yaml up --build -d --wait
node scripts/smoke.mjs http://localhost/
```

預設 HTTP 僅供 localhost 驗證；Android 不接受明文 HTTP，正式站點需要自己的網域與 TLS。若設定 `ORBIT_BASE_PATH=/orbit`，smoke URL 改為 `http://localhost/orbit/`。Console 位於 `{base}/console/`，使用 hash routes。

> 不要對既有實例執行 down migration 或 `docker compose down -v`，這會破壞 Instance 身分與資料。

## 部署與首次設定

完整步驟見 [`DEPLOY.md`](DEPLOY.md)（Cloudflare Tunnel 為預設，也可改用 Caddy 直接申請憑證；取捨見 [ADR 0026](docs/adr/0026-cloudflare-tunnel-default-deployment.md)）。維運、備份與還原演練見 [`docs/10-deployment-operations.md`](docs/10-deployment-operations.md)。

全新 Instance 透過 Console 的 `#/setup` 完成一次性 Owner 初始化，部署者需先設定：

- `ORBIT_MFA_ENCRYPTION_KEY`：加密 MFA 種子，請與資料庫備份分開保管，遺失後所有人的 MFA 都要重新綁定。
- `ORBIT_BOOTSTRAP_TOKEN`：僅供首次設定，建立 Owner 後移除。
- `server_settings.console_origin`：Console 的精確 HTTPS origin。

TTY 備援：`orbitctl owner init`。環境變數完整說明見 [`.env.example`](.env.example)。

## 建置通道

CI 會依通道為 APK 與映像加上版本與 commit 識別；Android App、Console 與 Server 只和**同一個 commit 建出的**對應端連線（[ADR 0027](docs/adr/0027-nightly-builds-and-release-signing.md)、[ADR 0028](docs/adr/0028-release-versioning-and-build-matching.md)）。

- `nightly`：每日從 `main` 建出已簽署 APK 與 ghcr.io 映像，發佈為滾動 pre-release。
- `release`：發佈 `vMAJOR.MINOR.PATCH` GitHub Release 時觸發。

簽署與地圖 key 需要的 GitHub secrets：`GOOGLE_MAPS_ANDROID_API_KEY`、`ORBIT_ANDROID_KEYSTORE_BASE64`、`ORBIT_ANDROID_KEYSTORE_PASSWORD`、`ORBIT_ANDROID_KEY_ALIAS`、`ORBIT_ANDROID_KEY_PASSWORD`。一般 CI（`ci.yaml`）不需要任何 secret；未設定地圖 key 時 App 以「無地圖」狀態建置。

## 設計 Token

Android 與 Web 共用 [`design/mocha.tokens.json`](design/mocha.tokens.json)。`npm run tokens` 產生兩端使用的檔案，`npm run tokens:check` 檢查是否漂移。新增顏色、圓角或字型前先改 Token，不要在程式裡寫死 HEX。

## 文件導覽

| 想了解… | 看這裡 |
|---|---|
| 產品目標與使用者故事 | [`docs/00-product-brief.md`](docs/00-product-brief.md)、[`docs/01-scope-milestones.md`](docs/01-scope-milestones.md) |
| 架構、領域模型、資料庫 | [`docs/02-architecture.md`](docs/02-architecture.md)、[`docs/03-domain-model.md`](docs/03-domain-model.md)、[`docs/16-database-spec.md`](docs/16-database-spec.md) |
| 安全與隱私（改資料層前必讀） | [`docs/09-security-privacy.md`](docs/09-security-privacy.md)、[`docs/28-security-accessibility-review.md`](docs/28-security-accessibility-review.md) |
| HTTP / WebSocket 契約 | [`docs/04-api-contract.md`](docs/04-api-contract.md)、[`contracts/openapi.yaml`](contracts/openapi.yaml)、[`docs/05-realtime-protocol.md`](docs/05-realtime-protocol.md)、[`contracts/ws-events.schema.json`](contracts/ws-events.schema.json)、[`docs/21-admin-api-contract.md`](docs/21-admin-api-contract.md) |
| 自選伺服器、RBAC、位置狀態 | [`docs/24-custom-servers.md`](docs/24-custom-servers.md)、[`docs/25-rbac-access.md`](docs/25-rbac-access.md)、[`docs/26-location-state-place-overlay.md`](docs/26-location-state-place-overlay.md) |
| Android / Console / 設計系統 | [`docs/06-android-app.md`](docs/06-android-app.md)、[`docs/07-admin-console.md`](docs/07-admin-console.md)、[`docs/08-design-system.md`](docs/08-design-system.md)、[`docs/22-ui-wireframes.md`](docs/22-ui-wireframes.md) |
| 通知與電子圍欄、可觀測性 | [`docs/17-notifications-geofencing.md`](docs/17-notifications-geofencing.md)、[`docs/18-observability.md`](docs/18-observability.md) |
| 開發流程、品質與驗收 | [`docs/15-developer-workflow.md`](docs/15-developer-workflow.md)、[`docs/11-quality-acceptance.md`](docs/11-quality-acceptance.md)、[`docs/20-test-cases.md`](docs/20-test-cases.md) |
| 決策紀錄 | [`docs/adr/`](docs/adr)、[`docs/13-decisions-and-assumptions.md`](docs/13-decisions-and-assumptions.md) |
| 命名與品牌 | [`docs/23-branding-naming.md`](docs/23-branding-naming.md) |
| 第三方授權盤點 | [`docs/27-dependency-license-audit.md`](docs/27-dependency-license-audit.md)（盤點清單，不是發行合規核准） |

## 貢獻規則

- 以垂直切片實作：DB migration、Go service/API、測試、Android／Console 接線與文件一起更新，依 [`docs/12-backlog.md`](docs/12-backlog.md) 順序進行。
- 新增 endpoint 要同步更新 `contracts/openapi.yaml`、`docs/04-api-contract.md` 與授權測試；新增 WebSocket 事件要同步事件 schema 與 `docs/05-realtime-protocol.md`。文件與程式互相矛盾時，不採用較寬鬆的授權。
- 所有位置與座標存取都在後端逐次驗權，不依賴前端隱藏 UI。
- 一般 log 不記錄 JWT、refresh token、精確座標、完整 IP、密碼或個資。
- 測試與 fixture 只使用合成帳號與虛構座標，不放入真實個資。不要提交 `.env`、私鑰、推播金鑰或真實位置資料。
- 使用 Coding Agent 時，先讀 [`AGENTS.md`](AGENTS.md)；`/goal` 模式見 [`GOAL.md`](GOAL.md)。

## 授權

GNU GPL v3，僅第 3 版（SPDX：`GPL-3.0-only`），全文見 [`LICENSE`](LICENSE)，決策見 [ADR 0005](docs/adr/0005-project-license.md)。第三方元件保留其原授權。本軟體不提供擔保。

Android App 圖示為使用者指定的原始設計（[`design/orbit.png`](design/orbit.png)），不代表商標註冊或所有權主張；正式 Logo 與網域尚未決定。目前 Android `applicationId` 為 `dev.destinysoul.orbit`（[ADR 0018](docs/adr/0018-android-application-id.md)），Go module path `example.com/orbit/backend` 仍是 placeholder。
