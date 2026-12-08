# 27 — Dependency license audit（2026-11-22）

## 結論

**有 copyleft／附條件授權依賴，但不等於整個 Orbit 必須改成 GPL。**
目前主程式 runtime 的依賴清單未發現 GPL／AGPL／LGPL／MPL／EPL；需注意的是
Redis Server、PostGIS／GEOS／容器 OS，以及開發／測試工具。

這是工程盤點，不是法律意見，也不是發行合規認證。盤點後使用者指定
**Orbit 自有內容採 GPL-3.0-only**，見根 `LICENSE` 與 ADR 0005；
以下第三方結果不因此改變，也不代表 Redis 授權分支或發行合規已解決。
本次未更換任何依賴、未替使用者選擇 Redis 的雙授權分支，亦未下載 SDK／system image。

## 需要注意的依賴

| 項目／實際版本 | 授權與傳播範圍 | 對 Orbit 的判讀 |
|---|---|---|
| Redis **Server 7.4.7**（`redis:7.4.7-alpine`） | **RSALv2 OR SSPLv1**。RSAL 有服務／用途限制；SSPL §13 在把 Redis 功能提供為服務等條件成立時，Service Source Code 範圍可能包含管理、UI、API、監控、備份、hosting 等 | **優先人工審查**；不能當成 BSD/MIT，也不能只看 `go-redis` 的 BSD 授權。一般應用透過私網使用 Redis 並不當然等於提供 Redis-as-a-service，但也不能以「不同 container」直接排除 SSPL／RSAL 條件 |
| PostGIS（`postgis/postgis:17-3.5`） | 已安裝 package copyright 的主體宣告 **GPL-2+**（GPL-2.0-or-later）；檔案／文件另有 GPL-3+、CC-BY-SA 等個別授權 | 目前 Go 使用 pgx 經 PostgreSQL wire protocol 存取，未把 PostGIS 程式碼或函式庫連入 Go binary；未發現因此要求 Orbit 主程式整體 GPL 的依據。若重新散布 DB image／修改 PostGIS，仍有該元件的 LICENSE、對應原始碼等義務 |
| GEOS（DB image 內 `libgeos-c1v5`） | **LGPL-2.1-or-later**，另含 zlib／Expat 部分 | 屬 DB side library，不是 Android／Go runtime linkage。散布／修改函式庫與相關組合時需保留授權，檢查 source／替換／relink 義務；不能宣稱所有動態連結都免責 |
| Alpine 基底／BusyBox 等（實際五個部署 image 中的 Alpine images） | `busybox`、`apk-tools`、`alpine-baselayout` 等 **GPL-2.0-only**；CA bundle **MPL-2.0 AND MIT**；部分工具／libraries 有 LGPL 或 `BSD OR GPL` 選擇 | 同 image 中的獨立工具通常是集合，不會單因同裝而把 Orbit binary 變成 GPL；**重發 Orbit image 時仍需處理內含元件的散布義務**。`OR` 不是要求兩個授權同時適用，`AND` 則不可當成任選 |
| Lightning CSS **1.33.0**（Vite 的 transitive dependency） | **MPL-2.0**，檔案級 weak copyleft；lockfile 共 12 筆（主 package + 11 個 optional 平台 binary） | 屬 build-time，不在 Console runtime npm 清單中。一般 CSS 轉換輸出不因使用工具自動成為 MPL；若重發工具本體／其修改，需處理 covered source 可取得性、LICENSE 和 notices。Console Dockerfile 最終只複製 `dist/`，不複製 Node build stage |
| JUnit **4.13.2**（Android unit／instrumentation transitive graph） | **EPL-1.0**，weak copyleft | 只在測試 classpath，未出現在 app debug／release runtime graph；不因跑測試把 Orbit App 變成 EPL。若發送測試 APK／修改 JUnit／打包測試工具，需另處理該元件義務 |

Redis 的 RSAL／SSPL 不是寬鬆授權；不能把 source-available 當作 OSI 開源或「沒有條件」。
本次不擅自更換 Redis：專案既定架構為 Redis，若要改用替代品需使用者決策與 ADR。

## 已檢查的直接與間接依賴

### Console／npm

- 依 `package-lock.json` 實際產出 `docs/license-audit/npm.json`。
- **153** 個第三方 lockfile entries（包含未必安裝的 optional 平台 package；排除 Orbit workspace link）。
- **7** 個非 dev entries，全是 MIT：React、React DOM、React Router、React Router DOM、scheduler、cookie、set-cookie-parser。
- 全 graph：MIT 123、MIT-0 2、Apache-2.0 5、BSD-2-Clause 2、BSD-3-Clause 3、
  MPL-2.0 12、BlueOak-1.0.0 1、CC0-1.0 1、ISC 3、0BSD 1。
- `npm explain lightningcss` 確認 Vite → Lightning CSS；已讀已安裝 package 的 MPL 原文。
- 限制：lockfile 的 license metadata 不是逐檔掃描；打包進工具自身的第三方程式碼還需看工具的 LICENSE／NOTICE。

### Go runtime

- 以 `go list -deps ./cmd/...` 取實際 server/migrate runtime 使用的 **11** 個第三方 modules，
  不是把 `go.sum` 的所有歷史版本都當 runtime。
