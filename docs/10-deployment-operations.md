# 10 — Self-Hosted 部署、組態、備份與維運

## MVP 部署目標

在一台 Linux 主機使用 Docker Compose 執行：`cloudflared`（預設）、`caddy`、`api`（包含 worker）、`postgres/postgis`、`redis`、`console` 靜態網站服務。預設以 `infrastructure/compose.yaml` 加上 `infrastructure/compose.tunnel.yaml` 經 Cloudflare Tunnel 對外；只用 `compose.yaml` 時為 Caddy 直接 TLS 模式（ADR 0026）。Web MapLibre 的 style 與 tile endpoint 必須由部署者以 HTTPS 自架或信任的內部服務提供；本 repository 不捆綁圖資。**UnifiedPush 是唯一且必要的 push provider**，API 在缺少有效 provider secret 時 fail closed。正式域名需可用 TLS。

## 服務清單

| 服務 | 對外 | 依賴 | 說明 |
|---|---|---|---|
| cloudflared（預設） | 無對內埠；僅對外連 Cloudflare | Caddy | Tunnel 連線；只加入 `edge` network |
| Caddy | Tunnel 模式無 host port；直接 TLS 模式 80/443 | API、Console | 路由、安全標頭；直接 TLS 模式下自動憑證 |
| Go API | 僅內網 | PostgreSQL/Redis | REST、WS、jobs |
| PostgreSQL/PostGIS | 僅內網 | — | 持久化（具 data volume） |
| Redis | 僅內網 | — | Cache、Pub/Sub |
| Console | 透過 Caddy | API | React SPA 靜態頁 |
| Tile endpoint | 透過 Caddy（MAP-01 啟用地圖時必要） | 部署者自架 tile assets/style | 必須提供 OSM 或實際資料來源的授權與 attribution |

## 環境變數（Repository root `.env.example`）

唯一範本為 repository root 的 [`.env.example`](../.env.example)，包含目前 Go API、
Compose 所需變數與 secrets。一般 Server 設定保存於 PostgreSQL `server_settings`。Google Maps
Android key 不屬於 server `.env`；以 `MAPS_API_KEY` 環境變數/Gradle property 或
受限 GitHub Actions secret `GOOGLE_MAPS_ANDROID_API_KEY` 注入。請複製後以 secret manager
或受限權限 `.env` 提供 server 實值；
範例值不是生產密碼。UnifiedPush 是唯一且必要的推送 provider；`server_settings` 需保存
HTTPS/mailto subscriber 與 public key，只有 VAPID private key 由 secret-managed env 提供；三者皆為
Server 啟動必要設定，private key 不得進 repo、API、
一般 log 或 Android binary。正式環境不得暴露 DB port，需自行配置
PostgreSQL 強密碼、TLS 網域與獨立安全金鑰。

## 初次啟動

1. 設定 `.env`、DNS A/AAAA、TLS 域名、DB 密碼與備份位置。一般 Server 設定在
   migration 後寫入 PostgreSQL `server_settings`，不是逐項放在環境變數。
   要在 Android 顯示 Google 地圖，需有啟用 billing 的 Google Cloud project、受限 Android
    key（package `dev.destinysoul.orbit` + signing SHA-1 + Maps SDK for Android API），再以
   `MAPS_API_KEY` 注入 build。不要設定 Map ID；無 key 時 App 顯示 no-map state，REST
   位置資料卡仍可用。SDK mobile Maps SKU 目前無限量 no-cost 但仍受服務條款/配額限制，
   且需 billing project；發版前重新確認官方價格與條款。
2. `docker compose config` 檢查解析；`docker compose up -d`。
3. 在 migration job 中完成 PostgreSQL PostGIS extension 和 schema migration（需獨立角色權限策略）。
4. 初始化 `server_settings` 的 Console origin、registration mode、Map style、
   history/geofence policy 與 UnifiedPush subscriber/public key；缺少或不合法的
   Server 設定會 fail-closed。
   例如可在 migration container 以 operator-controlled SQL 初始化：
   `UPDATE server_settings SET console_origin='https://console.example.invalid',
   unifiedpush_subscriber='mailto:push@example.invalid',
   unifiedpush_vapid_public_key='<public-key>' WHERE singleton=true;`
