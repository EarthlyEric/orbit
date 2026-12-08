# 03 — 領域模型、狀態與規則

## 核心實體

| 實體 | 主鍵 | 概念 |
|---|---|---|
| User | UUID | 主體、個人資訊、登入狀態 |
| Device | UUID | Android 裝置、上線/電量/推播能力 |
| Friendship | UUID | 好友雙向關係；與共享授權獨立 |
| SharingGrant | UUID | `owner_id → viewer_id` 的單向分享允許 |
| LatestLocation | device_id | 一個裝置的最新座標（單位為每裝置） |
| LocationSample | UUID | 使用者**同意保留歷史**才寫入 |
| Place | UUID | 使用者自訂地點和半徑 |
| GeofenceSubscription | UUID | owner 對 viewer 額外允許到離通知 |
| Notification | UUID | 已授權受眾的事件通知 |
| AuditEvent | UUID | 安全與管理操作的不可任意編輯記錄 |
| Session | UUID | 登入 session / refresh rotation |

## 共享權限（最重要）

- Friendship 是 **mutual**；`pending → accepted / declined / blocked / removed`。
- SharingGrant 是 **單向**：A 給 B ≠ B 給 A；需好友關係 `accepted` 且 A 明確操作後 `active`。
- 每個 grant 包含 `can_view_latest`、`can_view_history`、`can_receive_geofence`、`can_view_battery`、`revision`。
- 預設僅允許 A 新增 `can_view_latest=true`，其餘都為 false，且需使用者主動按下同意。
- 撤銷或解除好友關係時 grant 立即失效（HTTP/WS 皆適用）；刪除 blocked 對象不再收到新事件。
- 被授權者不可重新分享、轉售或匯出他人歷史；MVP 禁止第三方座標匯出 API。

## 位置新鮮度定義

以伺服器接受的 `recorded_at` 與當前時刻比較（同步時需校驗時鐘漂移）：

| 狀態 | 條件 | UI 表現 |
|---|---|---|
| `fresh` | 年齡 ≤ 120 秒 | 正常 Marker + 時間戳 |
| `delayed` | 120 秒至 15 分鐘 | 顯示「上次更新」、降低強調、不可標示即時 |
| `offline` | 超過 15 分鐘 / 未上線 | 不展示為即時；可顯示最後更新時間（依權限） |
| `unknown` | 尚未分享/無資料 | 不顯示 Marker |

> `recorded_at` = server-validated event time；`received_at` = server ingest time，兩者皆記錄。用戶位置顯示不得以 App 狀態圖示推斷人的安全。

## 行程（M4）

`Trip` 以同意保存的 samples 經可重算算法聚合（時間斷點、移動速度與距離閾值）。先提供**個人**歷史；只有額外 grant 才可提供觀看他人歷史。斷續數據不插值成實際移動軌跡，UI 需標記缺口。距離為估算值，非里程計。

## 裝置模型

同一帳號可有多個 Device；MVP 顯示自己設定的「主要定位裝置」，以免多設備位置互相跳轉。`Device` 只對其擁有者可操作，Admin 可禁用其 session，但不可發出強制定位命令。

## API 的所有權檢查

`viewer` 看位置必須成立：`viewer authenticated` + `owner active` + `friendship accepted` + `grant active` + `capability enabled` + `device active` + `not blocked`。任何一條不成立，就不得傳出座標。所有層都不可透過 `user_id` 參數越權。


## v0.4 角色、Instance、移動、Place 擴充

- `ServerInstance` 自身 `instance_id` 為持久 UUID，公開 discovery；`ServerProfile` **僅 Android 本機**，不與 `User` 共享或存在 Go `servers` 表。`Role` 僅 `owner|admin|user`，每帳號單 Instance 一個角色。
- `User.role` 僅用於**該 Instance**的管理 capability。Console 與 App 管理區使用相同 users/password hash，分別要求 Cookie MFA 或短效 admin step-up。一般分享授權與管理 RBAC 完全正交。
- `LatestLocation` 增加來源 `speed_mps/speed_accuracy_mps` 可選值、導出 `motion_state`、`speed_kph`、`last_reported_at`；freshness 與 motion 彼此獨立，不能讓動態速度覆蓋新鮮度。
- `Place.icon_key` 採 home/work/school/custom；SharingGrant 增加 `can_view_place`（預設 false）。`CurrentPlace` 僅是對 Owner 自訂 Place 的**可信且 fresh** 判定，不是對陌生地址自動推斷。
- Owner/Admin 無權因角色存取其他人的位置或 Place；可見地點時需本人身分或額外 place grant。
