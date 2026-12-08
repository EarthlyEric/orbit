# ADR 0025 — Registration policy and invitation creators

- Status: Accepted
- Date: 2026-12-08
- Amends: ADR 0023 ("Invitation authority")

## Context

ADR 0023 made invitation creation depend on a per-user `can_invite_users`
flag. In practice the backend also required the caller to be Owner/Admin, and
nobody could set the flag on the Owner, so no account could create an
invitation. The registration mode was also only changeable by editing the
database and restarting the API.

The product owner chose a separate "registration and invitations" section in
the Console:

1. Whether the server is private (invite-only), open, or closed.
2. When private: whether only an allowlist of users, or every active user, may
   create invitations. Owner and Admin can always create them.

## Decision

`server_settings` gains `invitation_creators` (`allowlist` | `all_users`,
default `allowlist`, CHECK-constrained; migration 017). With
`registration_mode`, it forms the **registration policy**.

Invitation creation is allowed only when all of these hold, checked by the Go
backend inside the creating transaction (`FOR SHARE` on the policy row):

- the caller's account is `active`;
- `registration_mode = invite_only` (otherwise `409 REGISTRATION_NOT_INVITE_ONLY`);
- the caller is Owner or Admin, **or** `invitation_creators = all_users`,
  **or** the caller's `can_invite_users = true` (the allowlist).

`GET /me` returns `can_invite_users` as the effective result of that rule. It
is only a UI hint; discovery's `registration_mode` is also only a hint.

`GET/PUT /admin/registration-policy`:

- Read: Owner/Admin with `admin.invitations.manage`.
- Write: `admin.invitations.manage` plus recent MFA (5 minutes); cookie
  sessions need the exact Console Origin and CSRF token. Changing
  `registration_mode` additionally needs `admin.settings.write`, which only
  the Owner has, so an Admin may change who can invite but not whether the
  server is open.
- A 5–250 character reason is required. Each effective change writes one
  `admin.registration_policy.changed` audit row with target type
  `server_settings`; the reason is not returned by the audit API.
- The change applies to the next registration, discovery and invitation
  request without a restart (`DynamicRegistrationPolicy` in the server
  binary). Existing invitations are not revoked by a policy change; they are
  still unusable while the mode is not `invite_only`.

## Consequences

- Owner/Admin can invite immediately after setup; the allowlist flag now
  matters only for ordinary users in `allowlist` mode.
- `open` is a deliberate Owner-only choice: anyone reaching the HTTPS server
  can create a `user` account. It never grants friends, sharing, Places or
  location access.
- Android builds before this change reject a discovery response containing
  `registration_mode`, because their parser has a strict field allowlist.
  Users must update the App together with the server.
- Older static-config deployments (tests, `perfcheck`) keep the config mode
  with `allowlist`.

## Required tests

1. Creator rule table: owner/admin always, user via allowlist or `all_users`,
   suspended users never, nobody outside `invite_only` (unit + PostGIS).
2. Policy update: Admin cannot change the mode; stale MFA, wrong Origin,
   missing/mismatched CSRF, ordinary Bearer, User role and unknown fields are
   rejected; a successful change writes audit and applies without restart.
3. Corrupt or unreadable policy fails closed (`can_invite_users=false`,
   registration denied).
