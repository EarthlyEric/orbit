# ADR 0029 — Unauthenticated abuse resistance and push delivery egress

- Status: Accepted
- Date: 2026-12-08
- Related: ADR 0007 (sessions and registration), ADR 0023/0025 (invitations), ADR 0024 (UnifiedPush)

## Context

A security audit on 2026-12-08 found three issues:

1. **Global login lockout.** The in-memory login limiter stored at most 10,000
   per-email buckets and denied every new key once full. Anyone could send
   login attempts for 10,000 distinct addresses in 15 minutes and lock every
   other account out of `/auth/login`, `/admin/auth/login` and Android admin
   step-up.
2. **Registration starving the Argon2 slots.** `POST /auth/register` is
   unauthenticated and had no limit. In `invite_only` mode it hashed the
   password before checking the invitation code, so any non-empty code cost a
   full Argon2id hash. Hashing shares four slots with login verification, so
   registration spam could make logins time out.
3. **SSRF through push endpoints.** A user-supplied UnifiedPush endpoint was only
   required to be `https://`. Delivery used `http.DefaultClient`, which follows
   redirects, honours proxy environment variables and dials any address. Any
   account could make Orbit Server send requests to `db`, `redis`, other
   internal services or link-local metadata addresses.

## Decision

### Login limiter

When the bucket table is full, the limiter evicts a bucket instead of denying.
It evicts the oldest bucket that is not yet saturated, so flooding with fresh
addresses cannot release an account that is already locked. Only when every
bucket is saturated does it evict the oldest one. An attacker then needs
`maxBuckets × maxAttempts` requests (50,000 by default) to earn five more
guesses against one account. The table stays bounded and still stores only
SHA-256 digests.

### Registration

- In `invite_only` mode with the database invitation repository, `Register`
  first calls `InvitationAvailable` (an indexed `EXISTS` query). Unknown,
  revoked, expired or exhausted codes are rejected without hashing.
  `CreateUserWithInvitation` still rechecks and consumes the code under
  `FOR UPDATE`, so the pre-check is advisory and adds no race.
- At most `maxConcurrentRegistrations` (1) registration may hash at a time.
  Others get `ErrRateLimited`, which maps to HTTP 429 `RATE_LIMITED`. Logins
  always keep at least three of the four hash slots.
- The pre-check opens no new enumeration channel: before this change an
  invalid code already returned 403 `REGISTRATION_UNAVAILABLE`.

### Push delivery egress

Push delivery uses `push.NewDeliveryHTTPClient`, which is also the default when
`NewWebPushAdapter` gets a `nil` client:

- The dialer's `Control` hook rejects any destination that is not a public
  unicast address: loopback, RFC 1918, CGNAT, link-local (including
  169.254.169.254), ULA, multicast, documentation, benchmarking and reserved
  ranges, and IPv4-mapped forms of these. The check runs after DNS
  resolution, so DNS rebinding cannot get around it.
- Redirects are not followed, and the proxy from the environment is ignored.
- Dial, TLS, response-header and overall timeouts are set.

## Consequences

- A UnifiedPush distributor (for example a self-hosted ntfy) that is reachable
  only on a private or LAN address cannot receive pushes. The default Compose
  deployment already keeps the API on an `internal: true` network with no
  egress, so this does not change it. Allowing private distributors would need
  an explicit, Owner-configured allowlist, which is out of scope here.
- Under a registration flood, legitimate registrations may get 429 and need to
  retry. Login availability takes priority.
- IP-based limits are still not implemented in the Go service, so per-account
  lockout by a third party remains possible. Operators should add
  Cloudflare/Caddy rate-limit rules on `/api/v1/auth/*`. Adding a trusted
  client-IP dimension (`CF-Connecting-IP` behind the tunnel) is follow-up work.
