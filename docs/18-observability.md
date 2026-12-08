# 18 — Observability：Metrics、Logs、Audit、Alerts

## 三條資料線必須分離

1. **Metrics**：聚合服務狀態，不含精確位置；供 Console Dashboard。
2. **Logs**：最小化診斷請求/例外，去識別化，不含座標/Token。
3. **Audit**：追溯高風險操作（帳號停權、授權開關、MFA、備份、設定更改），採資料最小化。

## 建議指標

| 名稱 | 種類 | Labels | 禁止的 Labels |
|---|---|---|---|
| `orbit_http_requests_total` | counter | route template, method, status | email/user_id/raw URL |
| `orbit_http_request_duration_seconds` | histogram | route template, method, status | token/座標 |
| `orbit_ws_connections_active` | gauge | none | user identity |
| `orbit_location_ingest_total` | counter | accepted/rejected | lat/lon/device id |
| `push_delivery_total` | counter | provider/result | recipient ID |
| `db_pool_connections` | gauge | pool/state | credentials |
| `orbit_retention_cleanup_total` | counter | fixed cleanup_job/result | private data |
| `revoked_access_denied_total` | counter | route | owner/viewer identity |

## Dashboard

至少要有：API 延遲與錯誤率、WS 連線數、近 5/15/60 分鐘上報量、PostgreSQL/Redis 健康、最近備份時間與狀態、推播失敗率。管理 UI 不顯示「特定人最後座標」。

## 日誌格式

```json
{
  "ts": "2026-11-20T07:00:00Z",
  "level": "info",
  "message": "location_ingest_accepted",
  "request_id": "req_example",
  "duration_ms": 32,
  "result": "accepted"
}
```

這裡刻意不包含任何 raw user id 或座標。審計事件需以有限欄位白名單儲存 actor/target，限制 RBAC 查詢，備份或匯出時額外審核。

## Alert 建議

- Readiness 連續失敗、5xx 比例超標、位置上報整體長時間歸零（考量夜間自然波動）、DB 磁碟空間不足、備份失敗/超時、推播 adapter 持續失敗、授權 403 異常激增。
- Alert 只發 system/service 信息，不把個別人座標、地點或歷史傳給第三方。

## 目前實作與部署邊界（OPS-02）

- Orbit Server exposes `GET /internal/metrics` on its private Docker network only. Caddy does
  not proxy this path and the Prometheus service has no published host port. Do not attach
  untrusted containers to the Compose `private` network.
- The Go exporter has a 512 request-series cap and accepts only sanitized chi route templates,
  allowlisted methods and HTTP status codes. It exports request count/duration, WebSocket
  connections, location ingest accepted/rejected counts, and fixed-label retention cleanup
  counts/last-success timestamps. It has no raw URL, query, user/device identity, coordinate,
  error, or credential labels.
- Request logs contain only route template, method, status and duration. They omit raw URI,
  query, headers, body, remote address and raw errors. Routine cleanup logs use fixed job/result
  fields and do not log database error text.
- Expired sessions are cleaned on startup and every 24 hours. Latest-location and idempotency
  metadata retain the existing 24-hour expiry; cleanup runs on startup and every 15 minutes,
  emitting the existing realtime invalidation outbox records.
- Optional Prometheus `v3.16.0` runs with `docker compose --profile observability up -d prometheus`.
  The configuration scrapes `api:8080/internal/metrics` and evaluates API scrape/5xx/readiness
  and retention-cleanup alerts. `make observability-test` runs Go privacy/metrics tests,
  `promtool check config`/`check rules`, and an isolated Compose runtime check requiring
  `up{job="orbit-api"} == 1` while asserting API/Prometheus have no published host ports.
- The profile has no Alertmanager or notification destination, so rules can evaluate but alerts
  are not delivered. Backup-freshness metrics are not integrated. Prometheus uses an in-memory
  API scrape source whose counters reset on API restart; Prometheus handles counter resets.
- The Console `/logs` remains a 500-entry in-process allowlisted feed and is not durable logging.
  Compose services use Docker's `local` log driver with a 10 MiB per-file limit and five files
  retained, including the one-shot backup job and in-container backup scheduler; `docker compose logs`
  provides bounded on-host access. This is not off-host or
  centrally protected stdout collection. Operators must separately configure that collection
  and alert delivery.
  OPS-02 remains in progress until deployment-level collection/delivery and restore/backup
  monitoring are operational and verified.

## 稽核範例事件

`auth.login_failed`、`auth.mfa_enabled`、`sharing.granted`、`sharing.revoked`、`device.revoked`、`admin.user_suspended`、`admin.settings_changed`、`backup.restore_started`。不可允許一般使用者直接覆寫 AuditEvent。
