# 06 — Android App 規格（Kotlin / Compose MD3）

## 模組與分工

```text
android/
├── app/
├── core/designsystem/
├── core/network/
├── core/database/                 # Room: 使用者授權資料最小化離線 cache
├── core/location/                 # Platform location + Foreground Service
├── core/auth/
├── feature/onboarding/
├── feature/map/
├── feature/friends/
├── feature/sharing/
├── feature/profile/
├── feature/history/                # M4
├── feature/places/                 # M5
└── feature/sos/                    # M5
```

## Android launcher 圖示

- 原始設計與唯一來源為使用者提供的 `design/orbit.png`；Android Manifest 以 `@mipmap/ic_launcher`
  和 `@mipmap/ic_launcher_round` 設定 launcher icon，不修改或覆寫原始設計檔。
- Android 8.0 以上使用 adaptive icon：背景沿用 Mocha `base`（`#1e1e2e`），前景由原圖等比例縮放至
  launcher safe zone；舊版 launcher 使用 mdpi 至 xxxhdpi 的 PNG 尺寸資產。
- 此圖示選用僅代表 Orbit Android App 的產品識別素材，不宣稱商標註冊、所有權或其他行銷用途的 Logo 已定案。

**建議**：Single Activity + Navigation Compose + Hilt（或保持一致的 DI 實作）+ Kotlin Coroutines / Flow + Retrofit/OkHttp（或類似穩定堆疊）+ DataStore + Room。資料流 `UI → ViewModel → UseCase → Repository → API`；`StateFlow<UiState>` 管理 loading/empty/error/ready。

## v0.4 AUTH-02 implementation boundary

- AUTH-02 已提供登入／登出／expired-session UI、repository 與 Android Keystore
  AES-GCM encrypted token store；token scope 包含 `instance_id`、canonical base URL、
  authenticated user ID 與 install/device partition。密碼只在登入流程記憶體中處理。
- `HttpAuthRemote` 僅使用 HTTPS，保留 discovery 回傳的 deployment path prefix，
  不跟隨 redirect，限制 connect/read timeout，要求 `Cache-Control: no-store`；
  `/me` 提供 authenticated user ID、role 與 optional capabilities UI hints。capabilities
  缺席時視為空；它們不能作為任何授權依據。Android instrumentation 用 recording connection
  驗證 JSON/Bearer/no-store/401/429/redirect/logout wire contract，並在合成 HTTPS
  context 下測 UI flow。
- 目前沒有內建或 mock server。使用者尚未選取且成功測試 profile 時，`MainActivity` 不傳入
  server context，所以登入欄位保持隱藏。尚未執行實際 Android 裝置至 Orbit Server 的 live
  HTTPS E2E。

## v0.4 SERVER-01 implementation boundary

- Android 以 Preferences DataStore 保存本機 profile（profile UUID、顯示名稱、canonical
  HTTPS base URL、nullable verified Instance/API version、使用者選擇的 default、last-connected）；
  不保存帳密或 token。首次使用沒有內建遠端 server；本機 default profile 不是免驗證登入。
- selector 支援新增、編輯、刪除、設為 default、離線保存與測試連線。離線保存不會綁定
  Instance；每次 process 啟動後仍需成功 discovery 才能建立登入 context。
- discovery 保留 reverse-proxy path prefix，嚴格解析 HTTPS URL 和 Orbit 六欄位、
  API v1/path/auth compatibility、`Cache-Control: no-store`，禁用 redirect，8 秒可取消 deadline，
  16 KiB response cap；TLS 驗證失敗不提供略過選項。
- 若已綁定的 URL 回報不同 Instance，舊 profile 保持但在本 process 立即不能登入；UI 同時顯示
  舊／新 UUID，只有當次成功 discovery 的明確確認可新增另一 profile。不同 profile 不沿用舊 scope。
- 2026-11-26 onboarding polish：首次進入先顯示 Orbit mark、安全說明、空狀態與
  「新增第一個伺服器」主行動，不再自動開啟管理 sheet；「管理伺服器」才進入新增、測試、
  切換、default、編輯與刪除流程。API37 focused `ServerProfilesPageTest` 8/8 與完整
  `:app:connectedDebugAndroidTest -Pandroid.testInstrumentationRunnerArguments.googleMapsTiles=true`
  87/87 通過。
- SERVER-01 不包含 SERVER-02 的 session／WebSocket／GPS queue／cache 切換清理，也不包含登入
  或位置 live E2E。CS-02 手動實測限於公開 discovery：system-trusted HTTPS profile 在 API37 AVD
  成功；未提供帳號或座標。自動化仍使用 Compose/DataStore tests 與 recording connections。