5. 產生並設定獨立的 `ORBIT_MFA_ENCRYPTION_KEY`（例如 `openssl rand -base64 32`），不得與資料庫備份同存。
6. 若要使用 Console 首次安裝頁，另產生一次性的 `ORBIT_BOOTSTRAP_TOKEN`（同樣可用
   `openssl rand -base64 32`），從設定的 Console origin 開啟 `/setup`，輸入此 token、
   Owner 資料並完成 TOTP enrollment。API 只接受 exact Origin + token header，challenge
   與 `otpauth://` URI 短期存在記憶體且不自動登入；Owner 完成後立即從環境／secret store
   移除 bootstrap token。不得把密碼、TOTP secret、URI 放入 argv、環境變數、URL 或 logs。
   若不使用 Console flow，或需要復原，仍可在互動 TTY 執行
   `docker compose exec api orbitctl owner init`；沒有預設 Owner。
7. 新增 Admin 時，在互動 TTY 執行
   `docker compose exec api orbitctl admin provision`；Owner 輸入密碼/TOTP，target User
   驗證新 TOTP；升權、session 撤銷、MFA enrollment 為單一交易。既有 Admin 若缺少 MFA，
   使用 `docker compose exec api orbitctl admin mfa enroll`。兩個 command 均不得將密碼、
   TOTP 或 MFA URI 放入 argv/env/logs，且不建立 HTTP role route。
   Owner 忘記密碼時執行 `docker compose exec api orbitctl owner reset-password`；遺失驗證器時
   執行 `docker compose exec api orbitctl owner mfa reset`（需目前密碼，兩者皆遺失則先重設密碼）。
   兩者會登出 Owner 的所有 App／Console session 並寫 audit；沒有可從網路重設 Owner 的方式。
8. 確認 `/health/ready` 通過；Owner 初始化後缺少 MFA key、Console origin 或 UnifiedPush 設定時 API fail-closed。
9. RBAC-03/ADMIN-01 已在隔離 HTTPS 環境以 Chrome DevTools 驗收 User generic denial、
   Owner/Admin password+MFA、session cookie、logout/revocation 與 `/403`。正式部署仍須
   使用部署者自己的 HTTPS origin，確認 DB `server_settings`、TLS、Origin/CSRF 與 MFA
   設定後才可公開 Console；隔離 tunnel evidence 不代表正式環境已完成部署驗收。
10. 以兩個測試帳號驗證 sharing 授權與撤銷；檢查備份任務。

### Cloudflare public-origin smoke evidence

2026-11-27 使用已授權且已登入的 Cloudflare tunnel，對
`https://orbit.destinysoul.xyz` 執行合成資料 live smoke test：公開 discovery、
health、Console、User login、Owner/Admin password + MFA、RBAC、realtime ticket、
WebSocket `session.ready` 均成功。使用 primary synthetic device 的位置 ingest 回
`202 Accepted`；viewer 在 grant 開啟時讀到 1 筆 latest，撤銷 grant 回 `204` 後立即
讀到 0 筆。測試未輸出 credentials、tokens 或精確座標。

這是 public tunnel/origin 與應用授權路徑的證據，不等於正式備份異地複寫、key custody、
restore drill、實體裝置或外部 push provider 已驗收；OPS-01 仍未完成。

Owner 初始化後，migration 003 的 `migrate down` 會刻意拒絕移除最後一位
Owner 的 MFA credential 與保護約束；不得以刪除 migration state 或直接修改資料庫
繞過。復原時需一起保留／還原資料庫與獨立的 `ORBIT_MFA_ENCRYPTION_KEY`。

## 備份策略

- PostgreSQL dumps run in the `backup-job` / `backup-scheduler` Compose services from the
  `infrastructure/backup/Dockerfile`. The daily 02:15 UTC cron runs inside the scheduler container;
  the host has a systemd boot service only to start/stop that container, not a daily backup timer.
  The backup containers have no Docker socket, no published ports, a read-only root filesystem,
  dropped Linux capabilities, and only the external backup directory bind-mounted writable.
