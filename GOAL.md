# GOAL.md — Orbit v0.4 Coding Agent `/goal` 任務指令

> 本文件提供可貼入**支援 `/goal` 的 Coding Agent** 的目標敘述；Markdown 文件本身不會安裝或實作 `/goal`。以 `AGENTS.md` 為長期規範，`docs/goal-progress.md` 記錄真實測試證據。每次只執行單一明確里程碑。

## 共同完成條件

- 每個所需行為都有後端/Android/Console 適用的實作、單元/整合/介面測試、文件與契約同步。
- 不能跳過 `docs/25-rbac-access.md` 的 User 拒絕、Owner/Admin 隔離與角色降權，亦不能跳過 `docs/24-custom-servers.md` 的跨伺服器 token/queue 隔離。
- 所有位置資料依 `docs/26-location-state-place-overlay.md` 明確區分新鮮度／移動／Place；管理員不可因管理身分看私人座標。
- `docs/goal-progress.md` 記錄實際命令、exit code、測試報告、失敗和 BLOCKED。工具／SDK／實機缺失不等於 PASS。
- 修改單個能力後就驗證，不以「所有檔案已建立」取代真正測試。不要擅自開始下一個里程碑。

## 第一次：M0 Bootstrap

```text
/goal 閱讀 AGENTS.md、README.md、docs/24-custom-servers.md、docs/25-rbac-access.md、docs/26-location-state-place-overlay.md、docs/09-security-privacy.md、docs/12-backlog.md、docs/19-agent-handoff.md，完成 BOOT-01 至 BOOT-09。建立名為 Orbit 的 Kotlin/Compose Android、Go/Chi API、React/TypeScript Console、PostgreSQL/PostGIS、Redis、Caddy、Docker Compose、MD3 + Catppuccin Mocha tokens 和 CI。實作 GET /.well-known/orbit discovery 與契約測試；產出實例識別的持久化策略，但不做尚未驗收的登入/定位功能。每個 checkpoint 立即測試、更新 docs/goal-progress.md。完成所有 M0 驗收或客觀 BLOCKED 才結束；不得自行跳到 M1。
```

## 第二次：M1 自選伺服器 + Owner/Admin/User + 基礎分享

```text
/goal 依 AGENTS.md 和 docs/12-backlog.md 完成 M1 所有 AUTH/FRIEND/SHARE/ADMIN-01 任務，以及 SERVER-01 至 SERVER-03、RBAC-01 至 RBAC-04。Android 登入前提供伺服器選擇／測試／切換，驗證 HTTPS/discovery/instance_id，隔離已實作的不同 Server 資源；GPS queue、位置 cache、Marker 等資源須在引入它們的里程碑一併實作與驗收跨 Instance 隔離（ADR 0010）。Go 以一次性 CLI 建立唯一 Owner，註冊皆為 User；角色只有 owner/admin/user，Owner 可指派 Admin、Admin 不可改角色／碰 Owner；Owner/Admin 可使用同一帳密在 Android 登入、在 Console 登入並通過 MFA，App 管理區需短效 step-up，User 兩處均拒絕。分享授權預設關閉、撤銷立即生效。同步 DB migration、OpenAPI、Console/Android UI、測試與進度紀錄；禁止任何跨 Instance 憑證重用或管理權限繞過。
```

## 第三次：M2 即時定位 + 速度／最後回報

```text
/goal 依 AGENTS.md、docs/12-backlog.md、docs/26-location-state-place-overlay.md 完成 M2 全部 LOC/WS/ANDROID 任務與 MOTION-01 至 MOTION-03。Kotlin 合規上報速度（可信時才有）與時間；Go 驗證 GPS、推導 motion_state= moving/stationary/unknown、freshness= fresh/delayed/offline、last_reported_at 和 speed_kph；REST/WS schema 一致。地圖選中 Marker 移動時顯示速度，靜止時顯示最後回報，資料過期不得顯示「現在」。先建 Place icon View slot/null UI，M5 才實作真正 Place 判定。測試 GPS 漂移、過期資料、跨服污染、權限撤銷、舊資料覆蓋；實機限制標 BLOCKED，不得虛報 PASS。
```

## 第四次：M3 Owner/Admin Console + App 管理功能

```text
/goal 依 AGENTS.md、docs/25-rbac-access.md、docs/21-admin-api-contract.md 完成 M3 和 RBAC-05。完成 React+TypeScript MD3/Mocha Console，Owner/Admin 可登入並受不同 capability 限制；User 必須不能進入。Android 同帳密 step-up 後開放符合權限的管理頁，過期/切服/降權立刻鎖定；Owner 專屬角色變更與轉移要有 recent MFA + audit，禁止最後 Owner 被移除；Admin 只能操作獲授權的 User。部署、備份狀態、監控與安全整合測試；Console 和 App 管理 API 都不可繞過位置分享 scope。
```

## 第五次：M4 歷史／行程

```text
/goal 依 AGENTS.md 和 docs/12-backlog.md 的 M4 任務完成歷史 opt-in、保留、清理、行程聚合、UI；預設不得保存歷史。對位置歷史每次做 ownership/sharing policy 測試，失敗授權不得返回路線或推斷的 Place。更新文件、契約和真實測試證據。
```

## 第六次：M5 Places／地點 icon／通知／SOS

```text
/goal 依 AGENTS.md、docs/12-backlog.md、docs/17-notifications-geofencing.md 與 docs/26-location-state-place-overlay.md 完成 M5 和 PLACE-VIEW-01 至 PLACE-VIEW-03。建立私人 Place CRUD/icon_key、可信位置樣本判定與 hysteresis、SharingGrant.can_view_place 獨立授權，只有本人或已授權接收者可見 current_place 的名字/icon。Google Maps SDK Marker 上方顯示 [Place icon + 名稱]、下面顯示現在/靜止中/最後回報；位置延遲或撤銷時不再顯示『目前在家』。到離通知、SOS 和推播仍遵守既有同意與最小化原則。REST/WS/DB/Android/測試完整同步；邊界 GPS 漂移、未授權及撤銷情境全部通過。
```

## 第七次：M6 強化

```text
/goal 依 AGENTS.md 和 docs/12-backlog.md 完成 M6；驗證自架圖磚、背景定位、效能、無障礙、角色降級與跨 Instance 授權隔離。所有未驗收項保留 FAIL/BLOCKED，不能用文字勾選代替證據。
```

## `/goal` 使用限制

`/goal` 是特定 Coding Agent 產品介面的功能，並非所有 Agent 都提供；若沒有此命令，將相同文字當成一般任務 Prompt。不要將 `/goal` 寫成需要執行的 shell 命令，不要假設它能自行在背景無限循環。
