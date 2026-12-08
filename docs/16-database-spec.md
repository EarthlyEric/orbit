# 16 — PostgreSQL / PostGIS Schema 規格

## 基本約定

- PostgreSQL 主鍵 `uuid`，時間 `timestamptz` UTC，帳號識別 `username` 使用 case-insensitive 唯一性策略；永不以 username/email 作外鍵。
- Position 採 `geography(Point,4326)`，**POINT(longitude latitude)**；負緯度/經度範圍分別 [-90,90] / [-180,180]。
- 主要 SQL migration 必須含 CHECK constraints、必要的 FK / unique / index，避免只依賴 Go 驗證。
- 保留欄位 `created_at`、`updated_at`（更新時）與必要 deleted_at/disabled_at；無需每個表都軟刪除。

## M1：身份/授權

### `users`

- `id uuid pk`、`username citext unique not null`（migration 018／ADR 0030：存小寫 ASCII 3–32 字元，CHECK 格式）、`username_confirmed boolean`（由 email 遷移的帳號為 false，直到使用者確認一次）、`username_changed_at timestamptz null`、`email citext unique null`（僅遷移過渡期保留，不再收集，之後的 migration 移除）、`password_hash text not null`、`display_name text not null`（trim 後 1..80 字元）、`status text check in ('active','suspended','deleted')`、`auth_revision bigint not null default 0`、`created_at timestamptz`、`updated_at timestamptz`。
- 單 Instance 唯一有效角色 `owner|admin|user`；可在 `users.role` 上使用 CHECK + 對 Owner 建交易一致性約束，或 `user_roles` 使用一對一 active role，**不可同時有多個 active role**。register 只能寫 `user`；Owner init 需受控 CLI，升降權寫 audit + 撤銷管理 sessions。
- AUTH-01 migration 002 以 `users.role` CHECK 約束角色集合；註冊 repository 固定寫入 `user`，不接受 request-body role。
- ACCOUNT-01 migration 018 新增 `retired_usernames(username citext pk, user_id fk ON DELETE RESTRICT, retired_at)`：帳號改名後舊名只保留給原帳號，永不釋出給他人；刪除帳號保留 users row，名稱同樣不可重用。認領名稱時以每個名稱的 transaction advisory lock 序列化。
- ACCOUNT-03 migration 020 新增 `password_reset_codes(id uuid pk, user_id fk ON DELETE CASCADE, issued_by fk ON DELETE CASCADE, code_hash bytea unique CHECK octet_length=32, created_at, expires_at CHECK >created_at, used_at null, revoked_at null)`，CHECK `user_id <> issued_by`、used/revoked 不同時存在；partial unique index `(user_id) WHERE used_at IS NULL AND revoked_at IS NULL` 保證每人最多一組有效碼；過期 7 天後由既有 session cleanup 刪除。`sharing_grants.status` 加入 `paused` 與 `pause_reason`（CHECK：僅 paused 時非 null，值限 `viewer_recovered_by_admin`）；`sharing_grant_events.action` 加入 `paused`；`admin_audit_events.action` 加入 `admin.user.password_reset_issued`、`admin.user.password_reset_revoked`。down 先把 paused grant 改為 revoked（fail closed）再還原 CHECK、drop 欄位與 table。
- ACCOUNT-02 migration 019 新增 `account_recovery_codes(id uuid pk, user_id fk ON DELETE CASCADE, batch_id uuid, code_hash bytea unique CHECK octet_length=32, created_at, used_at null CHECK used_at>=created_at)` 與 partial index `(user_id) WHERE used_at IS NULL`：只存正規化 80-bit 碼的 SHA-256；重新產生時同交易刪除舊批次未使用的碼，已使用的碼保留至帳號刪除。`admin_audit_events.action` 加入 `auth.recovery_codes.regenerated`、`auth.password_recovered`（actor=target=本人，reason 為固定字串）。down 先刪這兩類 audit 再還原 CHECK 並 drop table。
- ACCOUNT-05 migration 022 新增 `users.recovered_at timestamptz null`（cooldown 起點）、`sessions.revoked_reason text null`（CHECK：只能是 `password_reset` 且須有 `revoked_at`）；`notifications.kind` 加入 `password_reset`、`viewer_password_reset`、`viewer_password_reset_paused`（皆無 alias／message_key；viewer_* 需 `reference_id`=grant id、`actor_id`=重設的帳號），原未命名的內容 CHECK `notifications_check1` 改名 `notifications_content_check`；`sharing_grant_events.action` 加入 `resumed`。通知沿用 30 天到期與既有清理。down 刪除新種類通知、`resumed` 事件改記為 `granted`、drop 兩欄（session 仍維持撤銷；進行中的 cooldown 隨 rollback 結束，屬主機操作者決定）。
- ACCOUNT-06 migration 023 新增 `device_link_requests(id uuid pk, code_hash bytea unique CHECK octet_length=32, claim_hash bytea unique CHECK octet_length=32 且 ≠ code_hash, device_name text null CHECK 1–80, created_at, expires_at CHECK > created_at, approved_by fk users ON DELETE CASCADE, approver_session_id fk sessions ON DELETE CASCADE, approved_auth_revision bigint, approved_at, claimed_at, session_id fk sessions ON DELETE SET NULL)`；四個 approved_* 欄位須同時為 NULL 或同時有值，`claimed_at` 需已核准、`session_id` 需已領取。索引 `expires_at`、`approved_by`（partial）。只存配對碼與領取 token 的 SHA-256；過期滿 1 天由 `CleanupExpiredSessions` 刪除。`admin_audit_events.action` CHECK 加入 `auth.device_link.approved`。down 刪除該 audit 後還原 CHECK 並 drop 表；已由連結建立的 session 保留。
- ACCOUNT-04 migration 021 只擴充 `admin_audit_events.action` CHECK 加入 `auth.mfa_reset`（`orbitctl owner mfa reset`）；`orbitctl owner reset-password` 沿用 `auth.password_recovered`，reason 固定為 `password recovery (host_cli)`、`request_id` 以 `orbitctl-` 開頭，actor=target=Owner。down 先刪除 `auth.mfa_reset` audit 再還原 CHECK。
- RBAC-01 migration 003 增加 `owner_bootstrap_state(singleton boolean pk=true, initialized_at timestamptz)`。
  初始化後該狀態不可重設或刪除；migration 003 若發現既有 active Owner，會拒絕套用，
  因為它無法安全推定 Owner 已完成 MFA enrollment。
