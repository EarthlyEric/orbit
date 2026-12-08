# ADR 0030 — Username identity and account recovery without email

- Status: Accepted (2026-12-08; ACCOUNT-01 … ACCOUNT-06 implemented)
- Date: 2026-12-08
- Related: ADR 0007 (sessions and registration), ADR 0011 (Owner bootstrap and
  MFA secrets), ADR 0023/0025 (invitations and registration policy), ADR 0029
  (unauthenticated abuse resistance)
- Backlog: ACCOUNT-01 … ACCOUNT-06

## Context

`users.email` is `citext unique not null` and is the login identifier, but
Orbit Server never sends mail and never verifies the address. Consequences:

1. **Email squatting.** Anyone who can register (any `open` server, or anyone
   holding an invitation) can claim another person's address. The real owner
   then cannot register with it.
2. **False trust.** An unverified email looks like an identity but proves
   nothing. Any future feature that relies on it ("find friend by email",
   "reset password by email") would let the squatter take over the account.
3. **No recovery path.** A user who forgets their password has no way back
   in; the only workaround is direct database access.

Requiring SMTP would solve (1)–(3) but adds a hard external dependency to a
single-host self-hosted product, and most deployments serve people who know
each other. The trust that already exists in a self-hosted server is
interpersonal (who invited whom, who runs the server), not mailbox-based.

## Decision

### 1. Username replaces email as the account identifier

- `users.username citext NOT NULL UNIQUE` becomes the only login identifier.
  Orbit stops collecting email.
- **Format** (validated in Go; DB CHECK as a backstop):
  `^[a-z0-9](?:[a-z0-9._-]{1,30}[a-z0-9])$` after lower-casing, i.e.
  3–32 ASCII characters, starting and ending with a letter or digit, no two
  separators in a row (`..`, `._`, `--` …). ASCII-only avoids Unicode
  confusables; no NFKC tricks are needed.
- **Reserved names** are rejected with the same error as a taken name:
  `admin`, `administrator`, `owner`, `root`, `system`, `orbit`, `support`,
  `help`, `security`, `api`, `console`, `server`, `null`, `undefined`,
  `me`, `self`, `everyone`, `anonymous`. The list lives in Go and is covered
  by a unit test.
- **No reuse.** A username is never released, including after account
  deletion: deleted accounts keep their row (`status = 'deleted'`, other PII
  cleared), so the unique index keeps blocking the name. A friend can never
  be fooled by a new account reusing a deleted friend's name.
- **Display.** Friend lists, invitations and the map show
  `display_name` with `@username` as secondary text. `display_name` remains
  free text and is never trusted for identity.
- **Change.** `PUT /me/username` is allowed once every 30 days, needs the
  current password, is blocked during the recovery cooldown (§5), and the old
  name stays reserved for the same account. Friends see "now @new (was @old)"
  in the friend list for 30 days.
- **Squatting is now harmless.** A username has no external meaning. Taking
  `@alice` takes a string, not Alice's identity; Alice picks another name and
  her friends add her by QR or invitation, not by guessing.
- **Logging.** General logs carry `user_id` only, never username. The login
  limiter keys on a SHA-256 digest of the normalized username (same scheme as
  ADR 0029).

Out of scope: looking users up by username to send friend requests. That is an
enumeration surface and needs its own decision; friend invitations continue
to use `addressee_id` obtained through QR or invitation links.

### 2. Recovery codes (self-service)

- On successful registration (and on Owner bootstrap), the server generates
  **10 recovery codes**. Each is 80 random bits, encoded as 16 Crockford
  base32 characters and shown as `XXXX-XXXX-XXXX-XXXX` (input is
  case-insensitive; `-`, spaces, `O/0` and `I/L/1` are normalized).
