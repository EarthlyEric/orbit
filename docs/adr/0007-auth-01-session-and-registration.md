# ADR 0007 — AUTH-01 authentication and session baseline

Date: 2026-11-22. Status: accepted for AUTH-01.

## Context and scope

AUTH-01 is the first M1 slice. It adds users, sessions, and devices storage plus
register/login/logout/refresh. It does not initialize an Owner, add device
management endpoints, implement MFA/Console authentication, or claim Android
secure-storage / server-profile isolation; those remain later backlog work.
Public registration must never accept a role and always creates `user`.

## Decisions

- Use Argon2id PHC strings with `m=19456 KiB,t=2,p=1`, 16-byte random salts,
  and 32-byte derived keys. Parsing stored hashes is bounded to prevent a
  corrupted database row from requesting unbounded memory or CPU.
- Access and refresh credentials are independent random 256-bit opaque tokens.
  Only SHA-256 hashes are persisted. Access TTL is 15 minutes; refresh/session
  TTL is 30 days. Every protected request checks current session/user status in
  PostgreSQL, so logout/reuse revocation takes effect immediately. No role or
  Instance ID is accepted from a client as authorization.
- Refresh rotation is transactional. Previously consumed refresh-token hashes
  are retained only until their fixed 30-day session expiry. Reuse revokes the
  session and writes one minimal `refresh_token_reuse` event per session; the
  event contains identifiers and time, never a token or token hash. A daily
  cleanup removes expired sessions and cascades their token history and events.
  Concurrent reuse follows the same fail-closed path.
- Registration defaults to `invite_only`; `open` and `disabled` are also
  supported. The current mode is stored in PostgreSQL `server_settings`, and
  invite-only mode consumes a hash-only, instance-bound invitation in the same
  transaction as user creation. The former environment static-code behavior is
  superseded and remains only in explicit legacy unit-test fixtures. No M1
  Owner or Admin management UI is assumed.
- Login throttling is process-local, keyed by a SHA-256 digest of normalized
  email (not raw email or IP), at five attempts per 15 minutes, and cleared on
  success. This bounds online guessing for one account without trusting
  forwarded headers. It resets on process restart and does not replace
  deployment-level network throttling; multi-replica shared throttling is
  deferred.
- Session `device_id` remains nullable as allowed by the database spec. The
  schema enforces same-user device binding when one is present; AUTH-01 does
  not invent a pre-login device-registration protocol or a `/devices` API.
- Migration 002 is additive and reversible; `down` rolls back one migration
  at a time. It leaves the existing `citext` extension installed, as migration
  001 likewise leaves PostGIS installed.

## Consequences

The access-token format is opaque rather than JWT; OpenAPI is updated to say so.
PostgreSQL is required for authenticated access checks and refresh rotation.
The in-memory throttle is a documented limitation, not a distributed abuse
prevention guarantee. No Console or Android client is changed in AUTH-01.
