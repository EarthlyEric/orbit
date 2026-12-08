# ADR 0010: M1 server-switch isolation boundary for later resources

- Status: Accepted
- Date: 2026-11-23

## Context

M1 `SERVER-02` and `docs/24-custom-servers.md` require Instance-switch isolation,
including CS-04 checks for an unuploaded GPS queue and visible friend Marker.
The current Android app has no GPS queue, WebSocket client, location cache, or
map Marker. `docs/26-location-state-place-overlay.md` schedules the location
pipeline and basic state/Place slot UI in M2, with actual Place evaluation and
map icon wiring in M5.

Adding those product features to M1 would cross the defined milestone boundary.
Claiming CS-04 passed without those resources would falsely accept unimplemented
behavior. The user authorized resolving this conflict by preserving milestone
boundaries and phase-gating the resource-specific acceptance.

## Decision

1. M1 `SERVER-02` acceptance covers resources that exist in M1: server-profile
   identity confirmation, authentication requests and their late-result guards,
   login-page sensitive UI state, and Keystore-backed authentication sessions.
   Auth token records remain scoped by `instance_id`, canonical base URL,
   `user_id`, and `device_id`; a confirmed switch to a different Instance
   requires a fresh login and must fail closed if clearing its prior local
   session fails.
2. CS-04 is **deferred, not waived or passed**. Its queued-location isolation
   and normal Marker cleanup checks become required acceptance for the M2
   location queue/Marker implementation. Place-specific Marker/icon cache and
   permission cleanup remain required with the M5 Place implementation.
3. Any later server-scoped resource must bind to the selected Instance and
   canonical base URL, cancel or clear its old-Instance state on switch, and
   include automated and manual cross-Instance isolation tests in the milestone
   that introduces it. No empty/no-op GPS, WebSocket, cache, or Marker feature
   is added merely to satisfy an M1 test.
4. This decision changes only the timing of CS-04 acceptance. It does not relax
   the no-cross-Instance-data invariant, authorize reuse of credentials, or
   permit an M1 implementation to claim that deferred resources are isolated.

## Consequences

- `docs/12-backlog.md` keeps `SERVER-02` in M1 for current authentication and
  Instance-switch state. CS-04 is recorded as a phase-gated acceptance, not a
  SERVER-02 M1 completion criterion.
- `docs/24-custom-servers.md` continues to require CS-04 when its resources
  exist; `docs/20-test-cases.md` must identify the deferral without reporting a
  pass.
- M2/M5 acceptance must include the deferred CS-04 evidence before shipping
  the corresponding location/Place resource.
