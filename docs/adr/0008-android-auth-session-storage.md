# ADR 0008: Android authentication session storage

- Status: Accepted for M1 AUTH-02
- Date: 2026-11-22

## Context

AUTH-02 adds Android login/logout and an explicit expired-session state. Access
and refresh tokens are opaque secrets. They must not be stored in plaintext,
logged, backed up, or reused across self-hosted Instances. The existing
`TokenPair` contract intentionally does not contain a user ID, while the
existing `GET /api/v1/me` contract returns the authenticated profile needed to
partition local credentials by `user_id`.

## Decision

1. Implement the already-contracted `GET /api/v1/me` as the authenticated
   profile lookup needed by Android; do not add device-management endpoints.
2. Encrypt the access token, refresh token, and local expiry metadata with an
   AES-256-GCM key held by Android Keystore. Persist only ciphertext in
   app-private preferences. Exclude this storage from backup and delete the
   scoped record on logout or confirmed session expiry.
3. Partition token records by `instance_id`, canonical base URL, authenticated
   `user_id`, and a random app-installation `device_id`. Keep only an encrypted
   active-user pointer per Instance/base URL/device so a cold start can locate
   the user-scoped record without storing email or credentials.
4. Android receives an explicit server context from the server-profile layer;
   there is no hard-coded production server, default account, or mock profile.
   Until SERVER-01 supplies that context, login remains unavailable in the
   production shell and must be visibly described as requiring a configured
   server.
5. Use platform TLS validation, reject non-HTTPS URLs and all redirects, and
   bound connect/read timeouts. No custom trust manager or certificate
   override is permitted.
6. Refresh only through the server's rotation endpoint. A confirmed 401 on
   refresh clears the local session and yields `SessionExpired`; transient
   network failure preserves ciphertext and reports an offline/error state.
   Logout attempts to clear both the encrypted session and active-user pointer;
   the UI reports local secrets cleared only when both deletions are confirmed.
   If local deletion fails, surface a secure-storage error rather than claiming
   success. If offline, the UI must not claim the server-side session was
   revoked.

## Consequences

- `/me` is implemented as a small backend prerequisite of AUTH-02 and must
  remain synchronized with OpenAPI, tests, and API documentation.
- The server remains authoritative for all token validity and role checks.
- The generated installation ID is a client partition key only; it does not
  establish server identity or authorize a session.
- HTTP local-development exceptions and server profile CRUD remain in
  SERVER-01/SERVER-03; this decision does not relax production HTTPS.