- Storage: `account_recovery_codes(id uuid pk, user_id uuid fk ON DELETE
  CASCADE, batch_id uuid, code_hash bytea UNIQUE CHECK octet_length = 32,
  created_at, used_at)`. `code_hash = SHA-256(normalized code)`; 80 bits of
  entropy makes a slow hash unnecessary, matching how session tokens are
  stored. Partial index on `(user_id) WHERE used_at IS NULL`.
- The codes are returned **once**, in the `POST /auth/register` response
  (`recovery_codes: [...]`). The Android app shows a blocking screen
  ("copy / share to password manager / I have saved them") before entering the
  app. If the response is lost, the user can regenerate after login.
- `GET /me` returns `recovery_codes_remaining` (integer). The app warns when
  it is ≤ 3 or 0.
- `POST /me/recovery-codes` regenerates: needs the current password, is
  blocked during the cooldown (§5), deletes every unused code of the old batch
  in the same transaction, and returns the new codes once. Audit:
  `auth.recovery_codes.regenerated`.
- **Recovery:** `POST /auth/recover`
  `{username, recovery_code, new_password}`
  - Unauthenticated; uses the ADR 0029 Argon2 concurrency slot and its own
    limiter (5 attempts / 15 min per username digest, plus a process-local
    per-client bucket).
  - Any failure (unknown username, wrong/used code, suspended or deleted
    account) returns the same `400 RECOVERY_FAILED` with no detail.
  - The code is checked **before** the new password is hashed.
  - One transaction: lock the code row `FOR UPDATE`, mark `used_at`, set the
    new `password_hash`, increment `auth_revision`, revoke every `sessions`
    and `admin_sessions` row of the user, set `users.recovered_at = now()`,
    write audit `auth.password_recovered` (method `recovery_code`), enqueue
    the notifications of §5.
  - Response: `204`. The client then logs in normally. MFA is unaffected:
    an Owner/Admin still needs TOTP for Console and step-up.

### 3. Administrator-issued reset code (last resort for ordinary users)

For a user who has lost both password and recovery codes and contacts the
server operator out of band.

- `POST /admin/users/{id}/password-reset-codes`
  - Capability `admin.users.password_reset` (Owner, Admin).
  - Owner may target Admin and User; Admin may target User only. Nobody may
    target themselves or an Owner (Owner uses §4).
  - Target must be `active`.
  - Recent MFA (5 minutes); Console cookie sessions need exact Origin + CSRF;
    Android needs a valid admin elevation. Reason 5–250 characters.
  - Generates one 80-bit code, TTL **30 minutes**, one use. Issuing a new code
    revokes any unused earlier one for the same user.
  - Returns the code once plus an `orbit://reset?server=<https>&instance_id=<uuid>&code=<code>`
    link for a locally rendered QR (same rules as `orbit://invite`, ADR 0023).
  - Audit `admin.user.password_reset_issued` (actor, target, reason stored,
    reason not returned by the audit API).
- Storage: `password_reset_codes(id uuid pk, user_id fk ON DELETE CASCADE,
  issued_by uuid fk, code_hash bytea UNIQUE, created_at, expires_at,
  used_at, revoked_at)`, CHECK `expires_at > created_at`, partial unique index
  `(user_id) WHERE used_at IS NULL AND revoked_at IS NULL`. Expired rows are
  deleted by the existing retention job after 7 days.
- `DELETE /admin/users/{id}/password-reset-codes` revokes an unused code
  (same authorization).
- **Redeem:** `POST /auth/password-reset` `{username, code, new_password}`.
  Same limiter, generic `400 RECOVERY_FAILED`, check-before-hash and
  transaction as §2, audit `auth.password_recovered` (method `admin_code`),
  plus the inbound-share pause in §5.
- The administrator never sees or sets the password. They do see the code
  while it is valid; that is why §5 pauses inbound shares after an
  administrator-assisted reset.
- Console: "Issue reset code" on the user detail page with reason input,
  countdown, QR and revoke. Android admin area: same flow under step-up.

### 4. Owner recovery via host CLI

