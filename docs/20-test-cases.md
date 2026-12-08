# 20 — BDD / Acceptance Test Cases

> 編號前綴可直接用於測試名稱。所有位置資料使用 synthetic fixture；不能使用截圖中的真實地點或人名。

## AUTH

```gherkin
Scenario: AUTH-01 公開註冊永遠建立 User
  Given 測試 Instance 明確啟用註冊
  When 使用者提交有效 email、12 至 128 字元密碼和 display_name
  Then 帳號 role 必須是 user
  And 資料庫只保存 Argon2id password hash
  When 使用者另外提交 role=owner
  Then Server 應以 400 拒絕，不建立帳號

Scenario: AUTH-01 登入取得 opaque token pair
  Given 使用者 A 已註冊且帳號啟用
  When A 用正確憑據登入
  Then 應取得獨立的 256-bit access 與 refresh token
  And 資料庫只保存兩者的 SHA-256 hash
  And access token 有效不超過 15 分鐘

Scenario: AUTH-01 Refresh token rotation 與重用撤銷
  Given A 已成功 refresh 一次
  When 舊 refresh token 被再次提交
  Then Server 應拒絕、立即撤銷該 session 並記錄一筆最小化風險事件
  And 新 access token 應立即失效

Scenario: AUTH-01 登出立即撤銷目前 session
  Given A 持有有效 access token
  When A 使用 Bearer token 登出
  Then Server 回傳 204
  And 同一 access token 的後續請求應回傳 401

Scenario: SERVER-01 未測試的 HTTPS profile 可離線儲存但不可登入
  Given 使用者輸入 HTTPS server 名稱與含 reverse-proxy prefix 的 base URL
  When 尚未測試連線就儲存 profile
  Then DataStore 只保存 profile 設定，instance_id 與 api_version 保持 null
  And 登入操作保持停用

Scenario: SERVER-01 profile 可編輯、設為預設並刪除
  Given 使用者已保存一筆本機 server profile
  When 使用者修改名稱與 base URL 並保存
  Then 若 URL 改變，舊 Instance/API version/last-connected 不得沿用
  And 使用者可明確設為本機 default，或確認刪除該 profile

Scenario: SERVER-01 相容 discovery 保留部署 prefix
  Given base URL 為 https://orbit.example.invalid/orbit/team
  When App 透過 TLS 測試 Orbit discovery
  Then 只送出 GET /orbit/team/.well-known/orbit 且不跟隨 redirect
  And 要求及回應符合 no-store
  And 8 秒 deadline、16 KiB body 上限與六個 discovery 欄位均被強制
  And 只有 product=orbit、API v1、/api/v1、server_version 與 password auth 相容時才可登入

Scenario: SERVER-01 TLS 憑證驗證失敗時不可降級或登入
  Given HTTPS profile 的 discovery 發生 TLS trust failure
  When App 顯示連線測試結果
  Then 明確顯示憑證驗證失敗且不提供忽略憑證選項
  And 該 profile 的登入按鈕保持停用

Scenario: SERVER-01 cleartext HTTP scheme 保持原值並拒絕儲存
  Given 使用者在 HTTPS Base URL 欄位輸入 http://orbit.example.invalid/prefix
  When 使用者儲存 profile
  Then URI 鍵盤不得自動把 http:// 修正為 https://
  And App 顯示 HTTPS Base URL 驗證錯誤且 profile 不得保存

Scenario: SERVER-01 已驗證 URL 回報不同 Instance 需明確新增設定
  Given 一個 profile 已驗證 Instance A
  When 同一 canonical URL 現在回報 Instance B
  Then 舊 profile A 保持不變且不再允許登入
  And 使用者確認後才新增獨立的 Instance B profile
  And 不複製或重用 A 的 session/token scope

Scenario: SERVER-01 無可登入伺服器時強制完成設定
  Given App 沒有任何已通過 discovery 的 server profile
  When 使用者首次進入「自架伺服器」
  Then 應直接顯示 Server 名稱與 HTTPS Base URL 設定
  And 在至少一個 profile 通過 TLS/discovery 前不得關閉設定或進入登入
  When 使用者保存但測試失敗
  Then 仍可離線編輯/刪除 profile，但登入保持停用且設定不可略過
  When profile 通過 discovery
  Then 才可選擇該 Server 並進入登入／依 registration_mode 顯示註冊
  And HTTPS、no-credentials-before-test、TLS/redirect/discovery fail-closed 行為保持不變

Scenario: INVITE-03 orbit 邀請 payload 必須綁定 Instance
  Given 使用者掃描 `orbit://server?server=<HTTPS>&instance_id=<uuid>` 或
  `orbit://invite?server=<HTTPS>&instance_id=<uuid>&code=<opaque>`
  When App 解析邀請
   Then 公共 QR 只能接受 server、instance_id；私人 QR 只能接受 server、instance_id、code；兩者都拒絕 HTTP、userinfo、fragment、非 canonical UUID 與額外欄位
  And 必須先完成 HTTPS discovery 且 instance_id 完全相同
  And 邀請碼只能提交給該已驗證 Instance，不得寫入一般 log、telemetry 或長期 profile/cache

Scenario: INVITE-01 一次性邀請不可重放或跨 Instance
  Given Instance A 的有效一次性邀請碼
  When 第一位新 User 在 A 完成註冊
  Then user 建立與邀請消耗必須在同一交易提交，role 固定為 user
  When 同一碼重放、在 Instance B 使用、已撤銷或已過期
  Then 回應皆為相同泛化拒絕且不得建立第二個 User

Scenario: INVITE-02 邀請權限逐次驗證
  Given 一般 User 的 can_invite_users=false
  When 該 User 嘗試建立邀請
  Then Server 回傳泛化 forbidden 且不產生 code
  When Owner/Admin 明確授權後建立邀請，再撤銷權限
  Then 授權後第一次建立可成功，撤銷後的下一次建立立即失敗
   And audit 不得包含 code、link、email、密碼或 QR payload

Scenario: INVITE-04 註冊模式與邀請管理邊界
  Given Server registration_mode is invite_only, open, or disabled
  When a caller creates, lists, or revokes an invitation
  Then only an authenticated Owner/Admin with can_invite_users=true may create
  And list/revoke returns only the caller's metadata and never the stored hash or code
  When registration_mode is open
  Then registration does not require an invitation but still creates role=user
  When registration_mode is disabled
  Then registration is denied without disclosing whether an invitation exists
```

Evidence 2026-11-29: `orbit-compose-final-2.log` exited 0 and passed the
PostGIS-backed invitation lifecycle, replay, expiry, revoke, cross-Instance and
concurrent-consumption tests plus HTTP authorization tests. Console
`AdminInvitationsPage.test.tsx` and `AdminUsersPage.test.tsx` cover metadata-only
rendering, one-time code handling, capability gating and cookie CSRF. Android
QR parser and registration wiring are implemented, but a real Android-to-server
registration acceptance is not claimed; INVITE-03/04 remain IN_PROGRESS at the
end-to-end boundary.

## SHARE

```gherkin
Scenario: SHARE-01 好友不自動共享位置
  Given A 與 B 已接受好友關係
  And A 未開啟對 B 的分享
  When B 取得好友最新位置
  Then 回應不得包含 A 的座標

