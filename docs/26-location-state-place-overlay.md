# 26 — 移動速度／最後回報／地點圖標 UI 與資料契約（M2, M5）

## 目的與 UI 參考解釋

依使用者提供的深色地圖畫面，選中的好友頭像上方有「地點 icon」，其下是狀態晶片（例如「現在」），下面以 MD3 Bottom Sheet 顯示名字、電量、地址與 Wi-Fi 狀態。**不複製人物頭像、原始商標或實際住址**。Orbit 應抽象實現三個彼此獨立的維度：`freshness`（資料是否新鮮）、`motion_state`（是否正在移動）、`current_place`（是否可靠判定位於本人自訂的 Place）。

## 位置樣本（單位與有效性）

`POST /api/v1/locations` 除既有欄位可選擇提供 `speed_mps`、`speed_accuracy_mps`（Android Location 有可信值才帶），非 null 值分別滿足 `[0,120]`、`[0,50]`；兩者必須同時提供或同時省略。來源時間用 `recorded_at`，伺服器接受時間 `received_at`，後端校驗來源時間、精度、物理不可能跳點，不可將 GPS 雜訊當速度。M2 ADR 0014 固定接受時間窗為 `received_at - 24h` 至 `received_at + 2m`；超過 24h 的佇列樣本拒絕，15 分鐘以上但未超過 24h 的有效樣本只能標示 offline。

速度只有在 `speed_accuracy_mps <= 5m/s` 時可信； moving 使用 `speed_mps - speed_accuracy_mps >= 1m/s`，stationary 使用 `speed_mps + speed_accuracy_mps < 0.7m/s`。移動需 3 筆連續可信樣本跨至少 15 秒；低速靜止需 2 筆跨至少 30 秒。無可信速度時只可用兩筆精度均不超過 100m、相隔至少 30 秒且位移未超過精度總和的樣本分類 stationary，不推算速度。相鄰位置精度都不超過 100m 時，位移不可超過 `120m/s * elapsed + 兩筆 accuracy 總和`；超過即拒絕，且不記錄座標 log。

Server 為最新位置輸出 `speed_kph: number | null`（由可信速度轉換，最多 1 位小數）、`motion_state: moving|stationary|unknown`、`freshness: fresh|delayed|offline`、`last_reported_at`（最近成功收到位置的 `received_at`）。`battery_pct` 與 `is_charging` 只有在裝置電量分享和 viewer 的 `can_view_battery` grant 都開啟時才輸出；裝置關閉 battery sharing 時，Server 不持久化新電量並清除既有 latest 電量/充電欄位。REST 與 `location.updated` 使用相同欄位語意；M2 尚未判定 `current_place`，M5 只有 fresh、可信且逐次授權的 Place membership 才輸出。狀態顯示**不得把推算值偽裝成直接量測**；低精度/沒有可靠速度則顯示未知，不虛構 `0 km/h`。

## 建議的去抖動狀態機（預設可配置）

- `fresh`：Server 接受的有效 `recorded_at` 年齡 ≤ 120 秒；`delayed`：>120 秒且 ≤15 分鐘；`offline`：>15 分鐘。若從未收到位置，無 Marker。
- `moving`：連續至少 3 筆可信速度／位移樣本，跨越至少 15 秒，最近可靠速度 ≥ 1.0 m/s（3.6 km/h）；速度估算不能只用兩筆高誤差距離直接相除。
- `stationary`：低速 <0.7 m/s 且持續至少 30 秒的可信樣本，或地點差值低於 GPS 精度容許區間；未確定、定位受限或資料間隔過大時為 `unknown`。
- 移動／靜止狀態是由**最新有效樣本**導出，不能把 `offline` 只因上次速度 >0 仍顯示為「正在移動」。服務端／Client 資料落後時先套用新鮮度降級。
- 速度高於合理上限或與位置變化衝突時置 `speed_kph=null` 並記錄不含座標的 validation metric；不能把原始資料 dump 到 log。

## Marker 上下層與 Bottom Sheet 文案

| 資料情境 | 地圖 Marker 上方（依序） | 選中後 Sheet | 禁止行為 |
|---|---|---|---|
| Moving + fresh | （如有合法 `current_place`）Place icon/名；`現在`；速度副標籤 | `移動中 · 12.4 km/h`、`最後回報 10 秒前` | 不因速度把 GPS 視為保證即時 |
| Stationary + fresh | （如有 Place）Place icon/名；`靜止中` | `最後回報 45 秒前`，速度不必顯示或顯示 `—` | 不把「停止移動」誤標成「離線」 |
| Unknown + fresh | （如有 Place）Place icon/名；`現在` | `狀態未知 · 最後回報 1 分鐘前` | 不杜撰 0 km/h |
| Delayed | 不顯示目前在 Place 的圖標；`最後回報 4 分鐘前` | 時間、`定位資料可能過期`，速度 `—` | 不展示「現在」或「正在地點內」 |
| Offline | `最後回報 20 分鐘前`＋失聯圖示，若座標仍可顯示明示其是舊座標 | `定位已過期`、最後回報時間 | 不顯示新鮮位置或繼續運動 |
| No grant / revoked | 不渲染 Marker | `位置未分享／分享已停止` | 不顯示舊座標、舊速度、舊 Place |

`現在` 僅表示**最近位置回報足夠新**，不是「人仍一定在該位置」。`最後回報` 按 `last_reported_at`、使用裝置本地時區相對格式，並提供點擊/輔助說明查看完整絕對時間；以單一 Clock/format function 產生文字，避免 App 各頁不同。UI 不透過 JavaScript/Android 本機猜測遠端在線狀態。