- `orbitctl owner reset-password` — interactive, on the host, with database
  access (the same trust level as `orbitctl owner init`, ADR 0011). Prompts for
  the Owner username and a new password, revokes all sessions, writes audit
  with actor `system.cli`.
- `orbitctl owner mfa reset` re-enrolls TOTP for an Owner who also lost the
  authenticator (mirrors the existing `orbitctl admin mfa enroll`).
- There is no network path to reset an Owner's password.

### 5. Post-recovery protections (location-specific)

Password recovery is the moment an account is most likely being taken over.
For any successful §2, §3 or §4 reset:

- **Notify the account.** Revoked sessions receive
  `401 SESSION_REVOKED` with `reason: "password_reset"` so the app can tell
  the user "Your password was reset at <time>. If this wasn't you, contact the
  server administrator." An opaque UnifiedPush ping (no coordinates, ADR 0024)
  wakes devices to fetch it.
- **Notify inbound sharers.** Every user with an active sharing grant to this
  account gets an in-app notification: "@name reset their password. You can
  keep or stop sharing." with a one-tap stop.
- **Cooldown: 24 hours** from `users.recovered_at`. During it the account
  cannot: create new outbound sharing grants or friend invitations, read or
  export its own location history, change username, regenerate recovery
  codes, create registration invitations, or delete itself. Each blocked
  request returns `403 ACCOUNT_RECOVERY_COOLDOWN` with `retry_after`.
- **Administrator-assisted reset (§3) additionally pauses inbound sharing.**
  Every grant where this account is the viewer becomes `paused` with
  `pause_reason = 'viewer_recovered_by_admin'` until the sharer taps "Resume
  sharing". While paused, the backend treats the grant as inactive for
  location reads, WebSocket fan-out and history — exactly like a revoked
  grant. This prevents an administrator from issuing a code to themselves to
  read locations shared with someone else, consistent with "administrators
  cannot read coordinates by default".
- Friend "verified in person" marks (if implemented) are cleared.

All checks run in the Go service layer on every request; client UI hints are
not trusted.

### 6. Device-assisted access (implemented in ACCOUNT-06)

- **QR device link.** A logged-in device can approve a new device: the new
  device shows a short-lived pairing QR; the old device scans and approves;
  the new device receives its own session. No password change involved.
- Changing the password from a session without the current password is
  **not** allowed; a stolen unlocked phone must not be able to lock the owner
  out. A user who is logged in but forgot the password uses a recovery code
  or the administrator path.

### Migration and compatibility

Each slice ships its own migration:

- **018_username_identity (ACCOUNT-01, implemented):** add `username citext`,
  `username_confirmed boolean NOT NULL DEFAULT false`,
  `username_changed_at timestamptz NULL`; backfill `username` from the email
  local part (invalid characters → `-`, separator runs collapsed, ends
  trimmed, at most 26 characters, `user` prefix when shorter than 3) and
  suffix `-2`, `-3`, … on collision or when reserved, oldest account first;
  then `NOT NULL`, `users_username_key` and a format CHECK on the stored
  (lower-case) text. `email` becomes nullable. `retired_usernames` keeps
  every name an account renamed away from. Claims of one name are serialized
  with a per-name transaction advisory lock.
  **(down):** refuses while any account has no email; otherwise drops the
  new table/columns and restores `email NOT NULL`.