- chi／pgx／pgpassfile／pgservicefile／puddle／xxhash／go-rendezvous 為 MIT；
  `go-redis` 為 BSD-2-Clause；`golang.org/x/crypto`、`sync`、`text` 為 BSD-3-Clause。
- `docs/license-audit/go-runtime.json` 保留版本、module root LICENSE 原文與 SHA-256。
- 11/11 都找到 root LICENSE；沒有宣稱已對所有 vendored／借用的逐檔程式碼完成法律掃描。
- `CGO_ENABLED=0` 的後端 Docker build 沒有連入 libpq／PostGIS／GEOS。
- `go list -m -json all` 也查看了 graph 中的 test/tool-related modules；
  **本次原文驗證與清單範圍為 runtime 11 個，不是全 Go module graph 清關**。

### Android

- 使用 **`--offline`**，只讀已解析的 dependency graph 與本地 Maven POM（包含父 POM 繼承）。
- 四個 classpath 共 **371** 個 configuration/module entries、**114** 個 unique module/version：
  - releaseRuntimeClasspath：93，宣告皆 Apache-2.0。
  - debugRuntimeClasspath：94，宣告皆 Apache-2.0。
  - debugAndroidTestRuntimeClasspath：88，含 Apache-2.0、JUnit EPL-1.0、Hamcrest BSD。
  - debugUnitTestRuntimeClasspath：96，含 Apache-2.0、JUnit EPL-1.0、Hamcrest BSD。
- 初次 6 筆缺 license：Guava ListenableFuture 與 Hamcrest；讀取已快取父 POM 後全部解析，
  **missing declarations = 0**。未將缺資料自動視為 Apache。
- `docs/license-audit/android.json` 保存每個 configuration、module/version、license URL、declaredBy 父座標。
- POM 宣告不等於 APK 逐檔 SBOM；AGP／Gradle／JDK／Android SDK、Google Play emulator image
  屬工具鏈，未對整套工具鏈的所有 transitive dependencies 做完整掃描。使用工具不等於把其 license 套到輸出；
  若重新散布工具鏈／emulator image，需另審其條款。

### 容器

- 讀取**既有** `orbit-m0-check` 五個 image 的 image ID／RepoDigest 與 Alpine package license，
  沒有 pull、沒有讀取環境密碼或 volume 資料。
- `docs/license-audit/containers.json` 記錄五個 image；PostGIS／GEOS 的判讀來自已安裝 Debian package copyright。
- **不是完整 Debian SBOM，也未掃描 Caddy／Redis binary 全部嵌入依賴**。Redis Server 是 image build 額外安裝，
  不會因 Alpine package inventory 沒列它就忽略，另以 7.4.7 官方 LICENSE 驗證。
- image tag 可變，清單中的 ID／RepoDigest 只描述本次已部署映像，不涵蓋所有 CPU／未來重建版本。

## 發行前尚未完成

1. 人工確認 Redis 部署／對外服務／散布模式適用哪個授權分支；不把 RSAL 選擇默認為法律已核准。
2. 準備並隨實際 APK、前端 bundle、Go binary、容器提供適用 LICENSE／copyright／NOTICE，
   包含 MIT／BSD／Apache 等寬鬆依賴。**「非 copyleft」不代表「不用附授權」。**
3. 若散布 GPL／LGPL／MPL／EPL 元件或其修改，準備該版本適用的對應 source、取得方式、
   修改聲明／relink 資料等；不能只貼一個上游首頁就宣稱履行所有義務。
4. 正式產物做逐檔 SBOM／NOTICE 和 source offer 審查；尤其完整 DB image、
   Caddy／Redis 的 bundled dependencies、建置工具鏈／素材／字型尚未全面涵蓋。
5. 使用者決定 Orbit 自身 LICENSE。選 MIT／Apache 等不會改寫第三方 copyleft，
   也不會消除 image 重散布的義務。

## 重現與實際結果

以下命令本次均 exit 0（只是盤點成功，**不是 license compliance PASS**）：

```powershell
node scripts/license-inventory-npm.mjs
npm explain lightningcss
.\scripts\license-inventory-go.ps1 -Go <existing-go.exe>
.\android\gradlew.bat -p android --offline -I ../scripts/license-inventory.init.gradle :app:orbitLicenseInventory
node scripts/license-inventory-containers.mjs
```

Go script 強制 GOPROXY=off；container script 需既有 WSL Ubuntu M0 測試容器，
不建立／下載任何 image。Android 最終輸出：`371 configuration/module entries; missing declarations: 0`。

## 主要原始資料

- [Redis 7.4.7 LICENSE（RSAL／SSPL 全文，特別是 §13）](https://github.com/redis/redis/blob/7.4.7/LICENSE.txt)
- 已安裝 `node_modules/lightningcss/LICENSE`（MPL-2.0）
- 已快取 `junit:junit:4.13.2` POM（EPL-1.0），Guava／Hamcrest 父 POM
- DB `/usr/share/doc/postgresql-17-postgis-3/copyright`、`/usr/share/doc/libgeos-c1v5/copyright`
- Alpine `/lib/apk/db/installed` 的 package license declarations
- Go module cache 的 LICENSE 原文與清單內 SHA-256
- [GNU FAQ：aggregate、linking 與 containers 不會單獨決定是否為衍生／組合作品](https://www.gnu.org/licenses/gpl-faq.html)
