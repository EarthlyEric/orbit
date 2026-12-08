# 22 — Android / Web UI Wireframes 與交互規格

> 使用此文件製作版面，不要直接貼上第三方截圖。所有介面以 **MD3 + Catppuccin Mocha** 實現，兩端共用 Token，針對觸控與桌面密度分別排版。

## 共通 UI 準則

- **主背景** `base`，**分層容器** `surface0/surface1`，**主操作** `mauve`，**鏈結/次操作** `blue`，**成功** `green`，**警告** `yellow`，**危險** `red`。
- 圓角：卡片 `16`、面板 `24`、欄位 `12`、Chips/Buttons `pill`；水平/垂直間距以 4 為基準。
- 每個頁面均實作 `Loading / Empty / Ready / Error / Offline / Forbidden` 中適用的狀態；不使用虛構的假數字填充正式 UI。
- Icon style：**Material Symbols Rounded**（兩端採相近同一組語意 icon）；Web 可用合法 SVG icon assets，Android 使用相同視覺語彙的 Material Icon 或自有 VectorDrawable。
- 重要數值需有單位與資料更新時間；「目前在線」與「上次位置」不可混淆。
- Android edge-to-edge 由 Activity root 統一套用 safe drawing insets；任何標題、表單或主要操作不得被 status/navigation bars 遮住。

## A. Android Home / Map（M2）

### 直立手機 wireframe

```text
┌─────────────────────────────────────────┐
│ [☰] 所有好友                    [即時]  │
│     2 個可見位置                        │
├─────────────────────────────────────────┤
│           Google Maps SDK Map           │
│      [Place] [狀態] [Marker/Avatar]      │
├─────────────────────────────────────────┤
│ [開始/停止回報位置]              [重新整理]│
│ ┌─────────────────────────────────────┐ │
│ │ 好友 A       Place（有授權且 fresh） │ │
│ │ ● 靜止／最後回報／精度／可信速度      │ │
│ └─────────────────────────────────────┘ │
│ 好友位置                                │
│ [Avatar A／狀態] [Avatar B／狀態] →     │
│ 快速功能                                │
│ [歷史] [私人地點] [通知與安全] [此裝置] │
└─────────────────────────────────────────┘
```

**互動規則**：

1. 點擊 Marker 或橫向好友卡 → 同步選取，Marker 顯示 Mocha `mauve` 邊框，摘要卡更新。
2. 頁面可垂直捲動；地圖維持主要視覺區，人物摘要與快捷功能不以浮層遮住系統返回行為。
3. Google 地圖預設不自動持續追蹤其他人；點「定位自己」才置中自己。首次載入前需確認第三方地圖資料說明。
4. 選中的好友若撤銷共享 → Marker 立即移除、Sheet 改成「分享已停止」，不得保留座標。
5. Marker freshness >120 秒不可標示「現在」，>15 分鐘須顯示過期/離線與「最後回報」。
6. 背景定位需要獨立設定，不應從主畫面一鍵偷偷啟動。

### 地圖元素

| 元件 | 規格 |
|---|---|
| 自己的 marker | Teal 內點 + 精度圈；GPS 拒絕時顯示無法定位狀態 |
| 好友 marker | 自有 Avatar/縮寫，選取 mauve 光圈，過期時 `schedule` icon |
| 到離地點 | 半透明 Blue 圈，編輯時 radius slider + 明確儲存/取消 |
| 動作鈕 | MD3 FAB，單一主要操作 + secondary small FAB |
| 選中人物卡 | Rounded 24、surface0；Place、freshness/motion、最後回報、精度、可信速度分欄呈現 |
| 橫向好友卡 | Avatar/縮寫、名稱、授權 Place、freshness 與最後回報；選取後同步地圖 Marker 與人物卡 |

### Tab/Navigation

首次登入／恢復 session 直接進 `Map`；選單以帳號／Server 卡片及分組列提供 `Map`、`Friends`、`Trips`、`Places`、`Safety`、`Devices`、管理區與登出。地圖首頁保留最常用四個快捷入口；不複製參考圖品牌、個資、廣告或未授權功能。

## B. Android Friends / Sharing（M1）

```text
┌───────────────────────────────┐
│ ← 好友                       + │
│ [全部] [邀請中] [已封鎖]        │
│ ┌───────────────────────────┐ │
│ │ Avatar A    已成為好友     │ │
│ │ 分享狀態：尚未分享         │ │
│ │ [管理分享]                │ │
│ └───────────────────────────┘ │
│       ...                     │
└───────────────────────────────┘
```

`SharingSettings` 必須清楚列出「我 → 這位好友」的權限。首次開啟 latest 需要明確 confirmation，預設為 off；`battery/history/geofence` 各自獨立勾選（未開發階段 disabled + 說明）；暫停或撤銷立即更新伺服器並回復 UI。不能把對方的共享設定誤作我的設定。

## C. Android History / Place / SOS（M4–M5）

- `History`（Android user only）：未同意/disabled 顯示明確 opt-in 說明、保留天數（預設 30d、不可超過 Server cap）、清除/停用與備份週期提示；同意後才能查自己的歷史。日期篩選最多 7 日且最多回看 90 日，旅程列表顯示開始/結束/估算距離/缺口數並可分頁。
- 路線回放只連接有連續回報的樣本；`gap_before=true` 必須中斷線段並顯示缺口提示，不以直線推斷未觀測路徑。Loading、empty、offline、error、denied 均有明確狀態，切帳號/Instance/離頁清除記憶體資料。Admin Console 永遠沒有私人歷史入口或 Place 推斷。
- `Place`：清楚的名稱/半徑/到離通知接收人設定；編輯界面顯示 circle overlay；GPS 精度過低時禁止假定到/離。
- `SOS`：獨立危險操作色、收件人清單、顯示要分享的資料與二次確認；回傳傳遞狀態，不顯示虛假救援承諾。