- migration 003 增加 `user_mfa_credentials(user_id uuid pk/fk ON DELETE RESTRICT,
  totp_secret_ciphertext bytea CHECK octet_length=48, last_used_step bigint CHECK >=0,
  enrolled_at timestamptz)`。TOTP secret 以 AES-256-GCM 加密，associated data 綁定 user ID；
  32-byte `ORBIT_MFA_ENCRYPTION_KEY` 以 Base64 環境設定提供，不能存於 DB/同份備份。
- 部分 unique index 限制至多一個 `role='owner' AND status='active'`；bootstrap 後 deferred
  constraint triggers 要求恰有一位 active Owner 且其 MFA credential 存在，阻擋最後 Owner
  停權、降級、刪除與移除 MFA。Store 另外以 advisory transaction lock 原子建立 Owner、加密
  enrollment secret 及初始化標記。
- `migrate down` 只允許在 Owner bootstrap 前回退 migration 003；初始化後 down migration
  拒絕移除 MFA/last-Owner 約束。RBAC-05 role mutation / Owner transfer 由 migration 009
  稽核 schema 配合交易實作；Owner transfer 不得移除唯一 Owner。

### `sessions`

- `id uuid pk`、`user_id fk`、`device_id uuid nullable`、`access_hash text unique`、`refresh_hash text unique`、`access_expires_at`、`expires_at`、`revoked_at`、`last_used_at`、`auth_revision`、`created_at`。只存 access/refresh SHA-256 雜湊，不存明碼；每次授權需檢查 user/session 狀態、版本及期限。
- AUTH-01 access 有效 15 分鐘、refresh/session 固定 30 天；refresh rotation 不延長 session `expires_at`。`session_refresh_history` 暫存已使用 refresh hash 至該 session 到期，以偵測重用；`auth_security_events` 只記 user/session/type/time，session 到期刪除時 cascade 移除歷史與事件。服務啟動時及每 24 小時清理已到期 session。
- RBAC-02 重用既有 `users.auth_revision`：Owner role transition 在同一交易遞增目標 revision
  並撤銷其 sessions；既有 access/refresh token 因 revision mismatch 立即失效，不新增 migration。