Scenario: SHARE-02 共享是單向
  Given A 對 B 開啟最新位置分享
  And B 未對 A 開啟分享
  When B 查詢 A 的位置
  Then 可以看到 A 的授權位置
  When A 查詢 B 的位置
  Then 不得看到 B 的位置

Scenario: SHARE-03 撤銷後立即失效
  Given A 分享位置給 B 且 B 有 WebSocket 訂閱
  When A 撤銷授權
  Then B 的 REST 請求不能再拿到 A 座標
  And B 不會再收到 A 的 location.updated 位置事件
  And B 的 UI 應移除 A 的 Marker 和快取

Scenario: SHARE-04 封鎖即終止分享
  Given A 分享位置給 B
  When A 封鎖 B
  Then B 不可再讀取 A 的位置、歷史或圍欄事件

Scenario: FRIEND-01 非參與者無法操作邀請
  Given A 邀請 B 成為好友
  When C 嘗試接受、拒絕、封鎖或移除該邀請
  Then Server 回傳拒絕且好友狀態不變

Scenario: FRIEND-01 接受好友邀請不會開啟分享
  Given A 邀請 B 且 B 接受
  When B 列出自己的可見好友位置授權
  Then A 的位置授權仍為關閉，直到 A 明確授權

Scenario: M1 Android 好友頁不展示未授權的位置
  Given A 與 B 已接受好友關係
  And A 尚未明確開啟對 B 的 can_view_latest
  When A 在 Android 開啟 Friends
  Then 最新位置開關顯示關閉
  And Friends UI 不顯示座標、速度、Marker 或位置快取
  And A 對 B 開啟分享時，其餘 battery/history/geofence/place scopes 仍為 false

Scenario: FRIEND-01 跨 Instance 請求不可沿用 session
  Given A 已在 Instance X 登入並載入好友頁
  When App 切換到 Instance Y 並嘗試使用 X 的 AuthScope
  Then App 不得把 X 的 access token 送到 Y
  And 取消 X 的請求不得取消 Y 的獨立操作

Scenario: SHARE-01 撤銷與解除好友立即失效
  Given A 已明確對 B 開啟 can_view_latest
  When A 撤銷 grant 或任一方解除好友
  Then 新授權檢查立即拒絕，grant revision 增加並保留最小化 audit event
```

## RBAC-04 Android App step-up

```gherkin
Scenario: User 直接進入管理頁仍被拒且保留一般 session
  Given User 已在 Android 登入
  When User 直接開啟管理頁並提交正確帳密與 MFA
  Then 後端拒絕 step-up，管理頁保持鎖定，User 的一般登入 session 不被清除

Scenario: Owner/Admin step-up 只將 elevation 留在記憶體
  Given Owner 或 Admin 已在 Android 一般登入
  When 使用同帳號密碼及新鮮 TOTP 完成 step-up
  Then elevation 綁定目前 Instance/session 且不超過 5 分鐘
  And App 不將 elevation token 寫入 AuthTokenStore

Scenario: elevation 到期、背景、切服或角色撤權時鎖定
  Given Owner/Admin 已在 App 管理頁完成 step-up
  When elevation 到期、App 進入背景、切換 Server 或後端撤銷管理角色
  Then elevation 清除且管理 UI 回到鎖定狀態
  And 每次管理授權仍由後端驗證目前角色、session、Instance 與 revision

Scenario: Android Admin 聚合總覽必須有管理 capability
  Given Owner/Admin 已完成 step-up 且 server 回傳 `admin.overview.read`
  When App 取得 `/admin/overview`
  Then 只能以短效 elevation 讀取活動裝置數、WS 連線數、近 5 分鐘上報數和統計時間
  And 不得讀取 user/device identity、座標、速度或 Place
  When capability 缺少、403、elevation 過期或 App 鎖定
  Then 不發起或立即取消讀取，清除總覽資料，但保留一般登入 session

Scenario: Android Services 狀態頁只顯示最小健康摘要
  Given Owner/Admin 已完成 step-up 且 server 回傳 `admin.services.read`
  When App 以 elevation Bearer 讀取 `/admin/services`
  Then 只顯示 Orbit API、PostgreSQL、Redis 的名稱、狀態與檢查時間
  And 不得顯示 DSN、probe error、credentials、使用者或位置資料
  When capability 缺少、403、elevation 過期、切服或 App 鎖定
  Then 不發起或立即取消讀取、清除服務狀態，保留一般登入 session

Scenario: Android Admin audit feed is capability-gated and omits free-text details
  Given Owner/Admin completed step-up and the server grants `admin.audit.read`
  When the App fetches `/admin/audit-events` with elevation Bearer and no-store
  Then it displays only strict event ID, actor/target IDs, allowlisted action/result, request ID and time
    And it supports decimal-string cursor pagination
    And free-text reason, metadata, request body, credentials and location data are never parsed or rendered
  When the capability is removed, elevation expires, the server changes, or App is locked/backgrounded
  Then the request is cancelled, displayed audit rows are cleared, and the ordinary session remains signed in

Scenario: Android Admin Users and Devices show minimal live summaries
  Given a synthetic Owner/Admin completed password+TOTP step-up on the current Instance
    And the server grants `admin.users.read` and `admin.devices.read`
  When the App fetches `/admin/users` and `/admin/devices` with the short-lived elevation Bearer
  Then Users displays only ordinary-user display name, status and creation time
    And Devices displays only a pseudonymous device reference, platform, app version, status, last-seen time and opted-in battery
    And email, role, raw device identity, coordinates, location and Place are never rendered
  When a capability is removed, elevation expires, the server changes or the App is locked/backgrounded
  Then requests are cancelled, displayed rows are cleared, and the ordinary session remains signed in
  And live AVD acceptance is recorded separately from physical-device acceptance
```

## LOCATION / DEVICE

```gherkin
Scenario: LOC-01 非本人裝置不得上報
  Given 裝置 D 屬於 A
  When B 使用自己的 session 並填入 D 的 device_id 上報
  Then Server 應拒絕

Scenario: LOC-02 重複事件不增加樣本
  Given A 上傳 client_event_id E
  When A 使用同一裝置重送 E
  Then Server 應去重，不重複寫入歷史或發送事件

Scenario: LOC-03 舊事件不可覆蓋最新位置
  Given 裝置已有時間 T2 的最新位置
  When 收到較舊的 T1 位置且 T1 早於 T2
  Then latest_locations 應保持 T2

Scenario: LOC-04 歷史預設關閉
  Given A 未選擇保存歷史
  When A 上報座標
  Then 最新位置可被更新
  But location_samples 不應新增任何 A 的歷史資料

Scenario: HIST-01 明確 opt-in 才保存歷史並可撤回
  Given A 的 history preference 不存在或 enabled=false
  When A 上報有效座標
  Then latest_locations 可更新且 location_samples 數量不增加
  When A 明確啟用歷史並上報有效座標
  Then location_samples 只保存新的 consent 後樣本且 expires_at 不超過 min(owner retention, server cap)
  When A 停用歷史或執行 DELETE /me/location-history
  Then samples 與 trip groups 立即清除；停用保留 enabled=false，單獨清除不改變 opt-in

