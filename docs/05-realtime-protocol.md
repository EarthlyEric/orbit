# 05 — WebSocket / 即時同步協議

> M2 已實作 session-bound ticket、`friends.latest` WebSocket 與 metadata-only outbox/Redis Pub/Sub。
> M5 的 gated `current_place`、target-only `notification.created` metadata 與
> Android UI 已完成軟體驗收；live WebSocket/實體裝置/production acceptance 仍不在本輪
> 證據內。Push event 只攜帶 opaque `notification_id`，Android 需 authenticated refetch
> 後送 delivery ACK。

## 建連

- Android 前景或可合法持續執行的位置服務可連 `wss://HOST/api/v1/ws`；M2 僅允許無 `Origin` 的原生用戶端，Console 不連位置 WS。
- 先用 Bearer 呼叫 `POST /api/v1/realtime/ticket` 取得 ≤30 秒、一次性、綁定 session/`auth_revision`/device/Instance 的 ticket；ticket 只可放在 WS 首個 bounded JSON `auth` frame，不可放 URL、query、subprotocol 或 log。ticket hash 才會儲存。Auth 成功前不推送任何敏感事件。
- Android 客戶端的 expiry sanity check 容許本機與伺服器最多 5 秒時計差；這不延長伺服器的 30 秒 TTL，逾期 ticket 仍由伺服器拒絕。
- `/ws` 拒絕 URL query、Cookie、Authorization header 與任何 browser Origin；ticket 失敗回傳通用 error 後關閉。
- Console 只訂閱服務指標/營運事件，不訂閱使用者位置訊息。
- client `ping` 以 ≤64 字元 nonce 回應 `pong`；WebSocket control ping/pong 每 25 秒並設 90 秒 read idle timeout、5 秒 write timeout。舊 session、過期 access、角色 revision 或 device 撤銷會關閉連線。

## Envelope（v1）

```json
{
  "v": 1,
  "type": "location.updated",
  "event_id": "uuid",
  "sent_at": "2026-11-20T07:00:01Z",
  "payload": {}
}
```

### Server → Client

| 事件 | Payload | 授權 |
|---|---|---|
| `session.ready` | `connection_id`, `server_time` | 已認證 |
| `subscription.ready` | `channel: friends.latest` | 已認證且為固定 channel |
| `location.updated` | 同 REST `VisibleLocation`；`current_place` 只在 fresh、可信且已獲 `can_view_place` 時附加 | 每次真正寫入前重新查目前 session、friendship、grant、device；battery/charging 需雙重 opt-in |
| `location.removed` | `owner_id` | 對仍有 current latest scope 的 viewer；不含座標 |
| `sharing.revoked` | `owner_id`, `grant_revision` | 原接收者，**不帶座標**；管理員重設碼兌換後 grant 改為 `paused` 時也送出（ACCOUNT-03），client 處理方式相同 |
| `notification.created` | `notification_id` | 僅目標收件者；只帶 opaque ID，不帶種類、alias、訊息、座標或 Place；好友重設密碼時通知分享者也用此事件（ACCOUNT-05） |
| `pong` | `nonce` | 本連線 |
| `error` | `code`, `request_id` | 本連線 |

### Client → Server

| 事件 | Payload | 作用 |
|---|---|---|
| `auth` | `v: 1`, `ticket` | 首次登入 WS |
| `ping` | `v: 1`, `nonce` | 活性檢查 |
| `subscribe` | `v: 1`, `channel: friends.latest` | 唯一允許的位置頻道 |
| `unsubscribe` | `v: 1`, `channel: friends.latest` | 停止訂閱 |

禁止任意 `subscribe user:<id>` 型頻道；朋友清單由 server 驗證與選出。WS 不作位置上傳通道，使用 HTTPS POST 以獲得較易處理的重試/去重語意。

## 一致性與撤銷