### SERVER-01 手動 CS-02 acceptance（2026-11-23 已通過）

需有一個 API 37 AVD 可連線的 Orbit Server base URL，憑證鏈受 Android system trust store
信任，公開 discovery 回傳相容 Orbit instance。只需公開 discovery；不提供帳號、座標或其他個資。

1. API37 AVD 新增短期受信任 HTTPS profile（含 `/orbit` path prefix）並執行「測試連線」；
   App 顯示 Orbit Server 身分與 API 相容。選用後 login page 顯示該 server context；未輸入帳密。
2. 對未受信任 self-signed TLS profile 測試；App 顯示憑證驗證失敗且登入停用。
3. 對回傳跨 origin HTTPS 302 的 profile 測試；App 顯示 redirect 已拒絕且登入停用。
4. 輸入 `http://` profile；Base URL 欄位保留明文 scheme，儲存顯示 HTTPS URL 驗證錯誤且不保存 profile。
5. 清除臨時 Compose/tunnel 後，endpoint 回 HTTP 530；專用 project containers/networks 均已移除。

endpoint 是 registration disabled 的 synthetic test server，僅透過使用者授權的 Cloudflare Quick
Tunnel 暫時公開 discovery；測試後已停止。synthetic/recording connection instrumentation
不代替以上 live CS-02 結果；SERVER-01 已通過，但不表示 SERVER-02 switch cleanup 完成。

## v0.4 SERVER-02 M1 acceptance boundary (PASS within ADR 0010 scope)

- 已實作跨已驗證不同 `instance_id` profile 的明確切換確認，顯示兩側名稱與 Instance ID；
  取消不切換，確認才進入新 profile 登入流程。相同 Instance 不額外阻擋。
- 離開登入頁或切換時，取消舊 server scope 的認證 coroutine 與 HTTP connection，清除該頁
  記憶體中的帳密/session/notice；generation guard 阻止過期 HTTP/auth 結果在切換後寫入 token。
  cancellation 以完整 Instance/base URL context 隔離，不會取消其他 server 的 HTTP 請求。
- 確認切換到不同 Instance 時，先清除目標 Instance+base URL 的本機 active session，再顯示
  SignedOut 登入表單；若 Keystore 清除失敗則顯示 SecureStorageUnavailable，不恢復舊 session。
  Keystore token scope 包含 Instance/base URL/user/device；A token 不會傳到 B。返回舊 profile
  仍只會 restore 舊 Instance 自己的 scope；同一 Instance 的 profile 切換不強迫重新登入。
- 目前 Android 尚無 WebSocket、GPS 上傳佇列、Realm/Room 位置 cache 或 Marker；不宣稱本切片清除此類
  尚不存在的資源，也不新增 M2 功能。依 ADR 0010，M1 SERVER-02 僅驗收現存 auth/session/UI scope；
  CS-04 仍未通過、未豁免，queue/一般 Marker 在 M2、Place icon/cache 在 M5 引入時須完成自動化及手動驗收。
- 2026-11-23 手動驗收使用 API37 AVD 與使用者授權的隔離 synthetic-account stack：
  CS-01 A/B discovery、相同合成帳號登入、雙向 Instance 確認與 fresh login 通過；
  CS-05 同一 `/a` URL 切換 upstream 後偵測新 Instance UUID、建立獨立 profile 且要求重新登入通過；
  CS-06 無網路時 profile 可保存但標示未測試且登入按鈕 disabled。Registration 在公開 tunnel 前已關閉，
  公開 registration route 回 404；測試結束後 tunnel、Compose volumes、暫存 secrets/config 均已移除。
- Android 完整命令 `assembleDebug lintDebug testDebugUnitTest connectedDebugAndroidTest`
  BUILD SUCCESSFUL，API37 27/27、JVM 24/24；詳細錯誤/復跑與手動證據見 `docs/goal-progress.md`。

## v0.4 SERVER-03 API compatibility guard (PASS)

- `api_versions` 不包含 App 支援版本時，discovery 回報 `UNSUPPORTED_API_VERSION`；
  selector 顯示「伺服器不支援此 App 的 API 版本。」並保持登入停用。
- API37 AVD instrumentation `unsupportedApiVersionIsVisibleAndNeverEnablesLogin` 驗證錯誤文字、
  disabled login、未呼叫 callback、`authContext == null`。完整 Android suite API37 28/28、
  JVM 24/24。