Scenario: HIST-02 旅程缺口不插值或累加跨缺口距離
  Given 同一裝置有連續樣本和相差超過 2 分鐘的後續樣本
  When A 查詢旅程摘要與 route page
  Then gap_count 增加、跨 gap 距離不計入 estimated_distance_m
    And gap_before 標記後續點，客戶端回放在該點切斷線段
    And route/trip 由有效 samples 推導，沒有 Place 欄位

Scenario: HIST-03 每次歷史讀取重新授權且撤銷後不洩漏
  Given A 有 opt-in 歷史且 B/A 已建立 accepted、unblocked friendship
  And A 只有 can_view_latest 或沒有 can_view_history
  When B 讀取 GET /users/A/location-history 或任一 route page
  Then 回應為泛化 404 且不包含 trip、route、lat/lon 或 Place
  When A 授予 latest+history 後 B 成功讀取，再撤銷 grant 或封鎖 B
  Then 後續 trip list 與每個 route page 均回同樣 404 且無歷史欄位

Scenario: HIST-04 owner retention/server cap 在背景清理前也立即生效
  Given A 將 retention 降至 1 天，但資料庫仍有 expiry 未更新的舊樣本
  When A 或有權限的 B 查詢舊 trip/route
  Then 超過當前 owner retention/server cap 的項目不可讀取
  When history cleanup 執行
  Then 超期 samples 與孤兒 trips 均刪除

Scenario: HIST-05 history query/page bounds
  Given 用戶查詢歷史
  When from/to 缺少、from>=to、range>7 天、from 超過 90 天或 limit 超過上限
  Then Server 回泛化 INVALID_INPUT，沒有任何歷史資料

Scenario: ANDROID-HIST-01 歷史同意、回放、清除與拒絕狀態
  Given 合成帳號登入已選定 Server，且 history preference 預設 disabled
  When 使用者開啟「位置歷史」
  Then 顯示停用狀態，不顯示 trip/filter；啟用後必須先看見同意說明
  When 使用者先取消同意，再重新選擇啟用並確認
  Then 取消不送出更新；確認後只儲存未來樣本，retention 不超過伺服器上限
  When 使用者篩選日期並開啟有 gap 的 trip
  Then 顯示 gap 說明並分段回放，不畫出推測路線
  When 使用者清除歷史
  Then 二次確認前不呼叫 DELETE；確認後清除 trip/route 畫面與列表
  When 任一 route page 收到授權拒絕
  Then 清除 trip/route 記憶體資料，不顯示座標或 Place
  And 切換 Instance、帳號、登出或離開畫面時取消請求並清除 scope

Scenario: LOC-02 未授權與撤銷即時生效
  Given A 的 active primary device 已上報最新位置
  And B 與 A 尚無 accepted friendship 或 A 未授予 can_view_latest
  When B 查詢 GET /locations/friends/latest
  Then 回應不含 A 的 owner_id、座標、速度或電量
  When A 授予 latest share 後 B 再查詢，接著 A 撤銷 grant 或封鎖 B
  Then 後續快照立即不含 A

Scenario: LOC-01 非 primary 裝置不能繼續上報
  Given A 的已綁定裝置由 primary 改為 non-primary
  When 舊 session 再以該 device_id 上報
  Then Server 回拒絕且 latest_locations 與 dedup 都不新增資料

Scenario: ANDROID-DEVICE-01 可見性偏好變更使已訂閱 Marker 重新驗權
  Given A 已有 latest share 且 B 訂閱 friends.latest
  When A 關閉 primary 或 battery_shared preference
  Then 同一 PostgreSQL transaction 寫入 metadata-only outbox invalidation
    And B 重新查詢後只收到當前授權欄位，不保留舊 battery/charging

Scenario: CS-04/M2 offline queue 與位置 consent 按 Instance/user 隔離
  Given A 在 Instance X 有未送出的 encrypted sample 並同意位置上報
  When 使用者切換至 Instance Y 或另一個帳號
  Then X 的 sample 不會送往 Y，新的帳號也不繼承 X 的位置 consent
    And 切換／撤銷後清除 X 的本機精確位置 queue

Scenario: MOTION-02 電量和充電狀態雙重 opt-in
  Given A 的裝置 battery_shared=false 或 A 對 B 的 can_view_battery=false
  When B 查詢 A 的最新位置
  Then battery_pct 和 is_charging 都是 null 或省略
  When 裝置與 grant 都明確開啟
  Then 才可回傳最新樣本中的 battery_pct 與 is_charging

Scenario: ANDROID-DEVICE-01 關閉電量分享會清除既有及新上報的電量
  Given A 的裝置曾開啟 battery_shared 並已有 battery_pct/is_charging
  When A 關閉該裝置的 battery_shared
  Then devices.battery_pct 與 latest_locations 的電量/充電欄位立即清空
    And transactional location.changed 只要求訂閱者重新查詢，不包含電量
  When 裝置偏好仍關閉時客戶端再次上報帶電量的惡意/舊資料
  Then Server 不持久化 battery_pct/is_charging

Scenario: PLACE-00 目前地點只對新鮮且明確授權的 Viewer 回傳
  Given A 有可信 Place membership，位置新鮮，且仍對 B 授予 can_view_latest 與 can_view_place
  When B 查詢 A 的最新位置
  Then current_place 只包含 id、name、icon_key
  And 不包含 Place 中心、半徑、membership 歷史或其他使用者資料
  When freshness 不再是 fresh，或任一授權被撤銷
  Then current_place 為 null，且 UI 不顯示「現在在此地」
```

```gherkin
Scenario: M2 不會對好友位置自動反查地址
  Given B 可查看 A 的 latest location
  When B 開啟 A 的 Marker
  Then App 不呼叫 Geocoder、不向第三方傳送 A 的座標作地址查詢
    And current_place 僅使用 Server 的授權 Place 判定

Scenario: ANDROID-MAP-02 Google Maps SDK 資料流揭露與憑證隔離
  Given build 使用受限的 MAPS_API_KEY，且 B 已獲授權查看 A 的位置
  When B 首次開啟地圖
  Then UI 說明 Google 會收到地圖視野與圖磚請求
    And 使用者確認前不得建立 Google Maps MapView
  When B 明確確認資料流
  Then Google Maps SDK 才顯示 A 的 Marker
    And App 不傳送 Orbit Bearer、refresh token、帳號 ID 或 Place metadata 給 Google
    And Marker 只使用目前 Orbit REST/WS 已授權的位置快照
```

```gherkin
Scenario: ANDROID-MAP-03 API37 Google Maps 圖磚載入
  Given API37 AVD 使用已設定但不輸出的 MAPS_API_KEY 與合成授權 Marker
  When 使用者明確確認 Google 地圖資料流
  Then Google Maps SDK 的 OnMapLoaded callback 必須觸發
    And 測試不代表實體裝置或 production 網路驗收
