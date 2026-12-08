# 11 — 品質目標、驗收條件、Definition of Done

## 非功能目標（MVP 的初始 SLO 目標，測試時須記錄環境）

| 指標 | 驗收目標 | 備註 |
|---|---|---|
| API availability | 99.5%（自架者自行設定） | 不是提供方 SLA 保證 |
| GET latest p95 | < 300ms | 本地/單區域合成負載、排除行動網路 |
| location ingest p95 | < 500ms | 同上，PostgreSQL 正常 |
| 位置更新可見性 | 網路正常、有效授權時通常於數秒內可見 | 非強制背景秒級 GPS SLA |
| WS reconnect | 斷網恢復後自動重連與 REST snapshot | 要有 jitter、上限 |
| DB 備份 | 每日至少 1 次，保留策略可配置 | 須有還原演練證據 |
| Accessibility | Android TalkBack / Web WCAG 2.2 AA 目標 | 使用測試檢查對比與焦點 |
| Security | 無未授權精確位置洩漏、無高風險未修漏洞 | 權限測試為 release gate |

## M0 驗收

- `docker compose up -d` 可起 API、DB、Redis、Caddy/console；migration 可重複執行。
- `GET /health/live`、`GET /health/ready` 正確；Console 可顯示服務無資料狀態。
- Android 可編譯/安裝，登入 stub UI 不冒充完整功能。
- `design/mocha.tokens.json` 能產生 CSS/Kotlin tokens；CI 有 drift check。

## M1 驗收

- 一般使用者註冊/登入，refresh rotation 失敗重放會拒絕。
- A/B 互為好友時仍互不可見座標（未授權）。
- A 明確開給 B 的 share grant 可查到 scope/revision，C 無權。
- A 一鍵撤銷後，不存在任何 B 可以透過 API/WS 拿 A 新位置的路徑。
- 管理端 admin 未通過 MFA 不允許進入正式 Console。

## M2 驗收

- Android 前景定位可由真實權限流程上報，服務端 validates device ownership。
- 有效授權好友顯示地圖 Marker、時間、accuracy 和允許的電量。
- 網路離線與重新連線後 UI 會更新狀態；不會顯示過期位置為「現在」。
- 多裝置：只有 user 選定的主要裝置作為分享來源。
- 模擬 location spoof（以他人 device_id 提交）被拒絕。

## M3 驗收

- Console RBAC、帳號/裝置/監控/審計有真實 backend API。
- 管理員不能查詢精確座標；稽核資料不含 raw lat/lon。
- Backup restore 可在乾淨測試環境完成；HTTPS、CORS、CSP/secure cookies 正確。

## Release Gate

在沒有通過 `docs/20-test-cases.md` 中的 SEC-、AUTH-、SHARE-、WS- 負向測試前不得上線。不能因受限測試環境而標「已驗收」；需列未測項、風險與阻擋發行理由。

## 測試類型與 CI

- Go：`go test ./...`、`go vet ./...`、race test、PostGIS/Redis integration tests。
- Android：`./gradlew test`、`lint`、`connectedAndroidTest`（實機/模擬器可用時）。
- Console：`pnpm lint`、`pnpm typecheck`、`pnpm test`、`pnpm e2e`。
- 契約：OpenAPI schema lint、WebSocket event schema check、Token generator drift check。
- 安全：依賴弱點掃描、secret scanning、IDOR/CSRF 基本測試。


## v0.4 額外必過 Gate

- M0：`GET /.well-known/orbit` 契約、持久 `instance_id`、正確 path prefix，有測試與文件。
- M1：自選伺服器 TLS/錯誤身份隔離；Owner/Admin/User 三角色授權、相同帳密跨端登入但不同 session；User 不能使用管理功能，降權立即撤銷。
- M2：可靠速度與 `moving/stationary/unknown`、最後回報與 `fresh/delayed/offline` 的正負測試；過期不能出現「現在」；icon slot 的 null/unauthorized UI 通過。
- M3：Owner/Admin Console/App 管理權限矩陣、Owner 專屬角色變更/轉讓、MFA、審計測試通過。
- M5：有/無 `can_view_place` 的 Viewer、可信 GPS/hysteresis、撤銷後 REST/WS/UI cache 不含 Place。
