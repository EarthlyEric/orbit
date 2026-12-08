# ADR 0011: Interactive Owner bootstrap and encrypted MFA enrollment

- Status: Accepted
- Date: 2026-11-23

## Context

RBAC-01 requires a one-time interactive `orbitctl owner init`, an enrolled MFA
factor, and exactly one active Owner after initialization. AUTH-01 correctly
creates only `user` accounts and has no bootstrap command. MFA secrets are
system secrets under `docs/09-security-privacy.md` and cannot be stored beside
the user record as plaintext.

## Decision

1. `orbitctl owner init` accepts no password, TOTP code, or MFA secret through
   command arguments or environment variables. It requires an interactive
   terminal, disables password/code echo, generates a random TOTP secret, and
   requires a valid enrollment code before committing the Owner.
2. TOTP enrollment uses a 20-byte random secret, Base32 provisioning URI,
   SHA-1 HMAC, six digits, a 30-second period, and a ±1 time-step validation
   window. The accepted step is stored to prevent accepting the enrollment code
   again during later MFA checks.
3. TOTP secrets are encrypted with AES-256-GCM and per-user ID associated data.
   The independent 32-byte key is supplied as Base64 in
   `ORBIT_MFA_ENCRYPTION_KEY`; it is never generated from a password, stored in
   PostgreSQL, or printed. Operators must store it separately from database
   backups and make the same key available to `orbitctl` and the API.
4. Migration 003 creates a singleton bootstrap-state row, a partial unique index
   permitting at most one active Owner, and deferred database triggers requiring
   exactly one active Owner with an enrolled MFA credential at commit after
   bootstrap. This allows a fresh Instance to have no Owner and permits a future
   atomic transfer while preventing removal, suspension, demotion, or MFA removal
   for the last Owner.
5. The bootstrap transaction takes an advisory lock, creates the Owner and
   encrypted MFA credential, and marks bootstrap initialized atomically.
   Public registration remains unchanged and always creates `user`.
6. Migration 003 may be rolled back only before Owner initialization. Once the
   Owner exists, its down migration refuses to remove the MFA credential or
   last-Owner guards; recovery must preserve the database and MFA key together.

## Consequences

- A new installation must configure `ORBIT_MFA_ENCRYPTION_KEY` before running
  `orbitctl owner init`; missing or invalid key material fails closed.
- Once an enrolled MFA credential exists, the API refuses startup if the key is
  missing or cannot decrypt the stored secret.
- MFA login/verification endpoints, role-management APIs, and Owner transfer
  remain later backlog items; this ADR does not claim them implemented.
- Losing the encryption key makes enrolled MFA credentials unavailable. The
  operator is responsible for secure key backup and rotation planning.
- `migrate down` intentionally fails at migration 003 after bootstrap rather than
  leaving an active Owner without MFA. This guarded rollback is non-destructive.