```

## ADMIN / SECURITY

```gherkin
Scenario: SEC-01 Admin 不可越權看座標
  Given 管理員 X 已通過 MFA
  And A 沒有對 X 授予共享
  When X 嘗試指定 A 取得最新位置 API
  Then Server 必須拒絕
  And Console 不可提供可繞過此限制的入口

Scenario: SEC-02 URL 改 ID 不應洩漏
  Given A 未向 C 授權
  When C 變造 owner_id 查 A 的資料
  Then 回應不可出現座標或敏感 metadata

Scenario: SEC-03 推播無原始座標
  Given 觸發一筆圍欄通知
  When 請求送至外部 push provider
  Then payload 最多只能含 opaque notification_id
  And 不得包含 lat/lon、Place name/icon、自由文字、membership 或其他 location-derived metadata

Scenario: SEC-04 位置不進 log
  Given A 上傳精確位置
  When Server 記錄成功/失敗和 error
  Then 一般 logs 不得包含位置、token 或完整請求 body

Scenario: ADMIN-04 管理日誌 feed 僅顯示白名單資料
  Given Orbit Server 記錄結構化 stdout logs，管理 feed 最多保留 500 筆記憶體項目
  When Owner/Admin 以 `admin.logs.read` 查詢分頁
  Then feed 僅回固定 event code、level、timestamp、ID 與合規的 request duration
  And 原始 message、任意 attributes、憑證、個資及位置均不得輸出
  And process restart 後 feed 清空，且不得宣稱為 durable retention 或 OPS-02 完成
  And User、匿名請求與缺少 capability 的管理員必須遭拒

Scenario: ADMIN-04 未設定推播時只回傳聚合狀態
  Given Orbit Server 未設定 push provider 或投遞佇列
  When Owner/Admin 使用 `admin.notifications.read` 讀取推播狀態
  Then provider 必須標示 `not_configured`，計數僅代表 Orbit 未啟用的內部佇列
  And 回應不得包含訊息內容、收件人、座標或憑證
  And User、匿名請求與缺少 capability 的管理員必須遭拒
```

## WS / OFFLINE

```gherkin
Scenario: WS-01 重連重新套用授權
  Given B 在斷線期間遭 A 撤銷分享
  When B 重新連線並執行 REST snapshot
  Then A 不在 B 可見的好友位置集合

Scenario: WS-02 過期位置不得標示現在
  Given A 最後更新已超過 15 分鐘
  When B 查看 A 的好友資料卡
  Then 應顯示 offline/最後更新
  And 不應標示為「現在」
```

## CONSOLE / UI

```gherkin
Scenario: UI-01 MD3+Mocha Token 一致
  Given 兩端從同一 design/mocha.tokens.json 產生樣式
  When 比對 primary/surface/onSurface 等語意色彩
  Then Android 和 Web 應使用相同 Token 值

Scenario: UI-02 管理控制台無資料狀態
  Given Backend 不回傳任何裝置統計
  When Admin 開啟 Dashboard
  Then 顯示有意義的 Empty 狀態
  And 不得用假資料冒充實際數值
```

## Release Checklist

- [ ] 所有 AUTH / SHARE / SEC 自動化測試通過。
- [ ] M2 的 GPS 權限、前景服務、離線/省電、資料過期有實機驗證。
- [ ] Admin MFA、CSRF、RBAC、session lifecycle 完成。
- [ ] History opt-in/retention/刪除符合文件。
- [ ] Backup restore 實測且 Audit 不含座標。


## v0.4 Gherkin — SERVER / RBAC / MOTION / PLACE

```gherkin
Scenario: SERVER-02 切換 Instance 隔離認證狀態與進行中的請求
  Given A Instance 有已保存的認證狀態且一個認證請求正在進行
    And B profile 已成功 discovery 並有不同的 instance_id
    And B 曾經保存過 B 自己的 Instance-scoped session
  When 使用者選擇切換至 B
  Then App 明確顯示 A、B 名稱與 Instance ID
    And 取消時仍留在 A，不呼叫 B 的登入流程
  When 使用者確認切換
  Then App 取消 A 的認證 coroutine 與該 Instance 的 HTTP 請求
    And 清除舊登入畫面的帳密與 session UI 狀態
    And B 的舊 session 被清除，B restore 為 SignedOut 並必須重新登入
    And A、B token 仍以 instance/base URL/user/device 分區；B 不得使用 A 的 token

# 範圍界線（ADR 0010）：目前 Android 尚未實作 WebSocket、GPS 上傳佇列、Realm/Room 位置 cache 或 Marker，
# 不宣稱已清除不存在的資源。CS-04 未通過、未豁免；其 queue/一般 Marker 驗收 gate 隨 M2 資源，
# Place icon/cache gate 隨 M5 資源，均須在對應功能交付前完成自動化及手動測試。
Scenario: SERVER-03 無效 TLS 不能繼續登入
  Given 使用者輸入憑證無效的 HTTPS Server
  When 點選測試連線
  Then App 顯示憑證錯誤且無法登入
  And 不提供忽略憑證錯誤按鈕

Scenario: SERVER-03 不支援的 API 版本不能繼續登入
  Given HTTPS discovery 回報 Orbit product 但 api_versions 不包含 App 支援版本
  When 點選測試連線
  Then App 顯示伺服器 API 版本不相容
  And 使用此伺服器登入保持停用且不呼叫登入 callback

Scenario: RBAC-01 Owner bootstrap 一次性且必須 enrollment MFA
  Given 全新 Instance、有效的獨立 MFA encryption key 與互動 TTY
  When 執行 orbitctl owner init 並輸入有效 email、強密碼及當前 TOTP
  Then 只建立一位 active Owner 並保存加密 MFA secret
    And registration 仍固定建立 role=user
    And 第二次 bootstrap、停權/降級/刪除最後 Owner 或移除其 MFA 均失敗
  When 在 Owner 初始化後執行 migration down
  Then migration 003 拒絕移除 Owner MFA 與資料庫保護約束

Scenario: ACCOUNT-04 Owner 主機 CLI 重設密碼與 MFA
  Given 已初始化的 Owner 有 App session 與 Console session，另有一般 User
  When 以 User 或不存在的 username 執行 orbitctl owner reset-password
  Then 失敗且不變更任何密碼
  When 以 Owner username 與新密碼執行 orbitctl owner reset-password
  Then 舊 access/refresh token、Console session 與舊密碼全部失效，新密碼可登入
    And 寫入 auth.password_recovered（actor=target=Owner、reason host_cli）
  When 執行 orbitctl owner mfa reset 並輸入目前密碼與新驗證器 code
  Then 舊驗證器無法完成 Console 登入、新驗證器可以，所有 session 再次撤銷
    And 寫入 auth.mfa_reset；密碼檢查後 auth_revision 已變更或目標非 Owner 時拒絕
    And 指令帶任何多餘參數或非 TTY 時以 usage 錯誤結束，不讀取環境憑證

