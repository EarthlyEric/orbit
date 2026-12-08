# 02 — 系統架構與資料流

## 容器拓樸

```mermaid
flowchart TB
  A[Android Kotlin App] -->|HTTPS JSON / WSS| E[Cloudflare edge TLS]
  W[Browser Admin React TS] -->|HTTPS JSON| E
  E -->|outbound tunnel| T[cloudflared]
  T -->|HTTP, edge network| C[Caddy routes + headers]
  C --> G[Go API Chi]
  G --> P[(PostgreSQL PostGIS)]
  G --> R[(Redis)]
  G --> N[Required UnifiedPush Adapter]
  M[Android Google Maps SDK] -->|Map viewport and rendering requests| X[Google Maps Platform]
  G --> O[Metrics Logs]
```

Android Google Maps SDK 是明確揭露的第三方地圖資料流。SDK 僅在使用者確認地圖說明後建立，
不附加 Orbit 認證資料；marker 僅由已授權的 Orbit REST snapshot 提供。Google 地圖不負責好友、
分享或位置授權，這些判斷仍只由 Orbit Server 執行。Web client 可選用自架圖磚。

預設部署（ADR 0026）經 Cloudflare Tunnel 對外，主機不開放對內連接埠；`cloudflared` 只在 `edge`
network，無法直連 API/DB/Redis。另一種模式不經 Cloudflare，由 Caddy 直接在 80/443 終止 TLS，
此時圖中 Cloudflare edge 與 cloudflared 兩個節點不存在。

**單體模組化優先**：一個 Go service 啟動 HTTP、WebSocket 與背景清理 worker；部署需求上升時再拆 worker。Redis 僅作可重建快取、Pub/Sub、去重輔助，核心位置/授權真相在 PostgreSQL。

## Go 分層

```text
backend/
├── cmd/api/main.go
├── internal/
│   ├── config/
│   ├── domain/            # 乾淨的模型與權限語意
│   ├── auth/              # 密碼雜湊、sessions、MFA
│   ├── users/
│   ├── devices/
│   ├── friends/
│   ├── sharing/           # 重要：所有位置讀取均進入此政策閘
│   ├── locations/         # ingest、latest、history
│   ├── realtime/          # WebSocket hub + versioned events
│   ├── notifications/
│   ├── places/
│   ├── admin/
│   ├── storage/postgres/
│   ├── cache/redis/
│   └── transport/http/
├── migrations/
└── tests/integration/
```

- HTTP Handler：輸入校驗、認證、錯誤轉換。
- Service/Policy：業務與授權；共享與歷史政策置於單一可測政策層。
- Repository：PostgreSQL 交易、資料一致性。
- WebSocket：僅發送授權後的事件；重連須重新驗權。

## 端到端資料流

### 使用者上傳位置

1. Android 權限與使用者分享開關均允許後，取得座標、accuracy、client timestamp、battery（可選）。
2. App 透過 HTTPS POST `/api/v1/locations`，帶裝置 session、`client_event_id`（去重）。
3. Go 驗證設備屬於當前帳號、欄位範圍、速率限制、時間差；拒絕偽造設備歸屬。
4. 寫 `latest_locations`；若「歷史儲存」已同意，寫 `location_samples`；交易後發布可重建事件。
5. WS hub 查最新授權，再對有效訂閱者推送受控字段的 `location.updated`。
6. 接收者 UI 依位置時間展示「最新、延遲、過期」，不要假裝實時。

### 分享權限撤銷

1. 分享者透過 API 將 `sharing_grants.status=revoked`，增加 `revision`。
2. 同一交易提交變更與 outbox；寫 audit。
3. 清除該授權的 Redis 可見快取；對接收者推送 `sharing.revoked`（不含座標）。
4. REST 和 WS 在送出資料前重新查證有效 grant / revision；即使事件推送延遲，也不可繼續洩漏位置。
5. 客戶端收到撤銷後立即移除 Marker、缓存座標、行程快取；斷線重連用 snapshot 校正。

## 網路安全邊界

- 公網只暴露 443（可選 80 轉 HTTPS）；PostgreSQL/Redis 只在 Docker private network。
- Console 靜態檔可由 Caddy 提供；`/api` 與 `/health` 反向代理至 Go（WebSocket 位於 `/api/v1/ws`）。
- Web 管理介面與 Android 使用同一後端，但 API session 與管理 API 權限分離。
- 不使用位置上報對象廣播；按授權對象 fan-out。

## 擴充原則

使用 PostGIS `ST_DWithin` 查地理距離；索引必須搭配 `geography(Point,4326)`。大型資料集可採日期分區與保留任務。不要在 MVP 一開始引入 Kafka、Kubernetes 或多微服務。