### `admin_mfa_challenges` / `admin_sessions`（migration 004）

- `admin_mfa_challenges` 僅存 SHA-256 challenge hash、user/revision、建立/到期時間、
  failed attempt count（0..5）與 consumed 時間；每位使用者最多一個 pending challenge，
  TTL 最長 2 分鐘。成功、過期、五次失敗或 role revision 改變後不可重用。
- `admin_sessions` 與 Android Bearer `sessions` 分離；只存 SHA-256 cookie token/CSRF hash、
  user、`auth_revision`、建立/最後使用/到期/撤銷時間。最長 8 小時、idle 30 分鐘；
  role transition 同一交易撤銷 Android 與 Admin sessions 並消耗 pending challenge。
- Migration004 down 只移除 Admin challenge/session 表；不移除 Owner MFA。Owner bootstrap 後
  migration003 down 仍 fail-closed。

### `admin_elevations`（migration 006，v0.4 RBAC-04）

- 僅存 elevation token SHA-256 hash，並綁定 user、目前 bearer session、session 的 device
  （若該 session 有已註冊 device）、目前 `server_instance.instance_id`、`auth_revision`、
  建立/最後使用/到期/撤銷時間；明碼 elevation token 僅回傳一次並由 App 放在記憶體。
- 最長 TTL 五分鐘；每次驗證都重查目前 user/session 狀態、role revision、Instance 與期限。
  普通 access token 不可用作 elevation，elevation 也不可用於普通 API；logout、角色變更與
  過期清理會使其失效。
- migration 006 down 只移除 elevation 表；migration 005 social graph down 不移除身份/MFA。

### `admin_audit_events`（migration 009，RBAC-05）

- Successful Owner role changes / Owner transfers append actor, constrained action, target,
  result, bounded reason, request ID and server timestamp in the same transaction as mutation.
- Audit rows contain no credentials, MFA codes, tokens, exact coordinates or Place data.
- Migration 009 down removes only the audit table; it does not alter Owner/MFA constraints.

### `devices`

- `id uuid pk`、`user_id fk`、`name`（trim 後 1..80 字元）、`platform`（AUTH-01 僅允許 `android`）、`app_version`、`is_primary boolean`、`status`、`last_seen_at`、`battery_pct smallint nullable`、`battery_shared boolean default false`、`created_at`。
- 每帳號至多一個 active `is_primary=true` 的部分 unique index；session `(device_id,user_id)` 複合 FK 阻止跨使用者綁定。裝置停用應立即撤銷關聯 sessions。
- AUTH-01 只建立裝置資料表與約束，尚未實作 device registration/management API 或用戶端裝置流程。

### `friendships`

- migration 005：`id uuid pk`、`requester_id`、`addressee_id`、`pair_key`（將兩個 UUID
  排序後組成的 canonical pair key）、`status('pending','accepted','declined','blocked','removed')`、
  `blocked_by nullable`、`created_at`、`updated_at`。
- `requester_id != addressee_id`；`pair_key` unique，避免 A-B/B-A 重複；只有 `blocked`
  狀態可有 `blocked_by`，且封鎖者必須是 pair participant。

### `friendship_events`

- migration 005：`id bigserial pk`、`friendship_id fk`、`actor_id fk`、
  `action('invited','accepted','declined','blocked','removed')`、`occurred_at`。
- 僅保存最小化關係事件，不記錄座標、憑證或請求本文。

### `sharing_grants`

- migration 005：`id uuid pk`、`owner_id fk`、`viewer_id fk`、
  `status('active','paused','revoked')`（`paused` 由 migration 020 加入，附 `pause_reason`）、`revision bigint default 0`、
  `can_view_latest boolean default false`、`can_view_battery boolean default false`、
  `can_view_history boolean default false`、`can_receive_geofence boolean default false`、
  `can_view_place boolean default false`、`created_at`、`updated_at`、`revoked_at`。