Scenario: ACCOUNT-05 重設密碼後的保護
  Given 使用者 T 有 App session，好友 S 對 T 有 active grant，T 也對 S 分享
  When T 以復原碼重設密碼
  Then T 舊 access token 呼叫 /me、/friends 得到 401 SESSION_REVOKED（reason password_reset、revoked_at）
    And 舊 refresh token 得到 401 SESSION_REVOKED；登出等其他失效仍為 401 UNAUTHORIZED
    And T 收到 password_reset、S 收到 viewer_password_reset（subject_user_id=T），皆排入 opaque push 且不含座標／Place
    And 沒有分享給 T 的好友不收到通知；S→T 的 grant 仍為 active
  When T 以新密碼登入並在 24 小時內嘗試改 username、重新產生復原碼、發好友邀請、建立／修改／恢復分享、讀自己的歷史或路線、建立註冊邀請
  Then 每一項回 403 ACCOUNT_RECOVERY_COOLDOWN，含 retry_after 與 Retry-After，/me 顯示 recovery_cooldown_until
    And T 仍可停止分享；其他帳號不受影響
  When 時間超過 24 小時
  Then 上述操作不再因 cooldown 被拒
  When 管理員重設碼兌換後
  Then S 收到 viewer_password_reset_paused；只有 S 可 POST /sharing/grants/{T}/resume，恢復後保留原 scope
    And T、陌生人或對自己 resume 皆失敗；對 active／revoked grant resume 回 409

Scenario: ACCOUNT-06 QR 裝置連結登入
  Given 使用者 U 已在手機 A 登入，手機 B 選擇同一伺服器但未登入
  When B 按「用另一台裝置登入」
  Then B 顯示本機產生的 orbit://device-link QR 與代碼、3 分鐘倒數，claim 輪詢回 202 pending
  When A 在「我的」→「連結新裝置」輸入代碼（或掃 QR 開啟、instance_id 相符）並確認警告後核准
  Then 寫入 auth.device_link.approved audit；B 下一次 claim 取得自己的 session 並進入 App，A 的 session 不變
    And 同一 claim_token 再領取、同一代碼再核准皆回 400 DEVICE_LINK_FAILED
    And 配對碼不能當 claim_token，claim_token 不能當 Bearer 或配對碼
  When 核准後、領取前 A 登出、U 的密碼被重設或 U 被停權，或請求已過 3 分鐘
  Then B 的領取回 400 DEVICE_LINK_FAILED，不建立 session
  When U 在密碼重設後 24 小時內核准
  Then 403 ACCOUNT_RECOVERY_COOLDOWN
  When 掃到 instance_id 不同於目前伺服器的連結
  Then App 不送出任何請求並提示屬於其他伺服器
    And 資料庫只有 SHA-256 摘要；log 不含代碼、claim_token、token、裝置名稱或帳號名稱

Scenario: OPS-01 Console first-install bootstrap is gated and one-time
  Given 全新 Instance、有效的 ORBIT_MFA_ENCRYPTION_KEY、ORBIT_BOOTSTRAP_TOKEN 與
  `server_settings.console_origin`
  When GET /admin/bootstrap/status 沒有 Origin，或帶 exact Origin
  Then response is 200、Cache-Control is no-store，且只回 setup_required/initialized
    And mismatched supplied Origin returns generic 403
  When POST /admin/bootstrap/challenge uses an unknown JSON field, missing Origin, or wrong token
  Then request is rejected without creating a challenge
  When the request uses exact Origin and X-Orbit-Bootstrap-Token
  Then it returns one short-lived provisioning URI and opaque challenge token, without a session
  When the Owner enters a valid current TOTP at POST /admin/bootstrap/complete
  Then response is 204, exactly one active Owner is initialized, and a replay fails
    And the raw TOTP seed is absent from env, argv, URL, logs and browser persistent storage
  When the bootstrap token is removed after initialization
  Then the existing Owner can use normal login/MFA and public setup cannot create another Owner

Scenario: RBAC-03 Owner/Admin use shared credentials and complete Console MFA
  Given active Owner and Admin have the same users/password identity as Android and enrolled TOTP
  When either submits valid email/password to POST /admin/auth/login with exact Origin
  Then response says mfa_required=true, creates no privileged session and returns no token
    And browser receives only a Secure HttpOnly SameSite=Strict short-lived challenge cookie
  When the same browser submits a valid current TOTP to POST /admin/auth/mfa/verify
  Then response is 204 and sets the separate Secure HttpOnly admin session cookie
    And GET /admin/access/me returns only instance_id, role and server-calculated capabilities
    And no capability hint is treated as authorization

Scenario: RBAC-03 User with a correct password cannot create a Console session
  Given an active User with a valid Android login password
  When User submits that identity to POST /admin/auth/login
  Then response is generic unauthorized with no MFA challenge or admin cookie

Scenario: RBAC-03 Console Origin, TOTP replay and logout CSRF are enforced
  Given an Owner/Admin with a pending or active Console authentication
  When the Origin differs from `server_settings.console_origin` or a TOTP challenge is expired/replayed
  Then request is denied without creating a privileged session
  When logout has a missing/mismatched CSRF cookie/header
  Then logout is denied and the session remains unchanged
  When logout has exact Origin and matching CSRF double-submit value
  Then the server revokes the Admin session and expires both session/CSRF cookies

Scenario: RBAC-02 Owner-only role change invalidates target sessions
  Given Owner 有有效且未撤銷的目前 Instance session，目標是 active User
  When Owner 將 User 升為 Admin
  Then auth_revision 遞增且目標所有舊 access/refresh token 立即失效
    And /me 回傳 Admin capability hints，但 hints 不作授權依據
    And Admin capability 不包含 admin.roles.manage 或私人座標/Place 權限
  When Admin、User、已登出的 Owner 或過期/revoked Owner session 嘗試角色變更
  Then 變更被拒絕且 role、revision、sessions 不變
  When Owner 嘗試指派 Owner 或變更自己的 role
  Then 變更被拒絕
  When Owner 將 Admin 降回 User
  Then auth_revision 遞增、所有目標 session 立即撤銷且 /me capabilities 為空

Scenario: RBAC-05 Owner role mutation requires recent MFA and audits
  Given Owner Console session 最近 5 分鐘內完成 MFA，且 target 是 active User/Admin
  When Owner 以正確 Origin + double-submit CSRF（或本 Instance Android elevation）提交 role、reason
  Then 回應 204、auth_revision 遞增、target sessions/elevations/challenges 撤銷並寫入 admin_audit_events
  When MFA 超過 5 分鐘、Admin 嘗試管理 role、Origin/CSRF 錯誤或 session 已撤銷
  Then 回應拒絕且 role 與 audit success row 不變

Scenario: RBAC-05 Owner transfer requires target reauthentication and preserves one Owner
  Given current Owner MFA recent，target 是已 enrollment MFA 的 active Admin
  When target password/fresh TOTP 正確且 request 明確提交 TRANSFER_OWNER 二次確認
  Then 同一交易更新兩方 role/revision、撤銷兩方 session/elevation/challenge 並寫 audit
    And 交易完成後剛好一位 active Owner，former Owner 成為 Admin
  When target password/TOTP 無效或 confirmation 不符
  Then transfer 被拒絕、Owner 數量/角色不變且不寫 success audit