- 真實 API37 App 以隔離靜態 HTTPS discovery `api_versions=[99]` 執行 CS-03；只暴露 discovery，
  無 auth/registration/location routes。profile 測試後刪除；短期 tunnel/project/temp config 已清理。
- Path-prefix login、TLS、redirect、HTTP 與 offline profile 的 live evidence 見 SERVER-01/02。

## 畫面規格

| 畫面 | 元件 | 必須狀態 | 階段 |
|---|---|---|---|
| Onboarding | Server 設定、TLS/discovery 測試、權限說明、登入入口；無已驗證 Server 時 setup sheet 不可略過 | 未設定/未驗證/未登入/尚未授權/被拒絕 | M1 |
| Login/Register | MD3 TextField、Button、Snackbar | 驗證錯誤/網路失敗 | M1 |
| Map/Home | Google Maps SDK（未設定 API key 時 no-map）、授權 Marker、選中人物卡、橫向好友卡與功能快捷列 | 無好友/無共享/失聯/定位延遲/速度未知/Place 未授權或 stale | M2/M5 |
| Friends | 已知帳號 UUID 邀請、接受/拒絕、封鎖、權限狀態 | pending/accepted/blocked/empty/error/offline | M1 |
| Sharing Settings | 每位好友分開管理最新位置、Place overlay 與 geofence 權限；所有可選細項預設關閉 | off/on/pending/error | M1/M2/M5 |
| Device/Profile | 裝置名稱、上線/電量、自主選擇主裝置 | battery not shared/unknown | M2 |
| Trip History | 明確 opt-in、1..Server cap 保留天數、日期篩選、旅程分頁、缺口感知路線回放、清除 | disabled/empty/loading/offline/error/denied | M4 |
| Places | Owner 私人地點 CRUD；好友自行選擇可訂閱地點、別名與到離通知 | empty/loading/error/denied/offline/consent off | M5 |
| Inbox/Quick Message | 站內通知、白名單互動訊息、明確確認 | empty/loading/error/offline/read | M5 |
| SOS | 明確確認、預選接收者、伺服器與讀取狀態 | fail/retry/no recipient/not configured | M5 |

## Map/Home 互動

- 登入／恢復 session 後預設進入 map-first Home；頂部為選單、可見位置數與 live/sync 狀態，接著顯示大尺寸 Google 地圖、定位回報／重新整理、選中人物摘要、橫向好友卡，以及 History／Places／Safety／Devices 快捷列。
- 選單頁不是第二個工具列：以目前帳號與 Server 卡片開頭，再以「位置與好友」「安全與管理」分組。返回選單後不應再次自動跳回地圖。
- Marker 用自有頭像或字母 Avatar；**不使用截圖中的真人照片、品牌圖示或第三方貼圖**。選取後顯示 `display_name`、最後回報、accuracy、motion/freshness、授權可見的電量；可信速度只在 `moving + fresh` 顯示。M5 Place icon/name 只在 fresh、可信且 `can_view_place` 通過時出現，位於狀態文字上方；撤銷或 stale 立即清除。
- 使用者位置與好友位置視覺上須不同；過期 Marker 需明顯顯示「上次更新」；距離依雙方允許的位置估算。
- Android 使用 Google Maps SDK 20.1.0，不設定 Map ID 或雲端樣式；API key 只從 `MAPS_API_KEY` 環境變數/Gradle property 注入，未設定時不建立 MapView，仍顯示授權位置卡片。設定 key 時，首次建立 MapView 前先顯示 Google 地圖資料流並要求使用者明確確認；未確認前不呼叫 SDK 建立地圖。不得提交 key；發布 key 必須限制 Android package、簽章 SHA-1 與 Maps SDK for Android，並設定 quota/billing alerts。Map/Home 不將 Orbit Bearer/refresh token、帳號 ID 或 Place metadata 傳給 Google。Marker 座標只取自目前已授權快照，再交給 SDK 在裝置上呈現。
- M2 不執行座標轉地址或對好友 reverse-geocode；M5 `current_place` 由 Server 依私人 Place、精度/hysteresis 與逐次授權判定。未來明確地址操作使用 Android 系統 `android.location.Geocoder`；結果可能因裝置/網路服務缺席而為空，且需另行揭露。

## 權限與背景定位

