# 17 — 地點、電子圍欄、通知與 SOS（M5）

## Places 與 Geofences

- Place 是使用者自己的私人資產，至少含 `name`、`center(lat/lon)`、`radius_m`。
- 使用者建立「家」、「工作」等名稱時，必須清楚顯示誰能得知到/離狀態；**好友關係不等於圍欄事件授權**。
- `geofence_subscriptions` 須同時符合雙方已接受好友、分享 owner 的 `can_receive_geofence=true`、subscription enabled。
- 採 Server side enter/exit：PostGIS `ST_DWithin` 或距離計算，以 `radius_m` + hysteresis 防止 GPS 飄移造成大量通知。
- 第一筆位置只能判定 `unknown → inside/outside`，預設**不發送**抵達/離開通知；至少兩次可信樣本確定轉換。
- GPS 精度太差時不判定；冷卻時間（例如 5 分鐘）可配置；每個事件有 dedupe id。
- 撤銷分享、解除好友或停用圍欄時，不再產生該 viewer 相關事件。

## 通知分類

| 類型 | 接收者 | 內容 | 觸發條件 |
|---|---|---|---|
| 好友邀請 | 指定邀請接收者 | 邀請者顯示名稱 | 已通過節流且未被封鎖 |
| 分享變更 | 對應雙方 | 已開啟/已關閉，不含座標 | 分享設定交易成功 |
| 圍欄到/離 | 經明確批准的 viewer | 地點別名與事件時間（不含 raw GPS） | owner 授權 + state transition |
| SOS | 預選緊急聯絡人 | 有人求助、時間、可在 App 授權查看 | owner 主動觸發 |
| 預設互動 | 指定好友 | 簡短訊息 | 雙方未封鎖，反濫用 |

**UnifiedPush 是 Orbit 唯一且必要的 push provider**；Server 缺少有效 subscriber/public key/private VAPID secret 時 fail closed。完全 Self-Hosted 只保證資料服務可自架；Android 背景推播最終交付速度視系統/OEM/使用者權限而定。若外部 provider 暫時不可用，App 仍提供站內 Inbox + 前景 WS，但不能把通知標示為已送達。FCM/MQTT 不作為 Orbit 的 fallback。

## SOS 使用者介面

- 明確「求助」按鈕 + 確認對話框；展示收件人和即將分享的資料。
- 只允許本人觸發，不提供管理員遠端觸發。後端建立 `SOS event`，避免原始位置作推播 payload。
- UI 只顯示目前可證明的狀態：**伺服器已收到**、**接收者已查看（若有回執）**；只有日後設定支援回執的 provider 才能顯示 provider accepted。不可混為「推播已送達」或「救援已抵達」。
- 系統說明：不保證即時送達，不能取代所在地的緊急電話/救援服務。

## API（M5）

```text
GET    /api/v1/places
POST   /api/v1/places
PATCH  /api/v1/places/{id}
DELETE /api/v1/places/{id}
GET    /api/v1/users/{ownerID}/geofence-options
GET    /api/v1/users/{ownerID}/geofence-subscriptions
PUT    /api/v1/users/{ownerID}/geofence-subscriptions/{placeID}
DELETE /api/v1/users/{ownerID}/geofence-subscriptions/{placeID}
GET    /api/v1/notifications
POST   /api/v1/notifications/{id}/read
POST   /api/v1/sos
GET    /api/v1/sos/{sosID}
POST   /api/v1/friends/{id}/quick-messages
```

每次讀寫 geofence option/subscription 都重新驗證目前 accepted/unblocked friendship、
owner `can_view_latest` 與 `can_receive_geofence`。Options 只能回 Place ID，subscription
只能回 viewer 自己設定的 alias、enabled 與 timestamp；不得回傳 owner Place 名稱或幾何。
SOS 請求必須帶 `confirmed: true`、1–10 個明確收件者與 allowlisted message key；
快速訊息也必須明確確認且只接受固定 message key，不接受自由文字。

Inbox 預設 20、最多 50 筆，只回傳通知種類、可選 alias/message key 與時間。WS
`notification.created` 只送目標收件者 opaque notification ID；App 重新以 REST 讀取 inbox。
目前 Server 已有 UnifiedPush Web Push adapter：通知交易成功後才
best-effort 呼叫 adapter；provider error 不會改變 Inbox/WS/API 成功結果，亦不會把
錯誤內容或 endpoint 寫入一般 log。adapter 只接受 canonical opaque UUID，實際序列化
payload 僅為 `{"notification_id":"<uuid>"}`；RFC8291 加密與 VAPID 設定由 adapter 負責。
目前尚未完成 push subscription migration、Android Connector registration/token rotation
與 live delivery acceptance，因此 provider 仍為 `not_configured`，不能呈現「已送達」。
目前 SOS 的 `server_received` 只表示 Orbit Server 已建立事件；`recipient_viewed` 只表示
收件者已讀，兩者均不代表 provider 已接受或救援已到。

所有端點需同步 OpenAPI 契約、WS schema、DB migration、正向/負向權限測試與 UI；
M0–M3 不能只造假的 endpoint 標已完成。


## v0.4 Marker Place icon vs 到離事件

「目前在私人 Place 的 icon」不是「抵達通知」。App 只有在 fresh + 精度可信 + 位置被判定在 Place + viewer 擁有 `can_view_place` 時渲染圖標；到離通知則仍需 `can_receive_geofence` 和 subscription。兩個 scope 獨立，不能互相推導。非 Place viewer 收到的位置資料中不得包含 Place 名稱/ID/icon_key/是否在家。M5 Google Maps SDK overlay 與 owner/viewer separation 見 `docs/26-location-state-place-overlay.md`。軟體驗收已由 PostGIS/HTTP、API37 Compose 撤權競速與 opt-in `OnMapLoaded` 測試驗證；Push provider 仍 `not_configured`，且未宣稱 live WebSocket transport、實體裝置或 production 驗收。