- 唯一 `(owner_id,viewer_id)`；owner != viewer；只有 owner 可更新。最新位置為其他 scope
  的前置條件；active grant 必須開啟 `can_view_latest`，scope 預設全關。friendship 不再
  accepted 時視為失效並即時撤銷雙向 grants；revision 僅於實際授權變更時增加。

### `sharing_grant_events`

- migration 005：`id bigserial pk`、`grant_id fk`、`owner_id fk`、`viewer_id fk`、
  `actor_id fk`、`action('granted','updated','revoked','friendship_removed','paused')`、
  `revision bigint`、`occurred_at`。
- Grant revoke、好友移除或封鎖與關係更新在同一交易完成；事件只保留最小化授權稽核資料，
  不包含位置、密碼、token 或個資本文。

### `audit_events`

- `id uuid pk`、`actor_id nullable`、`action`、`target_type`、`target_id`、`result`、`request_id`、`occurred_at`、`metadata jsonb`（有白名單，不得放座標與 Token）。

## M2：位置

### `latest_locations`

- `device_id uuid pk fk`、`owner_id uuid fk`、`location geography(Point,4326)`、`accuracy_m double precision`、`recorded_at timestamptz`、`received_at timestamptz`、`speed_mps double precision nullable`、`speed_accuracy_mps double precision nullable`、`motion_state text check in ('moving','stationary','unknown')`、`battery_pct smallint nullable`、`is_charging boolean nullable`、`client_event_id uuid`、`updated_at`。M2 migration 007 also keeps capped moving/stationary qualification counters and window start times on this latest-only row; these are derived state, not a sample/history table.
- `accuracy_m > 0 AND accuracy_m <= 10000`；`battery_pct BETWEEN 0 AND 100`。
- `recorded_at` must be within server receive time `[-24h,+2m]`; writes serialize per device and only a strictly newer `recorded_at` may replace latest.
- `devices.last_location_ingest_at` enforces a per-active-device rate limit; device ownership/status/`is_primary` are rechecked in the same transaction. The bound authenticated session must match the registered active primary device before HTTP upload is enabled. Changing primary or `battery_shared` writes a metadata-only `location.changed` outbox event in the same transaction. Turning `battery_shared` off also clears `devices.battery_pct` and `latest_locations.battery_pct/is_charging`; subsequent samples cannot persist battery fields while the preference is off.
- 超過 TTL（預設 24h）應清除 precise coords；`presence` 是 separate derived status。

### `location_ingest_dedup`

- `device_id uuid`、`client_event_id uuid`、`recorded_at`、`received_at`、`PRIMARY KEY(device_id, client_event_id)`；只存去重 metadata、不存座標或 request body；24h TTL 清理避免無限增長。

### `realtime_tickets` / `realtime_outbox`（M2 migration 008）

- `realtime_tickets` 僅存 opaque ticket 的 SHA-256 hash、user/session、auth revision、Instance、created/expiry/consumed timestamps；ticket 最長 30 秒、原子一次性消耗。
- `realtime_outbox` 僅存 event ID/type、owner/viewer、grant revision、timestamps、lease/attempt/retry/published metadata；不得增加座標、電量、token 或任意 payload JSON 欄位。
- Location ingest/expiry、device primary/battery preference、share grant/revoke 變更與 outbox metadata 同交易提交；Redis Pub/Sub 只傳 metadata，並以 `instance_id` 分區。Fan-out 每次再查目前位置政策。

### Outbox event policy

- 一般 outbox 若有 payload，必須是經白名單的非敏感 metadata；M2 即時位置專用 `realtime_outbox` 不保存 `payload`，不保留原始座標於 Postgres outbox 或 Redis。

## M4：歷史

### `location_samples`