1. 每個 Instance/base URL/帳號首次請求 `ACCESS_COARSE_LOCATION` / `ACCESS_FINE_LOCATION` 前以中文說明用途；可選精確或模糊位置，位置同意亦依 Instance/user 隔離。
2. **背景定位不是登入或交友的前提**；使用者在設定中另外啟用，並依目標 Android API 版本採合規的授權流程。
3. 需要持續定位時使用合規的 `foregroundServiceType="location"` 與可見通知；前景約每 5 秒採樣，App 進入背景後改為約每 30 秒且本機移動至少 25m 才上傳，靜止最多每 5 分鐘回報一次。這些是 provider hints，Android 仍可能延遲 callback，不宣稱固定秒級背景定位。
4. 使用者暫停／撤銷同意、登出、切服或撤銷／更換 primary 裝置時立刻停止本機上傳並清除該 scope 的精確座標 queue；背景任務不得將舊位置偷偷補送。
5. 上傳採有界重試（exponential backoff + jitter）；離線佇列大小與保存時長受限制，撤銷後清空未送項。
6. Android 電源管理差異要有說明，不得在 UI 聲稱每幾秒保證更新；UnifiedPush 不承載位置座標。

## UI / 橫豎屏與無障礙

- `MaterialTheme(colorScheme = MochaColorScheme, typography=..., shapes=...)`；固定 Mocha，禁止 Dynamic Color 覆蓋。
- 適用小螢幕/字級放大；至少 48dp 觸控目標；IconButton 有 contentDescription；文字對比、TalkBack 可讀；動畫尊重減少動作偏好。
- Edge-to-edge 只由 Activity root 處理；所有 routes 套用 `safeDrawingPadding()`，不得讓標題、操作或表單延伸至 status/navigation bars 下方。
- 錯誤或權限拒絕提供可理解的操作與 Settings 深連結，不自動連續彈權限提示。
- History 只顯示本人資料；首次開啟須說明從同意後才保存位置、trip 由 samples 衍生、Admin 無法查看、清除/停用效果及備份到期限制，再由本人確認。Retention 只能選 1..Server 回傳上限，預設 30 天。
- 日期查詢最多 7 天且不超過 90 天 lookback；摘要分頁最多 50 筆、route page 最多 500 點。播放時遇 `gap_before` 切開線段，不插值；切換帳號/Instance、登出、離開頁面或授權拒絕時取消請求並清除記憶體 route。

## Android 測試

- Compose UI tests：按 Instance/user 隔離的同意開啟/撤銷、沒有好友、選中 Marker stale 狀態、速度只在 moving+fresh、Place fresh/authorized 與 stale/revoked 隱藏、GPS 關閉、離線與未設定 `MAPS_API_KEY` 的 no-map state。
- Unit tests：permission state machine、location batching、retry dedupe、freshness formatting。
- History JVM tests：route gaps split into separate segments; date filter rejects future, malformed, >7-day range and >90-day lookback. Compose instrumentation covers default-off/explicit-consent confirmation, trip/route gap notice and playback, clear confirmation, and denial clearing in-memory trip/route state. 2026-11-25 `HistoryPageTest` passed 3/3 on each of API37 `emulator-5556` and `emulator-5560`; this is synthetic repository UI testing, not a live-server or physical-device acceptance.
- Android instrumentation：至少 Android 13/14/15 或專案支援版本的真機/模擬器組合，包含省電情境。History-specific live-server and physical-device acceptance steps remain available in `docs/20-test-cases.md` and were not run for M4.


## v0.4 新增：Server 切換與 App 管理區（M1–M3）

- `feature/server-selection`：登入前 Server chooser + 新增 HTTPS URL + Test Connection + Instance ID 確認 + 最近紀錄；要求跟 `docs/24-custom-servers.md` 一致。
- Android debug variant 使用 `debug-overrides` 信任裝置明確安裝的 user CA，僅供 localhost/self-hosted 測試；
  release variant 不載入此設定，仍只信任 system CAs。