- Set `/etc/orbit/orbit.env` (mode `0400` or `0600`, root-owned) with the Compose values and:
  `ORBIT_BACKUP_DIR` as an absolute child path under `/mnt/orbit-backups`,
  `ORBIT_BACKUP_MOUNT_POINT=/mnt/orbit-backups`, the public
  `ORBIT_BACKUP_AGE_RECIPIENT`, `ORBIT_BACKUP_AGE_IDENTITY_FILE` pointing outside the repository
  and backup filesystem, and `ORBIT_BACKUP_RETENTION_DAYS` from 1–365 (default 30). The backup
  container receives only the database connection and public age recipient; it does not receive
  the MFA encryption key or private age identity. Never reuse `ORBIT_MFA_ENCRYPTION_KEY` as the
  age key.
- Mount a dedicated external filesystem at `/mnt/orbit-backups` before installation. Both the host
  launcher and container verify a volume marker; the host checks the mount before creating the
  destination directory, preventing silent writes to the root filesystem when the mount is absent.
  The mounted disk is not an off-site copy; configure and verify independent off-site replication.
- Install `/etc/orbit/backup.env` from `infrastructure/systemd/orbit-backup.env.example`, set
  `ORBIT_ENV_FILE=/etc/orbit/orbit.env`, `ORBIT_INSTALL_ROOT` to this release directory, and
  `ORBIT_BACKUP_MOUNT_POINT=/mnt/orbit-backups`; make it root-owned mode `0600`. Run the single
  entry point `sudo make backup-install` from the same release directory. It validates the mount,
  config and root-only key files; installs/starts the Compose scheduler boot service; creates an
  initial encrypted backup; runs the isolated restore drill; and enables the monthly restore timer
  only after both checks succeed. The systemd sandbox keeps the release tree read-only and the
  backup filesystem writable only where needed. Each systemd unit directs Docker's client config to
  a private transient `RuntimeDirectory` under `/run`; this avoids writing under the protected root
  home and does not inherit root's Docker registry credentials.
- `make backup-run` runs a one-shot Compose backup job. The job streams
  `pg_dump --format=custom --no-owner --no-acl` directly into age without a plaintext dump, then
  atomically writes `.dump.age` and a sidecar manifest with format, UTC timestamp, ciphertext size
  and SHA-256; age provides authenticated encryption and old archives/sidecars are rotated.
  `make backup-scheduler-stop` stops only the scheduler container.
- `make backup-restore BACKUP_ARCHIVE=/absolute/path/to/orbit-postgres-....dump.age` validates
  manifest/checksum/size and requires the invoking account to own both archive and identity. It
  launches the local backup utility image under that UID on `--network none` with read-only archive
  and identity mounts. It streams decrypted bytes directly into `pg_restore` on the separate
  internal restore network; no plaintext dump is written to host storage. The restore service writes
  its API test environment to a transient mode-0600 file in `/tmp`.
- The host keeps only the monthly day-1 04:00 UTC `orbit-restore-drill.timer` (persistent with
  jitter). The `orbit-restore-drill.service` selects the newest UTC archive and rejects missing,
  malformed, future or older-than-`ORBIT_BACKUP_RESTORE_MAX_AGE_DAYS` (default 35 days) manifests;
  it verifies ciphertext, restores on an isolated Docker network, checks schema/readiness, and
  confirms unauthenticated friend-location access is denied. Review the root-equivalent Docker
  socket boundary on the host. Retain successful `journalctl -u orbit-restore-drill.service`
  output as monthly evidence. The restore-only age utility container receives the private identity
  read-only and has no network; never put private key material in a unit, command line, repository
  or archive. Keep identity mode `0400`/`0600`, root-owned, and preserve old identities until all
  encrypted archives expire or are independently re-encrypted and tested.
- `make backup-test` uses generated synthetic age/MFA keys and data, runs a containerized encrypted
  backup and isolated restore, then removes its Compose project, volumes, network, and temporary
  files. It requires Docker and OpenSSL; key generation, encryption and decryption use age 1.2.1
  inside the utility image, so the host does not need an `age` package.
