# ADR 0005 — Orbit 採 GPL-3.0-only

日期：2026-11-22。狀態：依使用者明確選擇採用。

## 決策

- 使用者選擇 GPL 3.0；以 SPDX `GPL-3.0-only` 表示僅第 3 版，
  不自行增加「或更新版本」的授權。
- Orbit 自有原始碼（Android、Orbit Server、Orbit Console）、自有腳本、
  契約、設計 token 與文件，除個別檔案另有明示外，採此授權。
- 根 `LICENSE` 保留 GNU GPL v3 正式全文；README 說明適用範圍、
  無擔保與散布時對應原始碼等責任。npm metadata 使用相同 SPDX ID。
- 第三方程式、Gradle wrapper、依賴、容器與盤點中引用的授權原文，
  保留原始授權，不因根 LICENSE 被改授權。

## 影響與界線

- 取代 ADR 0001 的「專案 LICENSE 未決」；完成 BOOT-01 的授權決策部分。
- GPL 不等於 AGPL；僅透過網路使用而未傳送副本，不因 GPL v3
  自動產生 AGPL 式網路原始碼提供條款。實際散布仍須遵守 GPL 全文。
- 不代表 Redis RSAL/SSPL 分支已選定，也不代表第三方 NOTICE、
  artifact SBOM、對應原始碼提供、安裝資訊等正式發行合規工作已完成。
  詳見 `docs/27-dependency-license-audit.md`。
- 不擅自填寫真實姓名、法律主體或正式來源網站。檔案既有版權聲明保持不變；
  正式發行前確認權利歸屬、通知及可取得對應原始碼的位置。
- 遠端 CI 仍待實際執行，M0 不能因此全部標示完成，更不能進入 M1。