- **ACCOUNT-02 (implemented, migration 019_recovery_codes):** `account_recovery_codes`
  and the `auth.recovery_codes.regenerated` / `auth.password_recovered` audit
  actions. Implementation notes:
  - Recovery is two-phase: a read-only lookup of the unused code (by username
    and digest) happens before the Argon2 hash; the consuming transaction then
    re-locks the code and user rows `FOR UPDATE`, so a concurrently used code
    fails with `RECOVERY_FAILED`.
  - Initial codes are stored in a second transaction right after the user row
    is created. If that fails, registration still succeeds without
    `recovery_codes` and the user regenerates after login.
  - Not done in ACCOUNT-02: Owner bootstrap does not yet return codes (an
    Owner recovers via the host CLI of §4 and can generate codes from the App);
    `users.recovered_at`, the cooldown, session-revoked reason and sharer
    notifications ship with ACCOUNT-05; there is no per-client bucket because
    Orbit Server has no trusted client address behind Cloudflare Tunnel/Caddy.
    The per-username limiter, the single unauthenticated Argon2 slot and
    80-bit codes bound guessing instead.
- **ACCOUNT-03 (implemented, migration 020_password_reset_codes):**
  `password_reset_codes`, the `admin.user.password_reset_issued` and
  `admin.user.password_reset_revoked` audit actions, and the inbound-share
  pause of §5 (moved forward from ACCOUNT-05): `sharing_grants.status` CHECK
  becomes `('active','paused','revoked')`, `pause_reason text NULL` (CHECK:
  non-null iff `status = 'paused'`, only `viewer_recovered_by_admin`), and
  `sharing_grant_events.action` accepts `paused`. Every grant query that
  filters `status = 'active'` keeps doing so, so `paused` is denied by
  default. **(down):** paused grants become `revoked` (fail closed), then the
  table, column and actions are removed. Implementation notes:
  - The pause ships with the code, not later: without it a freshly issued code
    would let an administrator take over an account and read locations shared
    with it, contradicting "administrators cannot read coordinates by default".
  - Pausing emits the existing `sharing.revoked` realtime event to the viewer
    and disables geofence subscriptions; history and latest reads are denied
    because the grant is no longer `active`.
  - Resume is the existing `PUT /sharing/grants/{viewer_id}` by the sharer (it
    re-activates any non-active grant and clears `pause_reason`). The dedicated
    `/sharing-grants/{id}/resume` endpoint and sharer notification stay in
    ACCOUNT-05. Revoking a paused grant (unfriend or revoke) works as for an
    active one.
  - The server returns only `{code, expires_at}`; Console and Android build
    the `orbit://reset` link themselves from the server URL they already use,
    because Orbit Server does not know its public URL behind Cloudflare
    Tunnel/Caddy.
  - Redeem re-checks the issuer: if the issuer is no longer active, lost the
    capability, or the role rule no longer holds (Admin demoted, target
    promoted), the code fails with `RECOVERY_FAILED`.
  - Revoking writes `admin.user.password_reset_revoked` with a fixed reason;
    revoke works for a suspended target so a stale code can be withdrawn.
  - Console and Android admin user lists show only `role = user`, so Owner →
    Admin issuing is API-only for now.
- **ACCOUNT-04 (implemented, migration 021_owner_host_recovery):** adds the
  `auth.mfa_reset` audit action. **(down):** deletes those audit rows and
  restores the CHECK. Implementation notes:
  - `orbitctl owner reset-password` prompts for the Owner username and the new
    password twice (TTY, hidden); `orbitctl owner mfa reset` validates
    `ORBIT_MFA_ENCRYPTION_KEY` against the stored credentials, then asks for
    the Owner username and **current password** (run `reset-password` first
    if both are lost), shows a one-time `otpauth://` URI and requires a code
    from the new authenticator. Neither accepts secrets via argv or env.
  - Both act only on the active Owner (any other username fails without
    changes) and, in one transaction under the Owner-mutation advisory lock,
    bump `auth_revision` and revoke every session, admin session, elevation
    and pending MFA challenge. MFA reset also refuses if `auth_revision`
    changed after the password was checked.
  - Audit: `admin_audit_events.actor_user_id` is a non-null user FK, so there
    is no `system.cli` actor. Actor and target are the Owner;
    `request_id = orbitctl-<random>` and a fixed reason mark the host path
    (`password recovery (host_cli)` under `auth.password_recovered`,
    `owner MFA re-enrollment (host_cli)` under `auth.mfa_reset`).
  - Host CLI resets do not pause inbound shares (that is §3 only) and do not
    touch recovery codes; `recovered_at` and the cooldown follow in
    ACCOUNT-05 for all three paths.