- 2026-11-25 hybrid container E2E evidence: encrypted archive 77,639 bytes;
  `restore_drill=PASS schema_version=10 api_readiness=200 unauthenticated_friend_locations=401`.
  This validates generated data only; it is not production scheduling, off-site storage, key custody,
  or a monthly production restore drill.
- Redis 不需備份私人資料；重新啟動後 Cache 可重建，WS 會重連。
- M3 `/admin/backups` reports only server-visible configured backup status. It remains
  `not_configured` when no server-visible runner/manifest is integrated; host-side manual scripts
  do not change that API state. The response is not an external backup audit. OPS-01 remains
  incomplete until production scheduling, off-site/key custody, rotation, integrity, and a monthly
  production restore drill are operational and evidenced.

## Cloudflare Tunnel（預設對外方式）

- `compose.tunnel.yaml` 以 `ports: !reset []` 移除 Caddy host ports（需 Compose v2.24.4+），新增 digest-pinned
  `cloudflared`，以 `ORBIT_CLOUDFLARE_TUNNEL_TOKEN` 執行 remotely managed tunnel。Cloudflare Public Hostname
  指向 `http://caddy:80`；`ORBIT_SITE` 留空即為 `:80`。
- `cloudflared` 僅在 `edge` network、`cap_drop: [ALL]`、`no-new-privileges`；不得加入 `private` network。
  `scripts/test-tunnel-compose.sh`（CI、`make security-test`）靜態驗證上述條件與無 host-published port。
- TLS 於 Cloudflare 邊緣終止：Cloudflare 可見傳輸中的 credentials、token、realtime ticket 與座標。部署者須揭露，
  不能接受時改用直接 TLS 模式（`DEPLOY.md` 末節）。
- Zone 設定：Always Use HTTPS 開啟；Rocket Loader 與 Web Analytics 自動注入關閉（會違反 Console CSP）；
  Bot Fight Mode／JS challenge 會阻擋 Android API，須關閉或對 `/api/*`、`/.well-known/orbit` 設 WAF Skip。
  WebSocket control ping 25 秒，低於 Cloudflare 100 秒 idle timeout。
- 這些是部署者在 Cloudflare 的設定，repository 測試無法驗證；正式 tunnel 仍屬 OPS 驗收項目。

## TLS、瀏覽器安全與 CORS

- `infrastructure/Caddyfile` includes HSTS (`max-age=31536000`), a restrictive
  `Permissions-Policy`, CSP, `nosniff`, `no-referrer`, and frame denial. Set `ORBIT_SITE` to the
  operator-controlled HTTPS hostname for deployment; the default `http://localhost` is local-only.
  No official Orbit domain is assumed. HSTS intentionally omits `includeSubDomains` and `preload`.
- The API does not grant cross-origin CORS access; Console requests are same-origin and sensitive
  cookie actions also validate the exact HTTPS origin in `server_settings.console_origin`.
- `make security-test` runs the Caddy configuration/header policy check and the Go negative CORS
  test. These checks do not provision a public certificate or assert DNS/Internet reachability.

## 日誌與監控

- Orbit Server 的 request structured logs 輸出到 stdout，只記 route template、method、status、
  duration；不得將 raw URI/query、headers、body、remote address、credentials、coordinates 或原始
  dependency errors 加入 logs。部署者需自行配置受控的收集、保留與告警。
- Compose services use Docker's `local` log driver with `max-size=10m` and `max-file=5`,
  providing bounded on-host `docker compose logs` retention. This does not provide off-host
  collection, access controls beyond Docker host access, or alert delivery; operators must
  configure and verify those separately.
- Console `/logs` 只讀取 API process 內最多 500 筆 allowlisted event-code feed；重啟清空，
  不包含 raw message 或任意 attributes。它不是 durable logging、監控、告警或稽核儲存。
- `make observability-test` 驗證 Go metrics/log privacy tests、Prometheus config/rules，並以隔離
  Compose runtime 確認 `up{job="orbit-api"} == 1` 且 API/Prometheus 沒有 host-published ports。
  Orbit Server 在 startup 清理 expired sessions，之後每日清理；24 小時 latest-location/idempotency data
  在 startup 及每 15 分鐘清理，並記錄固定 job/result counters。
