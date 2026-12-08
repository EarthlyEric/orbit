# ADR 0006 — M0 CI 設定與遠端執行證據分開記錄

日期：2026-11-22。狀態：修正先前過度擴張的驗收前提。

## 問題

BOOT-07 要求建立 Go tests、Android compile/lint、Console typecheck/unit、
OpenAPI lint 與 secret scan 的 CI。先前將「必須先設定遠端倉庫並完成
GitHub Actions run」加入 M0 的硬性前提，規格沒有這項要求。
使用者已指出目前不必為此執行遠端 CI。

## 決策

- BOOT-07 的交付物是可驗證的 workflow 設定，不是遠端綠燈的宣稱。
  使用 actionlint 1.7.7 驗證語法、action inputs、expressions 等靜態規則；
  本機實際三端、契約、DB、部署與安全掃描證據另記於 goal-progress。
- workflow 同時加入固定版本 actionlint，供未來 CI 自我檢查。
  工具安裝在 Temp/opencode，不加入產品 runtime 依賴，不更動 SDK。
- BOOT-07 可記為「設定完成／本機靜態驗證通過」；遠端 jobs 的實際環境、
  action 執行、Linux race test 等仍為待驗證，不能標成已跑過或 CI green。
- `origin` 已依使用者提供的 repository 設定，但不因此獲得提交、
  推送或發布授權。本次不執行 push，也不觸發遠端 CI。
- 不改變功能驗收、權限原則或階段邊界；M0 結束不代表可以自行開始 M1，
  亦不代表正式發行安全／授權合規審查完成。