Scenario: ADMIN-02 dashboard requests aggregates only after capability check
  Given Owner/Admin Console session has admin.overview.read
  When `/` loads
  Then Console requests `/admin/access/me` before `/admin/overview`
    And both requests use same-origin cookies, no-store, redirect rejection and a bounded timeout
    And the dashboard renders only server-returned aggregate counts and generated_at
    And the dashboard never renders coordinates, speed, Place, trips or user/device identifiers
  When no session, missing capability, server 403, invalid response, server error or offline occurs
  Then the page shows sign-in, 403, error or offline state without placeholder metrics
    And missing capability prevents the `/admin/overview` request

Scenario: ADMIN-03 lists only minimal fields for ordinary Users
  Given an Owner/Admin session has `admin.users.status`
  When Console requests `/admin/users?limit=50`
  Then the response contains only User `id`, `display_name`, `status`, and `created_at`
    And results are server-side paginated by UUID cursor and exclude role=admin/owner, email, and location data
    And Console renders the rows without coordinates, speed, Place, trips, or private identifiers
  When a User or a session without the capability requests the list
  Then the request is denied and no user list is returned

Scenario: Android ADMIN-03 user summaries are read-only and capability-gated
  Given an Owner/Admin has completed same-account step-up for the current Instance
    And the elevation has `admin.users.status`
  When Android requests `/admin/users` and pages with the UUID cursor
  Then the response is no-store and contains only `id`, `display_name`, `status`, and `created_at`
    And the UI exposes no mutation control, email, role, coordinates, speed, Place, or trip data
  When capability is absent/revoked, elevation expires, the app backgrounds, or the Instance changes
  Then Android does not fetch without capability and cancels in-flight work
    And it clears the User summaries before showing any new Instance's data

Scenario: ADMIN-03 status changes require recent MFA, reason, CSRF and audit
  Given an Owner/Admin session completed MFA within 5 minutes and the target has role=user
  When Console submits suspend/reactivate with a 5–250 character reason, exact Origin and matching CSRF token
  Then the server changes only active↔suspended Users, increments auth_revision, revokes credentials as required, writes audit, and returns 204
  When MFA is stale, reason is invalid, Origin/CSRF is wrong, or target has role=admin/owner
  Then the mutation is denied, target role/status is unchanged, and no success audit is written

Scenario: ADMIN-03 device summaries are pseudonymous, opt-in-aware and paginated
  Given an Owner/Admin has `admin.devices.read` in the current Instance
  When it requests `/admin/devices?limit=2` with a valid admin session/elevation
  Then results are server-side paginated by `created_at` and lowercase SHA-256 device pseudonym
    And each strict summary contains only device_ref, platform, app_version, status, last_seen_at, battery_pct
    And the raw device UUID, device name, user ID/name/email, coordinates, speed and Place are absent
    And battery_pct is null unless the device explicitly opted into battery sharing
    And status=active is rendered as registered, never as current online presence
  When the caller is a User, has no capability, wrong Origin, wrong Instance or revoked/expired session
  Then access is denied before the device query and no summary is returned

Scenario: OPS-02 scrapes metrics only on the private network
  Given an isolated Compose project with Orbit API and Prometheus
  When the Prometheus runtime test queries `up{job="orbit-api"}`
  Then the API scrape target is up and API/Prometheus have no published host ports
    And db, Redis, API, and Prometheus use the bounded Docker local log driver (`max-size=10m`, `max-file=5`)
    And request metrics contain no raw URI, query, identity, or location labels
    And Caddy does not proxy `/internal/metrics`

Scenario: ADMIN-04 audit read is paginated, capability-gated, and omits sensitive fields
  Given an active Owner/Admin session has `admin.audit.read`
  When it requests `/admin/audit-events?limit=1`
  Then results are ordered by descending database ID and use canonical decimal-string IDs/cursors
    And each strict event contains only id, actor_id, action, target_type, target_id, result, request_id, and occurred_at
    And the response never contains free-text reason, metadata, request body, credentials, tokens, or location data
  When the session MFA is older than 5 minutes but its admin session/elevation is still valid
  Then audit read remains allowed because it is read-only
  When the caller is a User, has the wrong Origin, belongs to a different server Instance, uses an invalid cursor, or has a revoked session
  Then the request is denied (or invalid cursor returns 400) and no audit data is returned

Scenario: ADMIN-04 services health is capability-gated and never exposes probe details
  Given an Owner/Admin has `admin.services.read`
  When it requests `/admin/services`
  Then the response contains only `api`, `postgres`, `redis` name/status/check-time fields
    And dependency failures are represented by a health status without error text, DSN, credentials, or location data
    And the management response is `Cache-Control: no-store`
  When the caller is anonymous, a User, or has a wrong Origin
  Then the request is denied before database or Redis health probes run
    And public `/health/live` does not grant access to admin service details

Scenario: ADMIN-04 settings expose no secrets and reject deployment-only no-op writes
  Given an Owner/Admin with `admin.settings.read` has an authenticated session
  When it requests `/admin/settings`
  Then the strict response contains registration mode, configured booleans, history policy, nullable map style, and `requires_redeploy=true`
    And invite code, MFA/DB/push secrets and location data are never returned
    And the GET does not require recent MFA and is `Cache-Control: no-store`
  When an Owner/Admin with role-specific write capability submits a valid PATCH with recent MFA and Cookie CSRF
  Then the server returns 409 `REDEPLOY_REQUIRED` and does not persist or report a successful runtime change
  When a field is unknown, a value is outside its enum/range, Origin/CSRF is wrong, or the caller is a User
  Then the request is rejected and no setting changes

Scenario: ADMIN-04 backup status is capability-gated and never exposes archives
  Given an Owner/Admin has `admin.backups.read`
  When it requests `/admin/backups`
  Then the strict no-store response contains only status, last_success_at, and expires_at
    And an installation without a server-visible backup manifest reports not_configured with null timestamps
    And the response contains no archive, filesystem path, credential, or location data
    And the Console offers no archive download or one-click restore
  When the caller is anonymous or a User, or lacks `admin.backups.read`
  Then access is denied before status is returned
    And the Owner/Admin Console checks capability before fetching backup details