- `id uuid pk`、`owner_id fk`、`device_id fk`、`trip_id nullable fk`、`location geography(Point,4326)`、`accuracy_m`、`recorded_at`、`received_at`、`expires_at timestamptz not null`、`motion_state`、`client_event_id uuid`。
- 只有本人 `history_preferences.enabled=true` 且位置 ingest 完整通過驗證時，才在同一交易寫入樣本；無偏好列等同 disabled。`expires_at = recorded_at + min(owner retention, server cap)`。位置樣本只供授權歷史查詢，不複製到 Redis/outbox/log。
- `recorded_at` 必須落在 `received_at - 24h` 至 `received_at + 2m`；`expires_at > recorded_at`。依 owner/time、trip/time、expiry 建 B-tree；M4 不需 Place/GIST 查詢。
- 清理在啟動與每 15 分鐘執行：按目前 owner retention/server cap 縮短 expiry，刪除 disabled/到期/超過 cap 樣本，再刪除無樣本 trips。讀取也即時套用目前 per-user retention 與 server cap，不能依賴背景清理來授權。

### `history_preferences`

- `user_id uuid pk`、`enabled boolean default false`、`retention_days int default 30 check 1..90`、`updated_at`。

### `trips`

- 僅保存 `id uuid pk`、`owner_id fk`、建立時間與分組 metadata；不持久化 start/end/distance/route/Place。列表的 start/end、estimated distance、sample/gap count 均從目前未過期 samples 即時計算。
- moving samples 按裝置與最多 30 分鐘的組間間隔聚合；超過 2 分鐘的相鄰 samples 計為 gap，不把跨 gap 距離當成實際路徑；列表僅顯示至少 2 點且估算距離至少 50m 的 trip。清除/停用/到期必須同步刪除 samples 與空 trips。

## M5：地點與通知

### `places`

- `id uuid pk`、`owner_id`、`name`、`icon_key text check in ('home','work','school','custom') default 'custom'`、`center geography(Point,4326)`、`radius_m int check 50..5000`、`created_at`、`updated_at`。

### `geofence_subscriptions`

- `id uuid pk`、`place_id`、`owner_id`、`viewer_id`、`enabled boolean`、`last_state('inside','outside','unknown')`、`last_transition_at`；要同時符合 SharingGrant 的 `can_receive_geofence`。

### `notifications`

- `id uuid pk`、`recipient_id`、`kind`、`reference_id`、`created_at`、`read_at nullable`、`expires_at`、`delivery_state`；push payload 不含原始座標。

## 索引與隱私要求

- `users(username)` unique（過渡期 `users(email)` 仍 unique）；`retired_usernames(user_id)`；`friendships(normalized_pair)` unique；`sharing_grants(owner_id,viewer_id)` unique；`latest_locations(owner_id)`、`location_samples(owner_id,recorded_at DESC)`、`location_samples(trip_id,recorded_at,id)`、`location_samples(expires_at)`。M4 不建 Place/spatial index。
- service 的位置查詢要由目前的 friendship/share policy 過濾 owner IDs，不做公開位置總表 endpoint；電量與充電狀態同時要求裝置 `battery_shared` 和 viewer grant `can_view_battery`。
- migrations 應建立合理 `ON DELETE` 策略與刪除流程；不要以 `CASCADE` 讓誤操作造成無法察覺的大量刪除。
- DB 測試必含 lon/lat 順序、跨日與 timezone、最新資料覆蓋、權限撤銷、保留清理、同時上報競態。


## v0.4 Instance / Role 與狀態一致性

- `server_instance`: 單行持久 `instance_id uuid not null unique`、`created_at`；容器重啟保留，恢復備份需保留原 ID，刻意複製獨立 Instance 時須人工旋轉並處理客戶端重新綁定。Android 的 Server profiles 不入 Server DB。
- `sessions` 補充 `auth_revision` 或等價 token-version；角色變更、停權、切換 Owner 後舊管理 session/elevation 必須立即失效。
- `latest_locations` 來源 `speed_mps`/`speed_accuracy_mps` 可 null，不跨 Device 插值；`last_reported_at` 對外等同有效最新位置的 `received_at`，`speed_kph` 由 service 推算，不要求 DB 重複持久化。
- 最新 Place 判定可以由 M5 Go service + PostGIS 依自有 Place 動態計算，無須把 `current_place.name` 複製到 latest location 表；不可把私人 Place 進 Redis 全局未授權索引。