M2 Android presentation 會再以本機 Clock 做單向安全降級：Server 回傳 `delayed/offline` 時，不可因離線佇列剛送達而用新的 `last_reported_at` 把舊 `recorded_at` 顯示成「現在」；延遲時間至少顯示超過 120 秒，離線至少超過 15 分鐘。這只可把狀態降級，不得自行升級 Server 的 stale 狀態。

## Android 地圖與地址查詢（M2/M5）

- Android Map/Home 使用 Google Maps SDK 20.1.0，不設定 Map ID 或雲端樣式；API key 由 `MAPS_API_KEY` 環境變數或 Gradle property 注入，沒有 key 時不建立 MapView，仍顯示授權位置資料卡。設定 key 時，首次建立 MapView 前必須顯示資料流說明並取得使用者明確確認；未確認不呼叫 Google Maps SDK。Google 會收到地圖視野/圖磚請求；key 不得提交，發布時須限制 package、簽章 SHA-1 與 Maps SDK for Android。
- App 只把目前 REST/WS 已授權的 marker 座標交給 Google Maps SDK 在裝置上呈現；不傳送 Orbit auth token、帳號 ID、Place 名稱或 Place ID。授權、分享、儲存和 WS 仍由 Orbit Server 負責；不得使用 Google Geocoding API 或自動反查地址。
- M2 不做地址反查或對好友座標呼叫 Geocoder；M2 的 `current_place` 為 null。M5 可由 Server 根據私人 Place 與獨立權限輸出 fresh membership。未來明確地址動作使用 Android 系統 `android.location.Geocoder`（可能無 provider/網路結果），不自動判定 Place。

## Place 圖標層級與授權

- **地點 icon 應在狀態晶片上方**，例如 `[🏠 家]` 下一層 `[● 靜止中]`；Home=`home`，Work=`work`，School=`school`，Custom=`place`（Material Symbols Rounded，App 與 Console 保持 MD3 + Mocha）。可選 icon 字面值只作 UI，不能當 Place 授權結果。
- `Place` 為 Owner 私密資料。`places.icon_key` 採 allowlist：`home|work|school|custom`，`current_place` 只能由有地點所有權或**獨立同意的** `SharingGrant.can_view_place=true` 的 viewer 看到；其他合法看最新位置者仍只能看到一般 Marker 和座標，不得推斷地點名稱或是否「在家」。
- 自架 Instance 與後端自行在可信位置樣本上比對 Place：中心 + 半徑 (`ST_DWithin`)，採 enter/exit hysteresis 和連續可信樣本；當 GPS `accuracy_m` 太大（預設 > `min(radius_m / 2, 100m)`）或樣本延遲，回 `current_place=null`。不能以未確認的第一筆樣本立即宣稱「位於家」。目前策略採 `max(10m, min(radius_m × 10%, 50m))` hysteresis、兩筆可信樣本建立 baseline/轉換、baseline 靜默、相鄰樣本間隔不超過10分鐘。
- `current_place` 只回傳 `{id, name, icon_key}`，**不回傳 Place 中心與半徑**，同時必須符合分享最新位置 scope、place scope。使用者自己始終可看自己的 Place。
- 若兩個 Place 重疊：選面積較小且可信判定者，若半徑相同按使用者自定優先順序（不支援時以 ID 穩定排序），絕不可在短時間內反覆跳動。
- Place icon 顯示是**目前推定地點**，資料超過 fresh 時立即撤掉 icon；不可把舊資料標為目前仍在地點，也不可用 stale Place 字樣推斷居住/工作地。
- `can_view_place` **預設 false**，由 Owner 對每個好友獨立開啟；撤銷時 REST/WS、App Cache、UI 上方 icon 同步清除，且不影響其他 share scope。

## 交付先後（避免 M2/M5 矛盾）

- M2：完成速度、動靜狀態、最後回報的資料管線 + 文字元件；Place icon 的可重用 UI 容器與 null/無權限/過期狀態測試。**不需要在 M2 假造 Place 判定**。
- M5：完成 Place CRUD、Place 判定、`can_view_place` 授權、後端回傳 `current_place`、Google Maps SDK marker icon 組件接線與 enter/exit notification。Place 權限不足或 freshness 不再 fresh 時立即移除 Place overlay。
- 任何 REST 位置快照與 `location.updated` WS payload 的 `motion_state`、`speed_kph`、`last_reported_at`、`current_place` 意義一致；WS 推送前重新查權限。

## 驗收（至少）

- MV-01：可靠移動樣本顯示有單位的速度，停止並持續回報則顯示 `靜止中 · 最後回報 X 前`。
- MV-02：無可信速度、不足樣本或 GPS 飄移不能憑空顯示速度。
- MV-03：fresh vs delayed/offline 的 UI 不同；過期不會顯示 `現在` 或仍在 Place 的 icon。
- PL-01：有 `can_view_latest` 但沒有 `can_view_place` 的好友看不到 Place icon/name；有 grant 才可看到。
- PL-02：Place 判定需通過精度、遲滯與新鮮度；邊界抖動不會連續刷 enter/exit。
- PL-03：移除好友／撤銷 latest/place 權限立即清掉 icon/速度/最後位置與 cache。
- UI-STATE-01：240% 字級、TalkBack、窄螢幕與 RTL/不同長度地點名稱不溢出或遮蔽重要控制。