- **ACCOUNT-05 (implemented, migration 022_recovery_protections):**
  `users.recovered_at`, `sessions.revoked_reason` (only `password_reset`),
  notification kinds `password_reset` / `viewer_password_reset` /
  `viewer_password_reset_paused` and the `resumed` grant event. Implementation
  notes:
  - All three password resets (§2, §3, `orbitctl owner reset-password`) apply
    the protections in their own transaction. `orbitctl owner mfa reset` is not
    a password reset and only revokes sessions generically.
  - 401 `SESSION_REVOKED` carries `reason` and `revoked_at` in the error
    object, for both access tokens and `/auth/refresh`. The opaque push is a
    `password_reset` inbox notification to the account itself; its devices
    fetch the inbox, get `SESSION_REVOKED` and show the notice.
  - Sharer notifications carry `subject_user_id` (the recovered friend) and
    the grant as `reference_id`; the App offers stop (DELETE grant) and, for
    `_paused`, resume.
  - The resume endpoint is `POST /sharing/grants/{viewer_id}/resume`, because
    grants are addressed by viewer and the grant JSON has no id. PUT still
    re-activates a paused grant for compatibility.
  - The cooldown blocks every PUT of a grant (also scope changes of an active
    one), not only new grants, so a taken-over account cannot widen sharing;
    DELETE stays available. Account deletion has no endpoint yet; "export"
    is the history read itself.
  - The policy lives in the leaf package `internal/recoveryguard`; services
    pick it up from the repository and fail closed when the lookup fails.
