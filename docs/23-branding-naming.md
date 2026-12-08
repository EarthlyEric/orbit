# Orbit — 命名與識別規範

> 文件狀態：已確認產品名稱與 Android App 圖示來源；外部品牌標誌、網域、商標與發行識別碼仍待決定。

## 1. 命名決策

| 用途 | 名稱 | 備註 |
|---|---|---|
| 產品 | **Orbit** | 對外與規格文件使用的唯一產品名稱 |
| Android App | **Orbit** | App label / UI title |
| Android App 圖示 | `design/orbit.png` | 使用者提供的原始設計；App launcher 使用此圖 |
| Web 管理控制台 | **Orbit Console** | 瀏覽器 title、Sidebar 品牌標題 |
| Go 伺服器 | **Orbit Server** | 服務文件與日誌中的人類可讀名稱 |
| API | **Orbit API** | OpenAPI `info.title` |
| Git Repository | `orbit` | 建議名稱；最終依實際 Repo URL 決定 |
| 主題 | MD3 + Catppuccin Mocha | Android / Web 一致 |

Android launcher 圖示已指定為 `design/orbit.png`，詳見 `docs/06-android-app.md`。此決策不代表註冊商標或其他行銷用途的 Logo 已定案。

## 2. 未決定事項（Agent 不得憑空決定正式發布設定）

- 其他用途的正式 Logo、標語與商標註冊狀態仍未確認。
- 公開網域與 API Host；Docker 本機部署應使用環境變數，避免硬編碼域名。
- Android signing key 與 Google Play 發行識別；正式發行前必須決定，因為簽章與商店設定會影響升級。Android applicationId 已由使用者指定，見 ADR 0018。
- Go module path 與前端公開 URL：以 Git remote / 使用者持有網域為準。

M0 曾使用 `dev.orbit.selfhosted` 作為 Android applicationId；已由使用者於 2026-11-24 指定 `dev.destinysoul.orbit`，並依 ADR 0018 更新。`example.com/orbit/backend` 仍是 Go module placeholder；不得據此宣稱持有網域。

## 3. Coding Agent 一致性驗收

- [ ] Android 顯示名稱為 Orbit。
- [x] Android launcher 圖示以使用者提供的 `design/orbit.png` 為來源。
- [ ] Console 顯示 Orbit Console。
- [ ] OpenAPI title 為 Orbit API。
- [ ] README、AGENTS、GOAL、UI Wireframes 均使用 Orbit 名稱。
- [ ] Repo 名稱與專案目錄使用 `orbit`（如有授權建立/更名 Repo）。
- [ ] 不將正式域名、商標權屬或 App 簽署資訊視為已確定；採用指定 App 圖示不代表商標權利主張。
- [ ] 不改變既有位置授權、安全策略、Kotlin / Go / TypeScript 技術選型。

## 4. 與 UI 的關係

產品命名不代表重新設計介面：延用 `docs/08-design-system.md` 的 **Material Design 3 + Catppuccin Mocha** 配色、元件與無障礙規範。Android launcher 使用使用者提供的原圖；不得據此自行推定其他用途的 Orbit Logo、字標專用字體或額外品牌專色。


## v0.4 命名補充

- 產品 `Orbit`、Self-Hosted 節點 `Orbit Server`、Web `Orbit Console`。
- 角色識別僅 `owner/admin/user`，對外大寫 Owner/Admin/User。`Owener` 僅是輸入拼字，不能當 API role value。
- 每個伺服器以持久 `instance_id` 區分；其 `display_name` 是管理者設定的顯示文字，不代表任何官方認證。