- `feature/admin`：僅 `owner/admin` 可見「管理功能」，點擊需同一帳密 + MFA 重新驗證，server 發短效（≤5 分鐘）且僅存記憶體的 elevation；每 5 秒重新向 server 驗權。到期、App 進入背景、離開管理頁、換服、登出、降級立即鎖定。使用相同的 Go 行動級 Policy，不接受本機角色旗標作為授權。
- Android 管理資料目前接入 `/admin/overview`、`/admin/users`、`/admin/devices`、`/admin/services` 與 `/admin/audit-events`，分別要求 `admin.overview.read`、`admin.users.status`、`admin.devices.read`、`admin.services.read`、`admin.audit.read`。Overview 僅呈現聚合計數與時間；Users 僅呈現一般 User 的顯示名稱/狀態/建立時間，不提供狀態 mutation；Devices 僅呈現匿名 pseudonym 與同意分享的電量等摘要；Services 只顯示 Orbit API/PostgreSQL/Redis 的 name/status/檢查時間；Audit 僅呈現嚴格白名單中的 ID、action、result、request ID 與時間，不呈現 `reason` 或 metadata。所有資料皆 elevation Bearer + no-store、strict DTO、逐頁 capability 檢查；切服/到期/降權/背景時取消請求並清空資料。不讀取私人座標、速度或 Place。
- Android JVM `AdminUsersReaderTest` 6/6、`AdminDevicesReaderTest` 6/6、`AdminAuditReaderTest` 6/6 通過；API37 instrumentation `AdminOverviewReaderTest` 2/2、`AdminServicesReaderTest` 4/4、`AdminAccessPageTest` 11/11 通過。2026-11-25 在隔離 `https://localhost:18443` AVD 上以 Admin password+TOTP step-up：Overview live snapshot 為 0/0/0；`/admin/services` 顯示 Orbit API、PostgreSQL、Redis 均「正常」；`/admin/audit-events` 顯示 2 筆事件，未顯示 reason、metadata 或位置資料。Users/Devices 尚待 live AVD 驗收。以上是 API37 AVD/live-local evidence，不代表實體裝置驗收；OPS-01/02 及 M3 完整驗收仍未完成。
- M2 已實作 Instance/base URL/user/server-device scoped AES-GCM GPS queue、Session/token scope 與 Map/Home state；切換、登出、撤銷同意或 primary device 立即停止上傳、取消請求並清 queue。切換後不得把原 Instance 的任何資料發往新 URL；M5 Google Maps SDK Place overlay 使用 fresh-only presentation，Places/Safety UI routes 已接入。API37 connected UI suite 87/87 PASS，含兩個 Compose in-flight `sharing.revoked`／`location.removed` race tests；另以明確 disclosure 同意及合成 marker 執行 Google Maps `OnMapLoaded` runtime test 1/1 PASS。Compose tests 使用 production event dispatcher 和 fake realtime connection，未宣稱 live WebSocket transport 或實體裝置驗收。
- M1 Friends 以使用者明確提供的 account UUID 發起邀請；目前沒有帳號目錄/搜尋端點。Friends 與 Sharing Settings 不顯示座標；`can_view_latest`、`can_view_place`、`can_receive_geofence`、歷史與電量 scope 分別控制且預設關閉。啟用 Place/geofence scope 時必須保留其他 grant 欄位；關閉最新位置即撤銷整份 grant。
- 依 ADR 0010，M2 GPS queue 與一般 Marker 隔離已有自動測試：queue/consent 依 Instance/base/user/device 隔離，切換時清除舊 scope；Map/Home marker 資料只來自目前 server 的授權 REST snapshot。Google Maps SDK screen 在未設定 key 時 fail closed 並保留位置卡片。API37 connected UI suite 87/87 PASS，包含兩個撤權事件競速 Compose tests；opt-in runtime test 在明確 disclosure 後收到 `GoogleMap.setOnMapLoadedCallback`，1/1 PASS；實體裝置仍待驗收。

## v0.4 新增：速度與地點 overlay

- Google Maps Marker Overlay 由上到下：M5 fresh + authorized 時顯示 PlaceIcon+Name，其下為 freshness/motion status，再下為位置標記；否則不顯示 Place。速度另以 Chip/Sheet 欄位呈現，只在 moving+fresh 且可信時顯示。Places/Inbox/SOS 頁與 routes 已實作；API37 suite 87/87 PASS，含 disclosure gate、sharing.revoked/location.removed in-flight snapshot race；synthetic Google Map `OnMapLoaded` 1/1 PASS。Compose race 使用 production event dispatcher/fake realtime connection，不宣稱 live WS transport 或實體裝置驗收。
- 移動 + fresh：「移動中 · 12.4 km/h」；靜止 + fresh：「靜止中 · 最後回報 45 秒前」；delayed/offline：「最後回報 X 前」，不得顯示「現在」。
- `speed_kph=null` 顯示 `速度未知` 或省略，不把 unknown 渲染為 0；`current_place=null` 不展示地點標籤。
- MD3 Mocha 標記、字體、TalkBack label、長地點名稱截斷與焦點閱讀順序見 `docs/26-location-state-place-overlay.md`。
