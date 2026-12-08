# 19 — Coding Agent Handoff（可直接貼上）

## 第一個 Prompt：只做 M0 Bootstrap

```text
你是這個 Repository 的主要 Coding Agent。請先完整閱讀根目錄 AGENTS.md，
再讀 README.md、docs/00-product-brief.md、docs/01-scope-milestones.md、
docs/02-architecture.md、docs/08-design-system.md、docs/09-security-privacy.md、
docs/11-quality-acceptance.md、docs/12-backlog.md、docs/15-developer-workflow.md，
以及 contracts/openapi.yaml / design/mocha.tokens.json。

請「只執行」docs/12-backlog.md 的 M0（BOOT-01 ～ BOOT-09）。
建立可編譯、可部署的 Monorepo 專案骨架：
- Android：Kotlin + Jetpack Compose + Material 3 + Catppuccin Mocha
- Backend：Go + Chi + 健康檢查 + PostgreSQL/PostGIS + Redis
- Console：React + TypeScript + Vite + 同一份 Mocha Token
- Infra：Docker Compose + Caddy + migrations + .env.example
- CI：三端最低可行 lint/test/build、OpenAPI 和 token drift check

不要提前做好友定位完整功能，不要建立假可用的敏感管理 API。
所有 build/test 指令都實際執行，若環境缺少 Android SDK/Docker，標記未測並
說明原因。最後輸出：檔案清單、命令與實際結果、風險/限制、下一個任務 ID。
```

## 第二個 Prompt：M1 授權基礎

```text
依 AGENTS.md 及 docs/12-backlog.md 執行 M1。先閱讀 docs/03-domain-model.md、
docs/04-api-contract.md、docs/09-security-privacy.md、docs/16-database-spec.md。
以 user → session/device → friendship → sharing grant → policy tests 的順序
分段實作。對每個讀取位置或即時訊息的入口加入伺服器驗權。
朋友關係不自動共享位置；分享預設關閉，只有 owner 能開啟與撤銷。
管理員不得藉角色取得座標。完成並執行 SEC/AUTH/SHARE 相關測試。
```

## 第三個 Prompt：M2 定位 MVP

```text
依 AGENTS.md 的 M2 任務完成 Kotlin Android 前景定位、Go 位置 ingest/
latest read、Google Maps SDK 地圖與已授權好友 Marker、WebSocket/reconnect。
請遵循 docs/05-realtime-protocol.md 與 docs/06-android-app.md。
位置上報只可由所屬裝置執行，事件需 dedupe，且 GPS 權限/共享關閉時
不得隱藏上報。重點測試撤銷與 WebSocket race、斷線同步和位置新鮮度。
```

## 實作時的優先順序

1. 測試與安全的最小可行實現。
2. 資料模型與一致 API contract。
3. Android 與 Console 同步 Design Tokens。
4. 功能 UI / 響應式 / 無障礙。
5. 觀測、遷移、部署、文件。

## 不要做的事

- 不要把所有階段壓成一個巨大 commit / PR。
- 不要把設計預覽畫面當成連線實數。
- 不要自動搜集使用者本人或截圖中的真實座標作 demo。
- 不要試圖繞過手機權限、推播/省電限制或後端授權。
- 不要對使用者說「已完成」卻沒有成功執行的建置/測試證據。

## 使用內建 `/goal` 指令（替代一般 Prompt）

如 Agent 支援 `/goal`，優先使用根目錄 [`GOAL.md`](../GOAL.md) 的可直接貼上指令；與本文件的一般 Prompt 不要同時作為兩個相互競爭的任務。驗收證據記錄於 `docs/goal-progress.md`。


## v0.4 給 Coding Agent 的新增必讀

正式開始任何 M0–M6 `/goal` 前讀 `docs/24-custom-servers.md`、`docs/25-rbac-access.md`、`docs/26-location-state-place-overlay.md`，並以更新版 `GOAL.md` 的對應里程碑指令為準。不得使用 v0.3 Operator/Auditor 角色表生成資料結構或 UI；任何簽到/權限、位置 scope 與 WS schema 變更均要同步合約及負向測試。