Scenario: OPS-01 backup encryption, retention, and isolated restore drill
  Given an external `ORBIT_BACKUP_DIR`, age recipient, and separately stored private identity
    And the identity is root-owned mode 0400 or 0600, outside the repository and backup filesystem
    And `/mnt/orbit-backups` is mounted and `ORBIT_BACKUP_DIR` is a child directory
  When `sudo make backup-install` runs from the configured release directory
  Then the host boot service starts the Compose scheduler, with daily UTC cron inside the container
    And the backup container has no Docker socket, published ports, or private age/MFA key
    And systemd units use a private transient Docker config directory under `/run`
      And they do not depend on writing to `/root/.docker`
    And the installer creates an initial backup and completes an isolated restore before enabling
      the monthly systemd restore timer
  When `make backup-run` runs
  Then PostgreSQL is streamed directly into authenticated age encryption with no plaintext dump
    And the encrypted archive has a versioned checksum/size manifest
    And archives older than configured retention are removed
    And an absent configured mount fails before creating the destination directory
  When the monthly systemd restore timer runs
  Then the newest UTC-named archive is selected only if its manifest is within the configured age limit
    And malformed, stale, or future-dated manifests fail closed
    And restore evidence is retained from the service journal
  When `make backup-test` runs with generated synthetic keys and test data
  Then key generation, encryption, and decryption use the pinned age utility image, not a host `age` install
    And the daily backup service never receives the private age identity or `ORBIT_MFA_ENCRYPTION_KEY`
    And restore decrypts in a `--network none` utility container with read-only archive/identity mounts
    And it restores into an empty `template0` database on a Docker internal network with no published ports
    And the restored API applies migrations, passes readiness, and denies unauthenticated
      `GET /api/v1/locations/friends/latest` with HTTP 401
    And temporary containers, volumes, networks, and key-bearing env files are removed
  When archive integrity, manifest, identity location/permissions, migration, readiness,
    or authorization validation fails
  Then the drill fails closed and cleans up its disposable resources
  Note: synthetic `make backup-test` success does not certify production scheduling, off-site storage,
    key custody, or the monthly production restore drill; OPS-01 remains open until these are operational.

Scenario: OPS-02 telemetry contains no request or location identifiers
  Given an API request URL includes query values that resemble credentials or personal data
  When Orbit Server records structured request logs and exposes `/internal/metrics`
  Then logs include only the route template, method, status, and duration
    And metrics contain only sanitized route template, allowlisted method/status, or fixed cleanup/result labels
    And neither output contains raw URI/query, headers, email, user/device identifiers, coordinates, or secrets
  When a location ingest is accepted or rejected and a retention job succeeds or fails
  Then only bounded result counters and last-success timestamps change
    And cleanup logs never include database error text or private data

Scenario: OPS-02 Prometheus scrape and alert rules remain private
  Given the optional observability Compose profile is enabled
  When Prometheus starts and scrapes the Orbit API on the private network
  Then its service has no published host port and Caddy does not proxy `/internal/metrics`
    And `promtool check config` and `promtool check rules` pass
  When API scrape, 5xx, readiness, or retention cleanup conditions are met
  Then the corresponding bounded alert rule evaluates without personal-data labels
    And no alert delivery or backup-freshness is claimed unless separately configured and verified

Scenario: M3 Owner/Admin/User live-browser acceptance
  Given an isolated latest-code Console deployment with synthetic Owner, Admin, and User accounts
  When Owner and Admin complete password+MFA login and visit overview, users, devices, services, logs, audit, settings, backups, and notifications
  Then each role receives HTTP 200 only for its server-authorized pages/APIs
    And Admin lacks Owner-only `admin.roles.manage` and `admin.backups.operate`, while retaining `admin.settings.write.limited`
    And pages expose no coordinates, secrets, raw log messages, audit reasons, or private metadata
  When the User attempts Console login
  Then login is denied before MFA verification and no Console page/API is available
  When Admin suspends then reactivates a synthetic role=user account with valid reason and recent MFA
  Then both operations return 204, the account is restored, and the audit list contains both minimal events without the reason

Scenario: MOTION-01 移動速度到靜止最後回報
  Given 最新位置新鮮且可信速度連續超過移動門檻
  When 地圖選取該好友
  Then 顯示移動速度 km/h 和實際最後回報時間
  When 有可信樣本顯示已停止至少 30 秒
  Then 顯示靜止中及最後回報 X 前，不再顯示移動速度

Scenario: MOTION-02 失效回報不顯示現在
  Given 最後位置回報已超過 15 分鐘
  When 地圖渲染 Marker
  Then 只能顯示最後回報 X 前與過期提示
  And 不會顯示現在、仍在家或正在移動

Scenario: ANDROID-MAP-01 未提供 MAPS_API_KEY 時不建立 Google Maps MapView
  Given build 沒有提供 MAPS_API_KEY
  When 使用者開啟 Map/Home
  Then 顯示 no-map state 並保留授權位置資料卡
  And 不建立 Google Maps MapView

Scenario: PLACE-01 無 Place scope 的 Viewer 看不到地點資訊
  Given A 分享最新位置給 B 但沒有授予 can_view_place
  When A 進入已定義的家
  Then B 仍可看到經授權的最新座標
  But B 的 REST/WS/Marker 不能看到地點 ID、名稱、icon 或 membership 狀態

Scenario: PLACE-02 撤銷 Place 權限後立即移除 icon
  Given B 有 can_view_latest 和 can_view_place
  When A 撤銷 can_view_place
  Then B 不能再透過 REST/WS 取得私人 Place
  And B 的 App 立即清除舊地點 icon/name 快取

Scenario: PLACE-03 過期或低可信度位置不顯示現在地點
  Given Place membership 之前可信且 B 獲得 can_view_place
  When 最後回報超過120秒，或精度超過 min(radius/2, 100m)
  Then current_place 為 null，Marker 不顯示 Place 名稱/icon
  When 最後回報超過15分鐘
  Then UI 只顯示最後回報時間，不顯示現在、正在移動或地點

Scenario: PLACE-04 Place 判定的精度、hysteresis 與兩次可信樣本
  Given Place radius 為 100m，hysteresis=max(10m,min(radius×10%,50m))
  When 首次有兩筆間隔不超過10分鐘且可信的新鮮樣本建立 membership baseline
  Then 不產生到達通知
  When GPS drift 落在進入／離開 hysteresis 以內，或樣本不可信
  Then 不改變 membership、不產生通知
  When 兩筆可信樣本確認跨越 hysteresis 門檻
  Then 才更新 membership，且通知受 cooldown/dedupe 限制

Scenario: PLACE-05 撤銷與較早請求競速時不得恢復 Place 快取
  Given B 的 current_place GET 已開始且回應尚未抵達
  When A 撤銷 B 的 can_view_place，B 收到撤銷事件並清除 Place
  And 舊 GET 在撤銷後才回傳撤銷前的 current_place
  Then App 忽略舊回應，Marker/Sheet 不得恢復 Place icon/name

Scenario: PLACE-06 完整分享撤銷或位置移除立即清除 Owner 位置與 Place
  Given API37 Compose 測試中，B 的 snapshot 正顯示 A 的位置與 Place，且選取 A
    And 下一次 location snapshot 請求尚未完成
  When 測試透過 production `RealtimeProtocol.dispatchOwnerUnavailableEvent` 派送精確的 `sharing.revoked {owner_id,grant_revision}` 或 `location.removed {owner_id}`
  Then location card、A 的選取細節與 Place 名稱必須在舊 snapshot 回應前立即消失
  When 撤權前開始的 snapshot 延遲回傳 A 與 Place
  Then revision guard 忽略舊回應，且重試仍等待時 UI 不得恢復 A 或 Place
  And 當不含 A 的最新授權 snapshot 回傳後，A 仍不可見；無效 event payload 必須關閉 WS
  And `LocationHomePageRevocationTest` 的 sharing.revoked 與 location.removed 兩個案例均須通過

