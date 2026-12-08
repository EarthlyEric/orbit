# 15 — 開發流程、規範與工具命令

## Monorepo 工作方式

建議使用 git；每個切片一個 PR，分支如 `feat/SHARE-01-grants`、`fix/WS-02-revoke-race`。PR 必須連到 backlog ID，附測試命令與結果、權限檢查截圖/紀錄、API/schema/Token 修改摘要。

## 程式與命名

- Go package 使用小寫；錯誤採 typed error 到 HTTP mapping；避免全域變數與 handler 直接 SQL。
- Kotlin public API 使用明確型別；UI `StateFlow`；`suspend` repository 操作；位置與分享服務分離。
- TypeScript strict，禁止濫用 `any`；API request/response 以 OpenAPI 產生或 Zod schema 校驗。
- SQL migrations 以時間或序號不可變命名；絕不編輯已發布 migration 的結果。
- Android / Web 不寫死 UI HEX，使用 `MochaTokens` 或 CSS token。

## 建議統一命令（由 Agent 補實作 Makefile）

```sh
make bootstrap       # 準備所需工具/環境說明與 lockfiles
make dev             # compose up + migrations
make test            # Go + Kotlin + TS tests（可分模組）
make lint            # 格式、靜態檢查、OpenAPI lint
make build           # 三端建置
make contract-check  # schema + tokens drift
make backup-test     # 測試環境備份還原驗證
```

> 上述是預期介面，Spec Pack 不是程式碼，不保證目前可執行；BOOT 任務必須建立。

## 開發環境

- Go 對應 `go.mod` 鎖定版號。
- Android Studio/Android SDK 對應 Gradle wrapper、Kotlin plugin 版本。
- Node LTS/pnpm（或團隊選定單一 package manager）使用 lockfile；不得未經記錄混用 npm/yarn/pnpm。
- Docker/Compose 跑 DB/Redis/API。Localhost/模擬器網路映射不能透過 `localhost` 假定 Android 裝置能連到 host。

## 重要測試資料

- Fixtures 用虛構 `user-a@example.test`、`user-b@example.test`、`user-c@example.test`。
- 測試位置採合成座標或固定虛構點，不取自使用者截圖。
- 必須有「被允許」「未授權」「撤銷」「封鎖」「過期」「多裝置」「斷線」資料組。
- Console 假資料只能在 storybook/dev 目錄標記 MOCK，不得在正式 Dashboard 顯示假的統計。

## Agent 輸出要求

每個任務回答包含：`目標 ID`、`新增/修改檔案`、`測試方式與實測結果`、`資安/隱私評估`、`不符合規格之處及原因`。工具不可用時不要以「應該可執行」取代實測。
