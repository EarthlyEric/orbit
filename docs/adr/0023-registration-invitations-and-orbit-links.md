# ADR 0023 — Registration invitations and `orbit://` links

- Status: Accepted
- Date: 2026-11-27
- Amended by: ADR 0025 (who may create invitations; registration policy is changed in the Console)

## Context

Orbit supports `invite_only`, `open`, and `disabled` registration, but
`invite_only` currently relies on one deployment-wide secret. A shared secret
cannot express who may invite, cannot be revoked individually, and is unsafe
to redistribute.

Android also needs a deterministic first-run path: without a verified server,
the user must finish server setup before login. An invitation may prefill that
setup but must not bypass TLS, discovery, or Instance isolation.

## Decision

### Registration policy

Each Instance has one server-enforced mode:

- `invite_only` (default): registration requires an active invitation.
- `open`: anyone who reaches the HTTPS Instance may register as `user`.
- `disabled`: user registration is unavailable.

`POST /auth/register` always creates `role=user`; an invitation never grants
Owner/Admin, friendship, Place, location, or sharing access. Discovery
advertises the mode for UI selection, but the backend enforces it on every
request.

The old `ORBIT_REGISTRATION_INVITE_CODE` deployment fallback is not a
production path. Registration mode and invitations are owned by PostgreSQL
`server_settings` and migration 015; static invite values remain available
only inside explicit legacy unit-test service fixtures. New links and QR codes
must not use a shared deployment value.

### Invitation authority

Invitation creation uses a per-user `can_invite_users` permission, default
`false`.

- A currently authorized Owner/Admin may set or revoke it through an audited
  server operation.
- The backend rechecks it whenever an invitation is created. A hidden App
  button is not authorization.
- Revocation prevents new invitations but does not reactivate or silently
  alter existing invitations.

### Invitation records

The server stores only a hash of a cryptographically random code. A record is
bound to its Instance and contains creator, creation/expiry times, maximum
uses, use count, and consumed/revoked timestamps.

Codes have at least 128 bits of entropy. The first implementation is one-use,
defaults to 7 days, and caps expiry at 30 days. Consumption and user creation
are one transaction. Expired, consumed, revoked, malformed, wrong-Instance,
and nonexistent codes all produce the same registration-denied response.
Codes, links, passwords, email addresses, and QR payloads are never logged.

### Link and QR payload

Private invitation links and QR codes contain the same exact payload:

```text
orbit://invite?server=https%3A%2F%2Forbit.example.net&instance_id=<uuid>&code=<opaque>
```

Only these fields are accepted:

- `server`: canonical HTTPS Base URL, with no user info or fragment.
- `instance_id`: canonical UUID that must match discovery.
- `code`: opaque, short-lived, one-time registration secret.

For public server discovery, a QR code may instead use the separate
server-setup form (it never grants registration access):

```text
orbit://server?server=https%3A%2F%2Forbit.example.net&instance_id=<uuid>
```

The public form accepts only `server` and `instance_id`; it is still checked
through HTTPS discovery before the profile is trusted. The private form is the
only form that carries an invitation code.

The App clears the code after successful registration or cancellation and
does not persist it in normal profile/cache storage. QR images are generated
locally; Orbit never sends the payload to an external QR service.

Custom schemes may be claimed by another installed app. Therefore codes are
high-entropy, one-time, and short-lived. A future verified HTTPS App Link may
replace the transport without changing the server token model.

### Android flow

1. If there is no verified server, the setup surface cannot be dismissed.
2. `orbit://server` or `orbit://invite` validates the exact payload and
   prefills a local profile; the private code remains memory-only.
3. Normal HTTPS discovery must succeed and its Instance ID must match.
4. The App shows registration for `invite_only`; `open` shows register/login;
   `disabled` shows login only.
5. The code is submitted only to that validated Instance. On success, normal
   login/device registration runs; no sharing is auto-enabled.

### API outline

- Discovery adds `registration_mode: invite_only|open|disabled`.
- `POST /registration-invitations` creates an invitation for an authenticated
  Bearer caller with current permission and returns its code once. The Console
  may use its MFA-backed admin session on the same endpoint; cookie mutations
  require the exact Console Origin and CSRF token.
- `GET /registration-invitations` lists only metadata created by the caller;
  the Console uses its capability-gated admin session.
- `DELETE /registration-invitations/{id}` revokes the caller's invitation;
  Console cookie mutations require Origin/CSRF checks.
- `PUT /admin/users/{id}/invitation-permission` is Owner/Admin authorized,
  audited, and accepts only `can_invite_users`.
- Existing `POST /auth/register` consumes the code transactionally in
  `invite_only` mode.

## Consequences

This is a vertical slice: migration, Go policy/service/storage, REST/OpenAPI,
Android deep-link/registration/QR UI, Console permission controls, docs, and
negative tests must land before dynamic invitations are marked complete.
Until then, deployment registration policy remains authoritative and the App
must not generate links that appear usable.

## Required tests

1. No verified server forces setup; discovery must pass before login/register.
2. Open registration needs no code and still creates only `user`.
3. Invite-only registration atomically consumes one valid code.
4. Wrong-Instance, replayed, expired, revoked, malformed, and unauthorized
   invitations all fail generically without creating a user.
5. Revoking `can_invite_users` takes effect before the next create request.
6. Permission changes are currently authorized and write secret-free audit.
7. Android rejects extra fields, HTTP/downgrade URLs, user info, fragments,
   noncanonical UUIDs, and discovery Instance mismatch.
8. QR generation is local and telemetry/logs contain no payload.