- 2026-11-25 disposable `infrastructure/compose.test.yaml` backend suite passed after adding
  privacy-safe request metrics/logs and retention scheduling (PostGIS 46.229s, HTTP 17.640s,
  tests container exit 0). This is automated integration evidence, not production monitoring
  or alert-delivery acceptance.
- Optional Prometheus v3.16.0 可用 `docker compose --profile observability up -d prometheus`
  啟動。它僅加入 Compose private network，沒有 host-published port，scrape
  `http://api:8080/internal/metrics`；Caddy 不代理此路徑。Metrics 限制在 512 request series，
  labels 僅 route template/method/status 或固定 job/result，沒有 user/device/location labels。
- `bash scripts/test-prometheus-runtime.sh` 使用 throwaway secrets/DB 與 isolated Compose project，
  並經 private network 查詢 Prometheus API；實際確認 Orbit API target `up=1` 且 API/Prometheus
  沒有 host port mapping。這不是 production alert-delivery 或 deployment log-collection acceptance。
- Alert rules 評估 API scrape failure、5xx、readiness 與 retention cleanup failure/staleness；
  沒有 Alertmanager/delivery destination，也沒有 backup-freshness metric。此處只驗證 rule evaluation，
  不宣稱通知送達或完整 production monitoring。
- OPS-02 的安全基礎與自動化設定已有測試，但部署端 stdout collection、告警 delivery、production
  scrape/alert operation 仍需部署者設定與驗收；不得以 `/logs` feed 取代 durable logging。

## 升級策略

- 應採容器固定版號/sha digest，不用 `latest` 在正式環境長期漂移。
- 先備份、執行 schema 相容 migrations，部署 API，再更新 Console 與 Android。
- OpenAPI/WS 版本化，至少維持一個既有 App 版本可連；若需強制升級，先給清楚提示。
- Rollback 必須說明 DB 向前遷移與程式相容性；不允許破壞已保存 user consent。

## Android 地圖與地址服務

- Android 使用 Google Maps SDK，不使用 Map ID/cloud styling/Street View；金鑰限制於 package、
  signing SHA-1 與 Maps SDK for Android。API key 會嵌入 APK，不能視為祕密，必須以 Google Cloud
  application/API restrictions、quota 與 billing alert 管理。
- Google Maps SDK 的 map/camera 請求屬第三方資料流；Android 必須先顯示資料流說明並取得使用者明確確認，才建立 MapView。絕不附帶
  Orbit auth token；後端與授權仍完全由自架 Orbit API/PostgreSQL/Redis 負責。缺少 key 時顯示 no-map。
- M2 不呼叫 Google Geocoding API，也不對好友座標反查地址。未來只有明確地址操作才使用 Android
  系統 `Geocoder`；其 provider 可能使用網路且結果可能不存在。Geocoding API 是獨立付費 SKU，
  不包含在 Maps SDK mobile 免費額度內。
- `server_settings.map_style_url` 是 Web Console MapLibre 預覽與 discovery 使用的非密鑰設定；必須是
  credential-free HTTPS、不得含 query/userinfo。Console 只顯示合成的 `[0,0]` style 預覽，不讀取
  使用者/好友座標或私人 Place。style.json 與 tile source 必須自行提供正確授權與 attribution；
  沒有部署 tile assets 時，頁面明確顯示 no-style/error，不切換到未授權第三方 fallback。
  Android 使用 Google Maps，不讀取這個欄位，也不依賴自架 style 才能顯示。不得把缺少
  `MAPS_API_KEY` 誤報為「沒有位置」。

## 故障處理

- DB 不可用：API readiness=false，停止入庫；Android 有界重試並表明位置未同步。
- Redis 不可用：WS 降級或臨時不可用；REST 依資料庫權威恢復，禁止略過授權。
- 推播故障：可觀測佇列與重試，但不宣稱送達；SOS 提供送出/伺服器接收/推播提交分離狀態。
- 地圖故障：提供定位資料卡片與清楚錯誤訊息，不能把 blank map 誤作無好友。