Scenario: GEOFENCE-01 收件者必須自行訂閱且權限撤銷即失效
  Given A 未對 B 授予 can_receive_geofence，或 B 尚未自行訂閱
  When A 的位置進出私人 Place
  Then B 不收到通知，B 也無法列出 A 的 Place name/center/radius
  When A 撤銷 can_receive_geofence 或 friendship
  Then B 的訂閱失效，後續通知不再建立或送出

Scenario: NOTIFY-01 WebSocket 與 Push 僅攜帶不透明通知 ID
  Given B 有授權且產生一筆 notification
  When 收到 notification.created 或 configured push payload
  Then payload 最多只有 notification_id
  And 細節須由當前授權的 GET /notifications 查詢
  And 不含座標、Place 名稱／圖示、自由文字或 membership

Scenario: SOS-01 SOS 需要明確確認且只回報 Server 接收狀態
  Given 使用者選擇1至10位不同的已接受好友與固定訊息
  When 使用者確認 SOS
  Then Server 只回傳 server_received 與每位收件者的最小狀態
  And 不宣稱 push 已送達、收件者已看到或救援已到場
  But 未確認、0位或超過10位收件者的請求被拒絕

Scenario: ANDROID-PLACE-UI-01 Place 管理與 geofence 訂閱隔離
  Given Owner 建立一筆私人 Place，好友僅獲得 can_view_latest 與 can_receive_geofence
  When 好友選擇 Place ID、設定自己的 alias 並明確訂閱
  Then App 不顯示 Owner Place name/center/radius，且取消訂閱可成功
  And Owner CRUD 與好友 alias/subscription 只使用目前登入帳號的 authenticated repository

Scenario: ANDROID-SAFETY-UI-01 通知、Quick Message 與 SOS 明確操作
  Given 使用者開啟本人 inbox 並選擇一位已接受好友
  When 使用者標記通知已讀、確認白名單 Quick Message 或二次確認 SOS
  Then App 只顯示白名單訊息與最小狀態，SOS 回報 server_received
  And 所有請求不包含座標、Place 或自由文字，未確認時不得送出
```

### SERVER-02 M1 現存資源手動驗收紀錄（2026-11-23）

- CS-01：隔離 A/B Instance 使用同一合成帳號；API37 AVD 兩端登入成功，A↔B 均顯示 Instance ID
  確認，確認後為 fresh-login 表單並分別重新登入。
- CS-05：保持 `/a` profile URL 不變、只將隔離 Caddy upstream 由 A 改至 B；App 顯示舊／新 UUID，
  確認後建立獨立 profile，沒有重用舊認證。
- CS-06：無網路時保存的 profile 明確顯示未測試，login action disabled；測試 profile 已刪除並恢復網路。
- CS-04 **未通過、未豁免**；依 ADR 0010 待 M2 queue/Marker 與 M5 Place icon/cache 資源引入時驗收。

### SERVER-03 CS-03 不相容 API 版本手動驗收紀錄（2026-11-23）

- 使用使用者授權的短期隔離 Cloudflare Quick Tunnel，只暴露靜態 discovery；回應
  `product=orbit`、`api_versions=[99]` 及其他契約欄位，無 auth、registration 或 location route。
- API37 AVD 真實 App 新增 HTTPS profile 並執行「測試連線」；App 顯示
  `伺服器不支援此 App 的 API 版本。`，狀態仍為「尚未成功測試連線」，
  「使用此伺服器登入」為 disabled。沒有帳號、憑證或位置資料。
- 僅刪除本機測試 profile；隔離 tunnel/Compose project 停止後 endpoint 回 HTTP 530，
  專用 WSL temp config 已移除。其他 SERVER-03 手動證據見上方 SERVER-01/02 紀錄。

### RBAC-01 Owner bootstrap 驗收紀錄（2026-11-23）

- 在隔離 no-volume PostGIS DB 上，以實際 Docker pseudo-TTY 執行
  `orbitctl owner init`；使用 ephemeral 合成 email/password/key，Docker logging disabled。
  harness 在記憶體取得 otpauth URI、計算 TOTP 並輸入，僅輸出 sanitized statuses：
  init exit0/success、TOTP entered、password not echoed；第二次 init exit1/rejected。
- SQL 驗證 bootstrap initialized、active Owner count=1、MFA row count=1、
  ciphertext length=48 bytes。測試 harness 與 `.env` 已刪除。
- Go full suite/PostGIS tests、`go vet`、`go build ./cmd/...`、`gofmt` 詳見
  `docs/goal-progress.md`；RBAC-03 Go/PostGIS/Console automated evidence 亦記於該檔。

### RBAC-03 Owner-approved Admin provisioning TTY 驗收紀錄（2026-11-23）

- 在隔離 no-volume PostGIS database 以 Docker pseudo-TTY 執行 `orbitctl admin provision`；
  Owner 使用隱藏密碼與新鮮 TOTP 核准，目標是尚未具 MFA 的 synthetic User，並在記憶體輸入新 TOTP。
- 最終 sanitized 結果：Owner init exit0、Admin provision exit0、重複 Owner init/Admin
  provision 各 exit1；password、Owner TOTP、Admin TOTP 均未 echo。SQL state 為
  `initialized=true, active_owner=1, active_admin=1, MFA_rows=2, ciphertext_bytes=48`。
  測試資料、temporary `.env`、binary 與 harness 已刪除；完整 Go/PostGIS 測試證據見
  `docs/goal-progress.md`。此項不是 live browser-to-server acceptance。

### RBAC-03 M1 Console browser acceptance（PASS，2026-11-24）

- 使用只含 synthetic Owner/Admin/User 的隔離 HTTPS 部署，設定 exact
  `server_settings.console_origin`；確認公開路由沒有 registration、location 或 M3 admin-data API。
- Chrome DevTools 在隔離 HTTPS stack 實際驗收 synthetic Admin 與 User：Admin 使用與 Android
  相同 email/password，密碼階段只顯示 MFA challenge，不返回 session/token；正確 TOTP 後
  `/admin/access/me` 僅顯示 instance/role/capabilities。User 使用正確密碼仍收到 generic
  HTTP 401，且沒有 challenge/session cookie。
- Owner 同一帳密 Console login + MFA 由 Go/PostGIS
  `TestOwnerCanCompleteConsoleLoginWithSameAccountAndMFAIntegration` 驗證；未宣稱 Owner
  完成獨立的 live browser login。
- 錯誤、過期、重播 TOTP，錯誤 Origin 及 missing/mismatched CSRF 由 Go/PostGIS HTTP
  integration tests 驗證；正確 Origin+CSRF logout 後舊 cookie 立即失效。
- Chrome live UI 驗證 Admin MFA verify 204、`/admin/access/me` 200、cookie flags、
  CSRF/session 分離、logout 204、登出後 401 與 cookie 清除；直接 `/login#/403` 顯示
  accessible status/heading 和 login/health links，無私人位置資料。Live request list
  未出現非 Admin API，且未重播或輸出 MFA secret。
- RBAC-03/ADMIN-01 live browser gate PASS；正式部署仍依
  `docs/10-deployment-operations.md` 在部署者自己的 HTTPS origin 驗收。
