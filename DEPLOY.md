# 部署 Orbit Server

用 Docker Compose 在一台 Linux 主機上跑起 Orbit Server 和 Orbit Console，並透過 **Cloudflare Tunnel** 對外提供 HTTPS。

預設使用 Cloudflare Tunnel：主機只建立對外連線，不必開放任何對內連接埠，也不需要固定 IP。不想經過 Cloudflare 時，改用 [Caddy 直接申請憑證](#不使用-cloudflarecaddy-直接申請憑證)。

> **隱私取捨**：使用 Tunnel 時，HTTPS 在 Cloudflare 邊緣解密後才轉送到你的主機，因此 Cloudflare 能看到經過的請求內容，包括登入資料、token 和好友位置座標。如果你的使用者不接受這點，請使用直接申請憑證的方式。詳見 `docs/adr/0026-cloudflare-tunnel-default-deployment.md`。

## 需要準備

- 一台 Linux 主機，已安裝 Docker Engine 與 Docker Compose v2.24.4 以上，可以用 `sudo`。
- 一個由 Cloudflare 代管 DNS 的網域，例如 `orbit.example.com`（下文都用這個網域當範例）。
- 主機能連到 Cloudflare（對外 TCP/UDP 7844 與 443）。防火牆**不需要**開放 80 或 443。
- 主機上有 `openssl` 和 `git`。

## 1. 取得程式碼

```sh
git clone <你的 orbit repository URL> orbit
cd orbit
cp .env.example .env
chmod 600 .env
```

以下指令都在 repository 根目錄執行。

## 2. 產生密鑰並填寫 `.env`

```sh
# 資料庫密碼
openssl rand -base64 24

# MFA 加密金鑰（遺失後所有人的 MFA 都要重新綁定，請另外備份，不要和資料庫備份放一起）
openssl rand -base64 32

# 首次設定用的 Bootstrap Token（建立 Owner 後刪除）
openssl rand -base64 32

# UnifiedPush VAPID 金鑰對
openssl ecparam -name prime256v1 -genkey -noout -out vapid.pem
# 私鑰 → .env
openssl ec -in vapid.pem -outform DER 2>/dev/null | tail -c +8 | head -c 32 | base64 | tr '/+' '_-' | tr -d '=\n'; echo
# 公鑰 → 第 5 步寫進資料庫
openssl ec -in vapid.pem -pubout -outform DER 2>/dev/null | tail -c 65 | base64 | tr '/+' '_-' | tr -d '=\n'; echo
```

## 3. 建立 Cloudflare Tunnel

1. 在 Cloudflare Zero Trust 主控台的 **Networks → Tunnels** 建立 tunnel，類型選 **Cloudflared**。
2. 在安裝步驟頁面複製 token（`--token` 後面那一長串字），稍後填入 `.env`。不需要在主機上另外安裝 cloudflared，Compose 會自動啟動它。
3. 在 **Public Hostname** 新增一筆：
   - Hostname：`orbit.example.com`
   - Service：`HTTP`，URL 填 `caddy:80`
4. 在該網域的 Cloudflare 設定中確認以下項目，否則 Console 或 App 可能無法運作：
   - **SSL/TLS → Edge Certificates**：開啟 *Always Use HTTPS*。
   - **Speed → Optimization**：關閉 *Rocket Loader*。它會改寫 HTML，被 Console 的 CSP 擋下。
   - **Analytics → Web Analytics**：不要啟用自動注入，原因同上。
   - **Security**：*Bot Fight Mode* 和 JavaScript challenge 會擋下 Android App 的 API 請求。請關閉，或替 `/api/*`、`/.well-known/orbit` 加上 WAF Skip 規則。
   - **Network**：保持 *WebSockets* 開啟（預設即開啟）。

把結果填進 `.env`：

| 變數 | 填什麼 |
| --- | --- |
| `ORBIT_CLOUDFLARE_TUNNEL_TOKEN` | 上面複製的 tunnel token |
| `ORBIT_SITE` | 保持空白。Tunnel 模式下 Caddy 只在內部以 HTTP 提供服務 |
| `POSTGRES_PASSWORD` | 資料庫密碼 |
| `ORBIT_MFA_ENCRYPTION_KEY` | MFA 加密金鑰 |
| `ORBIT_BOOTSTRAP_TOKEN` | Bootstrap Token |
| `ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY` | VAPID 私鑰 |

其他變數保持預設即可。`DATABASE_URL` 與 `REDIS_URL` 只用於本機開發，Compose 會自己組連線字串。

完成後刪除 `vapid.pem`，或把它移到安全的位置保存。

## 4. 建置映像並建立資料表

```sh
alias orbit='docker compose --env-file .env -f infrastructure/compose.yaml -f infrastructure/compose.tunnel.yaml'

orbit build
orbit up -d db redis
orbit run --rm --entrypoint migrate api up
```

看到 `migration completed` 就表示成功了。

## 5. 寫入伺服器設定

非機密設定存放在資料庫的 `server_settings` 表，而不是 `.env`。把下面的網域、Email 和公鑰換成你自己的值：

```sh
orbit exec db psql -U orbit -d orbit -c "
UPDATE server_settings SET
  console_origin               = 'https://orbit.example.com',
  unifiedpush_subscriber       = 'mailto:admin@example.com',
  unifiedpush_vapid_public_key = '<第 2 步的 VAPID 公鑰>'
WHERE singleton = true;"
```

- `console_origin`：開啟 Console 的網址，必須是 `https://`，不能有路徑或結尾的 `/`。
- 想修改 `.env` 中的 `POSTGRES_USER` 或 `POSTGRES_DB`，`-U` 和 `-d` 也要跟著改。

可選設定（之後隨時可改，改完需要重新啟動 API）：

| 欄位 | 預設 | 說明 |
| --- | --- | --- |
| `map_style_url` | 空白 | 自架 MapLibre style 的 HTTPS 網址 |
| `history_retention_max_days` | `30` | 1–90 |
| `geofence_cooldown_seconds` | `300` | 30–3600 |

## 6. 啟動

```sh
orbit up -d
orbit ps
curl https://orbit.example.com/health/live
```

所有服務都顯示 `running` 或 `healthy`，Cloudflare 主控台的 tunnel 狀態為 *Healthy*，且 `curl` 回傳 `{"status":"ok"}`，就完成啟動了。

## 7. 建立 Owner

1. 開啟 `https://orbit.example.com/console/#/setup`。
2. 輸入 `.env` 中的 `ORBIT_BOOTSTRAP_TOKEN`，以及 Owner 的 Email、名稱和密碼。
3. 在驗證器 App 加入畫面上顯示的金鑰，輸入 6 位數代碼。
4. 完成後，把 `.env` 中的 `ORBIT_BOOTSTRAP_TOKEN=` 清空，再執行：

   ```sh
   orbit up -d api
   ```

5. 開啟 `https://orbit.example.com/console/`，用剛建立的帳號登入。

不想透過網頁設定時，也可以在終端機互動建立 Owner：`orbit exec api orbitctl owner init`。

## 8. 連接 Android App

第一次開啟 App 時，在「伺服器」頁面輸入 `https://orbit.example.com`。Owner 與 Admin 在 App 和 Console 都使用同一組帳號密碼登入。

註冊方式在 Console 的「邀請」頁面設定，修改後立即生效，不需要重新啟動：

- **私人邀請**（預設）：對方需要邀請 QR Code 或連結才能註冊。Owner 和 Admin 隨時可以建立邀請。一般使用者能否邀請，可選「白名單」（在「使用者」頁逐一開啟「可邀請」）或「所有使用者」。
- **開放註冊**：知道網址的人都能註冊。
- **停止註冊**：不接受新帳號。

只有 Owner 能切換這三種模式。對方用 Orbit App 掃描邀請 QR Code（或點開 `orbit://invite` 連結），確認伺服器後即可註冊。

> 伺服器升級到這個版本後，Android App 也要一起更新：舊版 App 不認得新的註冊模式欄位，會無法連線。

## 日常維運

| 要做的事 | 指令 |
| --- | --- |
| 查看日誌 | `orbit logs -f api` |
| 修改伺服器設定 | 依第 5 步執行 `UPDATE`，再執行 `orbit restart api` |
| 新增 Admin（對方需先在 App 註冊） | `orbit exec api orbitctl admin provision` |
| 為缺少 MFA 的 Admin 綁定 | `orbit exec api orbitctl admin mfa enroll` |
| Owner 忘記密碼 | `orbit exec api orbitctl owner reset-password` |
| Owner 遺失驗證器（需目前密碼） | `orbit exec api orbitctl owner mfa reset` |
| 更新版本 | `git pull`，然後 `orbit build` 和 `orbit up -d`（API 啟動時會自動 migrate） |
| 停止 | `orbit down`（資料保留在 volume 中；**不要**加 `-v`） |

## 備份

備份使用 age 加密，寫到一個獨立掛載的磁碟。

1. 掛載備份磁碟到 `/mnt/orbit-backups`。路徑必須是這個，還原程序只允許存取這裡。
2. 產生 age 金鑰。私鑰除了放在主機上，還要另外離線保存一份：

   ```sh
   sudo install -d -m 700 /etc/orbit/backup
   sudo age-keygen -o /etc/orbit/backup/identity.txt   # 會印出 age1... 公鑰
   ```

   把印出的公鑰填入 `.env` 的 `ORBIT_BACKUP_AGE_RECIPIENT`。
3. 建立排程使用的設定檔（必須屬於 root，權限 600）：

   ```sh
   sudo install -o root -g root -m 600 .env /etc/orbit/orbit.env
   sudo install -o root -g root -m 600 infrastructure/systemd/orbit-backup.env.example /etc/orbit/backup.env
   sudoedit /etc/orbit/backup.env   # 把 ORBIT_INSTALL_ROOT 改成這個 repository 的絕對路徑
   ```

   之後修改 `.env` 時，也要重新複製一次到 `/etc/orbit/orbit.env`。
4. 安裝每日備份排程，然後手動執行一次備份：

   ```sh
   sudo make backup-install
   sudo ORBIT_ENV_FILE=/etc/orbit/orbit.env make backup-run
   ```

5. 到 Console 的「備份」頁確認狀態是「正常」。

還原請執行 `make backup-restore BACKUP_ARCHIVE=<備份檔路徑>`。細節見 `docs/10-deployment-operations.md`。

## 常見問題

| 狀況 | 原因與處理 |
| --- | --- |
| `orbit ps` 顯示 api 不斷重啟 | 執行 `orbit logs api`。`UnifiedPush ... unavailable` 表示第 5 步沒填或公私鑰不成對；`MFA encryption key unavailable` 表示 `ORBIT_MFA_ENCRYPTION_KEY` 錯誤或被更換；`Console origin unavailable` 表示 Owner 已建立但 `console_origin` 是空的。 |
| 網址回應 Cloudflare 錯誤 1033 或 502 | 執行 `orbit logs cloudflared`。token 錯誤或空白時 cloudflared 會反覆重啟；Public Hostname 的 Service 必須是 `http://caddy:80`。 |
| 網址回應空白頁或 404 | Tunnel 模式下 `.env` 的 `ORBIT_SITE` 必須空白，或設為 `:80`。 |
| Console 畫面空白，瀏覽器顯示 CSP 錯誤 | 關閉 Rocket Loader 與 Web Analytics 自動注入（第 3 步）。 |
| App 連線時顯示伺服器回應格式錯誤 | Cloudflare 的 bot 驗證頁擋下了 API。依第 3 步關閉 Bot Fight Mode 或加上 WAF Skip 規則。 |
| 直接申請憑證模式下憑證申請失敗 | 確認 DNS 已指向主機、80/443 沒被其他程式占用，並且 `ORBIT_SITE` 沒有加 `https://`。 |
| `/console/#/setup` 直接跳到登入頁 | 已經有 Owner 了，或 `ORBIT_BOOTSTRAP_TOKEN` 是空的。 |
| 首次設定時顯示來源錯誤 | `console_origin` 必須和瀏覽器網址列的網址完全相同（含 `https://`、不含路徑）。 |
| `/health/ready` 回應 404 | 這是預期行為：readiness 只供容器內部檢查，對外請使用 `/health/live`。 |

## 不使用 Cloudflare：Caddy 直接申請憑證

如果不想讓 Cloudflare 解密流量，可以改由 Caddy 直接向 Let's Encrypt 申請憑證，TLS 只在你的主機上終止。

和 Tunnel 模式的差異：

1. 網域的 DNS A/AAAA 記錄直接指向主機。如果使用 Cloudflare DNS，請關閉代理（灰色雲朵）。
2. 防火牆開放 80、443（TCP）和 443（UDP）。
3. 跳過第 3 步。`.env` 中的 `ORBIT_SITE` 填網域本身，例如 `orbit.example.com`（不加 `https://`），`ORBIT_CLOUDFLARE_TUNNEL_TOKEN` 保持空白。
4. 指令別名不要加 tunnel 設定檔：

   ```sh
   alias orbit='docker compose --env-file .env -f infrastructure/compose.yaml'
   ```

其他步驟完全相同。之後要改成 Tunnel 模式，換回加上 `compose.tunnel.yaml` 的別名，把 `ORBIT_SITE` 清空，再執行 `orbit up -d --remove-orphans`。

## Nightly 建置（APK 與 GitHub Packages 映像）

`.github/workflows/nightly.yaml` 每天 18:17 UTC 建置一次（`main` 沒有新提交時跳過；可在 Actions 頁面手動執行並勾選 `force`）。產物：

- 已簽章 APK：Actions artifact `orbit-android-nightly`（保留 14 天）與 Release 頁的 `nightly` 預先發行版。
- 映像：`ghcr.io/<owner>/orbit-api`、`orbit-console`、`orbit-backup-job`，標籤 `nightly`、`nightly-YYYYMMDD`、`sha-xxxxxxx`（amd64／arm64）。

在 Repository → Settings → Secrets and variables → Actions 設定以下 Secrets，缺任何一個 nightly 都會直接失敗，不會發布未簽章 APK：

| Secret | 內容 |
| --- | --- |
| `ORBIT_ANDROID_KEYSTORE_BASE64` | 發布 keystore 的 base64（PowerShell：`[Convert]::ToBase64String([IO.File]::ReadAllBytes("release.jks"))`） |
| `ORBIT_ANDROID_KEYSTORE_PASSWORD` | keystore 密碼 |
| `ORBIT_ANDROID_KEY_ALIAS` | 金鑰別名 |
| `ORBIT_ANDROID_KEY_PASSWORD` | 金鑰密碼 |
| `GOOGLE_MAPS_ANDROID_API_KEY` | Google Maps Android API key（在 Google Cloud 限制為套件 `dev.destinysoul.orbit` + 發布憑證 SHA-1） |

本機要建置已簽章版本，同樣設定上面四個 `ORBIT_ANDROID_*` 環境變數（`ORBIT_ANDROID_KEYSTORE_FILE` 填 keystore 路徑）後執行 `android/gradlew -p android assembleRelease`。四個值必須全部設定或全部不設。詳見 ADR 0027。

使用 nightly 映像取代本機建置：在 `.env` 設定 `ORBIT_API_IMAGE=ghcr.io/<owner>/orbit-api:nightly`。映像若為私人套件，主機需先 `docker login ghcr.io`。
