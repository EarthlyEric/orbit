# 08 — 跨端 Design System：Material Design 3 + Catppuccin Mocha

## 核心原則

1. **MD3 決定**：語意色彩角色、元件的層級、形狀、狀態回饋、密度、排版、可及性與 Motion。
2. **Mocha 決定**：固定深色 palette，不跟隨 Android Dynamic Color 動態覆蓋。兩端色碼共用一份 JSON Token。
3. **適配平台**：Android 使用原生 Compose MD3；Web 使用 TypeScript/React 自建 MD3-style Design System 元件，確保鍵盤與語意可及性。
4. **地圖**：應用介面可以全 Mocha，地圖底圖應保持地物/道路/標籤可辨，選中 Marker 顏色與道路對比要測。

## 正式 Mocha 原色表

| Token | HEX | 用途 |
|---|---|---|
| `base` | `#1e1e2e` | app background |
| `mantle` | `#181825` | Drawer / 側欄 |
| `crust` | `#11111b` | 最深背景 |
| `surface0` | `#313244` | Card |
| `surface1` | `#45475a` | Hover/secondary surfaces |
| `surface2` | `#585b70` | Border/subtle elevation |
| `text` | `#cdd6f4` | 標題/內文 |
| `subtext0` | `#a6adc8` | 次要文字 |
| `mauve` | `#cba6f7` | Primary |
| `blue` | `#89b4fa` | Secondary / Links |
| `green` | `#a6e3a1` | Success / 新鮮定位 |
| `yellow` | `#f9e2af` | Warning / 延遲 |
| `red` | `#f38ba8` | Error / SOS / 危險操作 |
| `teal` | `#94e2d5` | 中性位置輔助 |

更多 Token 見 `design/mocha.tokens.json`。MD3 `onPrimary` 建議 `base`，`onSurface` 為 `text`；元件狀態至少涵蓋 idle/hover/focus/pressed/disabled/selected。

## MD3 色彩映射

| MD3 semantic role | Token |
|---|---|
| `primary` | `mauve` |
| `onPrimary` | `base` |
| `primaryContainer` | `surface1` |
| `onPrimaryContainer` | `text` |
| `secondary` | `blue` |
| `onSecondary` | `base` |
| `background`, `surface` | `base` |
| `surfaceContainerLow` | `mantle` |
| `surfaceContainer` | `surface0` |
| `surfaceContainerHigh` | `surface1` |
| `onSurface` | `text` |
| `onSurfaceVariant` | `subtext0` |
| `outline` | `surface2` |
| `error` | `red` |
| `onError` | `base` |

**檢查**：以上是產品設計映射，不是 Google 自動生成的完整色彩 tonal palette。實作需補齊 MD3 所需欄位並用對比度測試驗證；不符合 AA 時優先調整前景字色/容器對比，不改動固定主色設計原則。

## 排版與尺寸

- 字體：`Noto Sans TC`，fallback `system-ui` / Android 系統無襯線；等寬資訊可使用系統 monospace。
- 行高：body 1.5 以上；指示資訊使用明確單位與時間區間。
- Space unit：4dp/px；常用 4、8、12、16、24、32。
- 圓角：small 8、medium 12、large 16、extraLarge 24、pill 9999。
- 最小觸控/點擊目標：Android 使用 `{accessibility.androidMinTouchTargetDp}`；Web 使用 `{accessibility.webPreferredTouchTargetPx}`，兩端皆為強制下限。
- Elevation：深色底使用 surfaceContainer 分層，shadow 為輔，不依賴透明模糊才能看清。

主 icon 系統使用 **Material Symbols Rounded**：Android Compose 與 Web SVG 保持形狀、語意、尺寸一致；資產須合法授權，禁止直接使用第三方 App 原始圖標。詳細 layout 與 typographic scale 見 `docs/22-ui-wireframes.md`。

## 主要元件

| Android Compose | Web React/TS | 規範 |
|---|---|---|
| `Scaffold` | `AppShell` | 一致 top bar/header |
| `ModalBottomSheet` | `Drawer` / `Dialog` | 行動裝置底部詳情，Web 視空間選擇 |
| `FloatingActionButton` | `Fab` | 地圖主要操作 |
| `Card` | `Card` | surfaceContainer + 16px radius |
| `FilterChip` | `Chip` | 可選狀態不可只有色差 |
| `NavigationBar` | `NavigationRail/Drawer` | 依裝置寬度自適應 |
| `Snackbar` | `Snackbar` | 即時回饋，不承載唯一重要資訊 |

## 地圖標記規格

- 自己：`teal` 的定位點；好友：使用者 Avatar 圓形加邊框，選取狀態用 `mauve` 亮邊。
- 過期：加上小時鐘與「最後更新」文字；缺權限：隱藏 Marker，不顯示模糊殘留點。
- 圍欄：半透明 `blue` + 辨識度足夠的 outline，區分編輯/檢視模式。
- 電量顯示含 `%` 與文字；低電量可用 `yellow`/`red` 但不得依顏色唯一判讀。

## 跨端 Token 同步

`design/mocha.tokens.json` 是本專案的自訂簡明 Token 格式（不是完整 DTCG 規範實作），也是唯一真相。`node scripts/generate-tokens.mjs` 先以
`design/mocha.tokens.schema.json` 驗證結構、參照與互動限制，再一次產生：

- `console/src/design-system/tokens.css`：`:root` 下的 `--color-*`、`--shape-*`、
  `--spacing-*`、`--type-*`、`--motion-*` 與觸控目標 CSS variables。React
  元件只引用這些 variables，不直接複製 palette 值。
- Android `core/design/Color.kt`、`Shape.kt`、`Type.kt`：Compose 的完整
  Material3 1.3.2 `ColorScheme` 36 個可用 slot、Shapes、Typography 與共用
  interaction tokens。共享規格中的 fixed color roles 因此版本尚未提供對應
  `ColorScheme` slot，保留於 `OrbitFixedColors`，不得以 fallback 色替代。
- `android/app/src/main/res/raw/map_style_dark.json` 與
  `design/generated/map-style-resolution.json`：每個 Google Maps style 色彩都可
  回溯至 token；不與 Cloud-based styling / Map ID 混用。

有 `over` 的結構化 alpha 色會以 sRGB、nearest rounding 預合成為不透明色；
scrim/state layer 沒有 `over`，保留 base + runtime alpha。CI 使用
`npm run tokens:check` 拒絕 unknown/cyclic reference、generated drift 或手改
產物。禁止直接修改生成檔而不改 JSON。


## v0.4 新元件 Tokens / 標記狀態

- `ServerSelector`（Android 登入頁）、`InstanceBadge`（兩端設定/管理頁）、`RoleChip`（Owner/Admin/User）、`AdminUnlockSheet`（App step-up）、`MapPlaceMarker`（PlaceIcon 位於 Avatar 上方）、`MotionChip`（移動/靜止/未知）、`LastReportedLabel`（相對＋可讀絕對時間）。
- Mocha 語意：`fresh=green`、`moving=blue`、`stationary=teal`、`delayed=yellow`、`offline=overlay0`、`danger=red`，須同時提供文字/圖示，不可只靠色彩。
- Place icon 映射：`home`→`home`、`work`→`business_center`、`school`→`school`、`custom`→`place`（Material Symbols Rounded）；先用 `design/mocha.tokens.json` 登記映射，再在 Android Kotlin / Console TypeScript 生成共用常數。
- 窄螢幕 Place 名稱 maxLines 1 + ellipsis、可在 detail sheet 查看全文；StatusChip 不遮擋地圖 Zoom、系統 Bar、底部 sheet drag handle。
