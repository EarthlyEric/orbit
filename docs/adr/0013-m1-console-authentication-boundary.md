# ADR 0013: M1 Console authentication boundary and Admin MFA enrollment

- Status: Accepted
- Date: 2026-11-23

## Context

M1 RBAC-03 requires Owner/Admin to authenticate to the Console with the same
`users` identity and password hash as Android, requires Console MFA, and denies
ordinary Users. The Console information architecture and the complete
administrative API are M3 scope. The existing M3 admin contract already
describes authentication routes, but the existing system only has Android
bearer sessions.

Owner TOTP enrollment is implemented by RBAC-01. An Admin role may exist without
an MFA credential, and password-only self-enrollment would let anyone holding
an Admin password choose the second factor without Owner approval.

## Decision

1. RBAC-03 implements only the authentication shell: `POST /admin/auth/login`,
   `POST /admin/auth/mfa/verify`, `POST /admin/auth/logout`, and
   `GET /admin/access/me`. No operational dashboard, user/device/backup
   management, location, role-mutation, or other admin data endpoint moves from
   M3 into M1.
2. Admin login uses the existing `users.email` and Argon2id `password_hash`.
   Only active `owner` and `admin` identities may continue to MFA. An active
   `user`, unknown email, bad password, suspended identity, or missing Admin
   MFA credential receives the same generic authentication failure.
3. An Owner can provision an Admin only through the offline interactive
   `orbitctl admin provision` command. The operator must authenticate the
   active Owner with its password and a fresh TOTP code; the target must be an
   active `user` and verify a newly generated TOTP secret before the command
   atomically promotes the account, increments `auth_revision`, revokes its
   existing sessions/challenges, and stores the encrypted MFA credential.
   `orbitctl admin mfa enroll` remains available for an existing active Admin
   whose MFA credential needs initial enrollment. Neither command adds an HTTP
   role-mutation or self-enrollment path. Passwords, TOTP codes, and provisioning
   URIs are never accepted in arguments or environment variables; secret entry
   is hidden and the URI is printed only to the TTY.
4. MFA challenges are short-lived, one-use, attempt-limited, bound to a random
   HttpOnly cookie, and stored only by hash. Successful MFA consumes the TOTP
   time step to prevent replay and creates a separate hashed Console session;
   Android bearer sessions are not reused. Console sessions are bounded by
   absolute and idle expiry, and every request rechecks role, status, and
   `auth_revision`.
5. Console cookies use `Secure`, `HttpOnly` for authentication/challenge
   cookies, `SameSite=Strict`, `Path=/`, and `__Host-` names. A separate
   non-HttpOnly CSRF cookie is paired with a request header for logout.
   Login, MFA verification, and logout require an exact configured HTTPS
   `server_settings.console_origin`; the service does not trust an arbitrary Host or
   forwarded-origin header. Responses are `no-store` and contain no bearer
   token.
6. `/admin/access/me` returns the authenticated role and server-computed
   capability hints for display only. Authorization stays in the backend.
   Role changes invalidate both bearer and Console sessions by revoking
   sessions and incrementing `auth_revision`.

## Consequences

- RBAC-03 may implement the four existing authentication contract paths without
  implementing the M3 operational admin APIs.
- The M1 Console page remains limited to login, MFA challenge, authenticated
  identity display, and logout. M3 owns the management dashboard and data APIs.
- An Admin without enrolled MFA cannot obtain a Console session; an active
  Owner must approve provisioning/enrollment through the TTY command.
- The encryption key remains independent of PostgreSQL and must be configured
  as `ORBIT_MFA_ENCRYPTION_KEY`; the configured Console origin is required for
  secure browser authentication.