- 最新位置寫入、位置清除與分享撤銷在同一 PostgreSQL 交易寫入 transactional outbox；outbox 只含 event ID/type/owner/viewer/revision/timestamps，不含座標、電量、token 或 payload。Redis channel 按 `instance_id` 分隔，Redis 僅為可重建通知傳輸。
- grant 變更後，server 不再往該 viewer 傳送 `location.updated`，即使 viewer 已訂閱；所有 fan-out 必須使用 fresh session/grant/device/location query，Redis event 不是授權證據。
- 多 worker 以 outbox lease + Redis Pub/Sub 觸發 fan-out；at-least-once，慢 consumer 關閉後 REST snapshot 修復；Redis 斷線時關閉 WS 並重連，不影響 REST。
- Client 收到 `sharing.revoked` 或 `location.removed` 時，須依 payload 的 `owner_id` 立即從記憶體 snapshot 移除該人的位置與選取狀態，再重新拉取授權 snapshot；不得等 REST 回應才隱藏舊 marker。`sharing.revoked` payload 必須精確符合 `{owner_id,grant_revision}`，`location.removed` 必須精確符合 `{owner_id}`，無效 UUID/多餘欄位即關閉連線。若事件漏送，下一次 REST snapshot 仍不能返回未授權資料。
- `can_view_place` 撤銷時，server 不得再送帶 `current_place` 的位置；client 立即清空 Place 欄位並重新拉 snapshot，snapshot revision guard 必須拒絕撤權前已開始的較舊回應。`can_view_latest` 撤銷仍須立即移除整個 marker。stale 時 client 依有效 freshness 立即隱藏 Place，不等待 WS。
- `notification.created` 僅提醒目標收件者有 inbox 項目；payload 只有 opaque `notification_id`，詳細資料須由 bearer-authenticated `GET /notifications` 重新讀取。Android Safety 頁將事件視為 invalidation signal 並重新抓取 inbox，不直接呈現 WS payload。通知事件以已認證 session 為目標，不要求好友位置 channel 已 ready；不得因此擴大 `friends.latest` 授權。事件不含種類、推播內容或任何位置/Place 欄位。
- WS 不保證 exactly once；透過 `event_id` 去重，重新連線後呼叫 `/locations/friends/latest` 作權威 snapshot。
- 不允許 WS 任意查歷史。

## 斷線狀態

- 0–120 秒 fresh、120 秒–15 分鐘 delayed、> 15 分鐘 offline。採 UTC 伺服器時計算，UI 顯示資料時間。
- 誤差/無法定位、手機省電、使用者暫停共享均應有不同可理解的 UI；無資料不可假裝在線。

## 效能與流量限制

- 每使用者可設定活動時回報間隔，MVP 預設約 30–60 秒或位置明顯變動才回報；不是秒級 SLA。
- 對 GPS 噪聲啟用 `minimum_distance` 與 accuracy 篩選；不可因 App 缺線而無限積累原始精確座標。
- API location ingest per-device 節流，更新不帶整張好友清單。

## Machine-readable schema

事件 Envelope、`location.updated`、`sharing.revoked` 和 `notification.created` 的格式以
`contracts/ws-events.schema.json` 驗證；未列出的擴充事件亦必須遵守 v1 envelope 並補 schema。


## v0.4 Location UI 協議擴充

`location.updated` 的 payload 與 REST `VisibleLocation` 使用相同 `motion_state`、`speed_kph`、`last_reported_at`、`current_place` 型別；`current_place` 省略或 null 表示非本人、未被授權、尚未可信判定或過期，Client 不得自行反推 Place 名稱。每筆 fan-out 必須先驗 `can_view_latest`，再驗 `can_view_place` 才決定能否附加 Place。撤銷 `can_view_place` 後 server 要通知接收者移除私人地點資料（既有 `sharing.revoked` 可包含非敏感 grant revision；重新拉 snapshot）；撤銷 latest 仍須清除整個位置 Marker。資料新鮮度降級由客戶端使用時間計算並定期更新 UI，不能等 WS 才變過期。