## D. Admin Console / Desktop（M3）

### 寬螢幕（≥1200 CSS px）

```text
┌────────────────────────────────────────────────────────────────────┐
│ Orbit                          Instance: production  ◉│ Top App Bar
├──────────────┬─────────────────────────────────────────────────────┤
│              │  概覽 Dashboard                                    │
│ ◇ Overview   │  ┌─────────┐ ┌─────────┐ ┌──────────┐             │
│ ○ Users      │  │ 在線裝置 │ │ WS 連線 │ │ 近5m上報 │             │
│ □ Devices    │  └─────────┘ └─────────┘ └──────────┘             │
│ ♧ Services   │                                                     │
│ ▣ Logs/Audit │  ┌─────────────────────┐ ┌──────────────────────┐ │
│ ⚙ Settings   │  │ HTTP p95 / error   │ │ API / DB / Redis     │ │
│ ▤ Backups    │  │ Timeseries Chart   │ │ Service Health      │ │
│              │  └─────────────────────┘ └──────────────────────┘ │
└──────────────┴─────────────────────────────────────────────────────┘
```

**Sidebar** 用 Mocha mantle；**Content** Base；統計卡片 `surface0`；圖表用 mauve/blue/teal，坐標軸/標籤須高對比；指標一律由真實 Backend 返回。

### 中型/小型 viewport

- 840–1199px：Rail 縮小到 72px，卡片兩欄；數據表有明確水平 scroll，不截斷動作欄。
- <840px：Navigation Drawer 用 modal，卡片單欄或雙欄自適應；Header 控件可折行；主要按鈕仍可點選。
- 表格欄位使用可折疊詳細列或 Mobile Card，不能單純縮小字體到不可讀。

## E. Console 各頁細部表現

| 頁面 | Primary content | 主要動作 | 額外驗收 |
|---|---|---|---|
| Overview | 統計卡片、服務健康、曲線 | 手動重整/時間範圍 | 每張卡有最後更新時間；無座標 |
| Users | 搜尋/篩選/分頁資料表 | 停權/解禁 | reason + MFA re-auth + Audit |
| Devices | 裝置、版本、last_seen、電量（如適用） | 檢視設備健康 | 不顯示位置點/歷史 |
| Services | API/Postgres/Redis 健康與錯誤率 | 重整 | 只有已授權操作員可操作維運動作 |
| Notifications | 推播 provider 與失敗/佇列計數 | 測試 provider 連線（後續） | 事件不含私人內容 |
| Audit | 事件、actor、target、time、result | 篩選/查詢 | 只讀且脫敏，防大查詢 |
| Settings | 系統設定表單、註冊模式、地圖 URL | 儲存變更 | 校驗、CSRF、MFA、server whitelist |
| Backups | 最後備份、保留、恢復演練狀態 | 查看結果 | Web 不提供危險的一鍵明文還原 |

## F. 文字/類型規格

| 名稱 | Font size | Line height | 應用 |
|---|---:|---:|---|
| headlineLarge | 32 | 40 | 頁面標題 |
| headlineSmall | 24 | 32 | 區塊主標 |
| titleLarge | 22 | 28 | BottomSheet/卡片標題 |
| titleMedium | 16 | 24 | 卡片/表格次標 |
| bodyLarge | 16 | 24 | Android 重要內文 |
| bodyMedium | 14 | 20 | Web table / 一般說明 |
| labelLarge | 14 | 20 | Buttons / Chips |
| labelSmall | 11 | 16 | 細節標籤（不可承載重要資訊唯一通道） |

Android 單位為 `sp`，Web 為 CSS `px`，皆隨系統可及性設定擴大。

## G. 視覺驗收

- Android 截圖測試至少：登入、好友無共享、好友已共享、定位延遲、撤銷成功、權限拒絕。
- Console screenshot/Playwright 至少：Desktop Dashboard、Tablet Drawer、Mobile 360px、Users Table、403/空狀態。
- 對照 Mocha Token 檢查 primary/surface/onSurface/shape 無差異；Icon sizes 和 touch targets 在兩端一致。


## H. v0.4 Android 首頁（地點 icon / 移動與最後回報）

```text
┌──────────────────────────────────────┐
│ [←]       Orbit Map          [選服]  │
│                                      │
│           [🏠 家]                    │ ← 僅獲 Place 授權且 fresh 才有
│         [● 靜止中]                  │ ← moving 時為 [現在] + 速度標籤
│           (Avatar)                   │
│                                      │
│   ┌──────────────────────────────┐   │
│   │ 好友 A               [80%]   │   │
│   │ 靜止中 · 最後回報 45 秒前     │   │
│   │ 地點：家（已獲地點授權）      │   │
│   └──────────────────────────────┘   │
└──────────────────────────────────────┘
```

- 自選伺服器在登入前有 `ServerSelector`，設定中能切換；不可在地圖上切換後仍保留舊 Instance Marker。
- Owner/Admin App 設定新增「管理功能」入口：需要同一帳密 + MFA step-up；User 不可看到，直接呼叫 endpoint 仍會被拒。
- `MapPlaceMarker` 順序：place icon/name 在上 → freshness/motion chip → Avatar；Stale 隱藏目前 Place，顯示最後回報。
- Console 與 Android 共用 `MD3 + Catppuccin Mocha`；不同螢幕尺寸符合原文件 A–G 的布局要求。