- **ACCOUNT-06 (implemented, migration 023_device_links):**
  `device_link_requests` and the `auth.device_link.approved` audit action.
  Implementation notes:
  - Three endpoints: `POST /auth/device-links` (new device, public),
    `POST /me/device-links/approve` (signed-in device, Bearer) and
    `POST /auth/device-links/claim` (new device, public, polled; 202 while
    pending). The new device gets two secrets: an 80-bit pairing `code` that
    goes into the QR `orbit://device-link?server=&instance_id=&code=` (built
    locally like `orbit://reset`) and a 256-bit `claim_token` that never
    leaves it. A photo of the QR therefore cannot yield a session, and the
    approving device never sees a credential of the new one.
  - TTL 3 minutes for the whole exchange; one approval and one claim per
    request. Only SHA-256 digests are stored; rows are deleted one day after
    expiry.
  - The claim succeeds only while the approving session is live and the
    account is active at the auth revision recorded at approval: logging out
    the approving device, any password reset or a suspension between approval
    and claim makes it fail with the generic `DEVICE_LINK_FAILED`.
  - Approval is blocked by the §5 cooldown, so a freshly recovered (possibly
    taken-over) account cannot multiply its sessions, and is limited per
    account (5 / 15 minutes).
  - The unauthenticated start endpoint is bounded by a server-wide cap of 200
    unexpired, unclaimed requests (ADR 0029); over it, start returns 429 and
    password login is unaffected.
  - The App only opens the approval page for a link whose `instance_id`
    matches the selected server, prefills the code, shows a warning ("only
    approve a device you are holding") and sends nothing until the user
    confirms. Known limitation: a user can still be talked into approving an
    attacker's code (QR-login phishing); the warning text, the short TTL and
    the audit event are the mitigations. The created session is an ordinary
    App session: Console login and admin step-up still need password + MFA.
  - There is still no way to change a password from a session without the
    current password.
  - "Verified in person" marks do not exist yet, so nothing is cleared.
- Existing accounts log in with either username or email for **one release**.
  After login, `username_confirmed = false` makes the app show a one-time
  "confirm or change your username" screen and offers recovery codes.
- **Drop email (one release later):** set `email = NULL` everywhere, then
  drop the column. The down migration recreates a nullable column; data is
  not restored (documented as irreversible data minimization).
- The JSON field is renamed (`email` → `username`) without a discovery flag:
  release/nightly builds already require matching App/Console/Server builds
  (ADR 0028), so no older client talks to a newer server.
- Friend lists showing `@username` and the "now @new (was @old)" hint are
  not part of ACCOUNT-01; they ship with the social API change that exposes
  usernames to friends.

### API summary

| Method | Path | Auth | Notes |
|---|---|---|---|
| POST | `/auth/register` | public (policy) | body `username` replaces `email`; response adds `recovery_codes` |
| POST | `/auth/login` | public | `username` (email accepted one release) |
| POST | `/auth/recover` | public, limited | recovery code |
| POST | `/auth/password-reset` | public, limited | admin-issued code |
| GET | `/me` | Bearer | adds `username`, `username_confirmed`, `recovery_codes_remaining`, `recovery_cooldown_until` |
| POST | `/me/recovery-codes` | Bearer + current password | regenerate |
| PUT | `/me/username` | Bearer + current password | 30-day limit |
| POST/DELETE | `/admin/users/{id}/password-reset-codes` | Owner/Admin, MFA, CSRF, reason | issue / revoke |
| POST | `/sharing-grants/{id}/resume` | Bearer (grant owner) | resume after pause |

New error codes: `RECOVERY_FAILED`, `ACCOUNT_RECOVERY_COOLDOWN`,
`USERNAME_UNAVAILABLE`, `USERNAME_CHANGE_TOO_SOON`.

### Required tests (minimum, per AGENTS.md DoD)

- Username: format/reserved/confusable cases; case-insensitive uniqueness;
  deleted username not reusable; concurrent registration of same name → one
  wins.
- Recovery code: success revokes all sessions (old access/refresh/admin
  rejected); reuse fails; code of user A with username B fails; suspended
  account fails with the same error; limiter engages; no Argon2 before code
  check.
- Admin reset: User cannot issue; Admin cannot target Admin/Owner/self;
  missing MFA/CSRF/reason fails; expired, revoked and second-use codes fail;
  issuing a new code revokes the old one.
- Cooldown: each blocked endpoint returns 403 within 24 h and succeeds after.
- **Paused share:** after an administrator-assisted reset, the account cannot
  read the latest location, history or WS updates of any sharer until that
  sharer resumes — the "revoke means immediately unavailable" acceptance
  applied to this path.
- Migration 018 up/down on a DB with colliding and reserved local parts.
- Logs and audit payloads never contain codes, passwords or usernames.

## Consequences

- No SMTP dependency; email squatting disappears because email is gone.
- Recovery depends on users saving codes or knowing the operator. Users who
  lose both on a server whose operator they cannot reach lose the account —
  acceptable for self-hosted, and stated in the UI.
- Administrators gain a powerful action (issuing reset codes). It is bounded
  by MFA, reason, audit, notification and the inbound-share pause, so it
  cannot be used to silently read anyone's location.
- Older docs and tests that mention email (`docs/16-database-spec.md`,
  `docs/04-api-contract.md`, `orbitctl` prompts, Console login, Android login
  and fixtures) must be updated in ACCOUNT-01.

## Alternatives considered

- **Optional SMTP verification.** Kept possible as a future add-on, but not
  required; it does not help deployments without mail.
- **Bind invitations to an email.** Prevents squatting only in
  `invite_only` and keeps a meaningless unverified email.
- **External OIDC.** Good for operators who already run an identity provider;
  a separate future ADR, compatible with username accounts.
- **Passkeys.** Removes passwords but per-server RP IDs complicate the
  custom-server flow; future work.
- **SMS / CAPTCHA / device attestation.** Rejected: cost, personal data, or
  external dependency, and none stop a human squatter.
