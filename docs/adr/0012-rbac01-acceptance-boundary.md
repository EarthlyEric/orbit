# ADR 0012: RBAC-01 bootstrap acceptance boundary

- Status: Accepted
- Date: 2026-11-23

## Context

`docs/12-backlog.md` orders RBAC-01 before Console authentication and App
step-up. RBAC-01 introduces the fixed `user` registration role, one-time Owner
initialization, MFA enrollment, and the last-active-Owner invariant.
`docs/25-rbac-access.md` also described User denial from Console and management
APIs as RBAC-01 acceptance, although those endpoints are not implemented and
belong to later RBAC/ADMIN backlog items.

## Decision

1. RBAC-01 acceptance covers registration's server-assigned `user` role,
   interactive one-time Owner bootstrap with TOTP enrollment, encrypted secret
   storage, exactly one active Owner with MFA, and refusal to remove, suspend,
   demote that Owner or remove its MFA.
2. User denial from Console login is a mandatory RBAC-03/ADMIN-01 gate; denial
   from App management endpoints is a mandatory RBAC-04/ADMIN-01 gate. Those
   tests are performed when the corresponding routes exist. No route is added
   early solely to return 403; before implementation, unimplemented routes may
   return 404 and are not evidence of the later authorization gate.
3. This boundary follows M1's numbered backlog order; it does not waive any
   security requirement or mark later work complete.

## Consequences

- RBAC-01 may pass without claiming Console authentication, MFA login, role
  management, Owner transfer, App step-up, or Admin APIs.
- Later RBAC-03/04 and ADMIN-01 must include negative authorization tests for
  User accounts and update their contracts and progress records.
