# ADR 0015: M2 session-bound Android device identity

- Status: Accepted
- Date: 2026-11-24

## Context

M2 location ingestion must identify an active registered device and bind that
device to the authenticated session. Existing M1 access sessions are initially
created without `device_id`; the device table uses server-side ownership and its
identifier must not become a credential. The Android installation identifier is
local and must not be reused as a cross-Instance tracking identifier.

## Decision

1. Android derives a stable opaque device UUID from a domain-separated SHA-256
   digest of the Instance ID, canonical server base URL, authenticated account
   ID, and local installation UUID. It sets UUID version/variant bits and sends
   only the derived UUID to that Instance. The raw installation UUID is not
   uploaded. Different users, base URLs, or Instances derive different IDs.
2. `POST /devices` accepts that requested `device_id` with Android name,
   platform, and app version. The ID is only a locator, never authentication.
   The server derives `user_id` from the bearer principal, validates the active
   session/user, and transactionally creates or idempotently updates a device
   owned by that user while binding the current session to it.
3. A device ID owned by another account, a revoked device, or an already-bound
   session attempting to bind a different device is rejected. Re-registration
   does not silently reactivate a revoked device; a fresh installation identity
   is required. An active same-owner/same-ID registration is idempotent.
4. Android registers the device after login and during authenticated session
   restore before location upload is available. A registration failure prevents
   the app from claiming location upload readiness; existing M1 credentials are
   not sent to another Instance.
5. Location upload carries a device ID only for consistency checking; the HTTP
   handler requires it to equal the authenticated session's device ID, and the
   repository independently checks active device ownership/status and that the
   device is currently primary. Losing primary status rejects subsequent uploads.
   Every location read still performs current owner/device/friendship/sharing checks.
6. Device revocation invalidates all sessions bound to that device, revokes
   device-bound elevations, deletes latest coordinates and dedup metadata, and
   immediately stops subsequent upload/read access. Revoked device history is
   never retained because M2 has no location history.

## Consequences

- The client may choose a stable device locator, but it cannot choose or assert
  an owner; all ownership derives from the authenticated principal.
- Device identifiers cannot correlate the same installation across Instances
  or accounts. Queues and caches must still be separately keyed by the complete
  AuthScope and canceled/cleared on Instance switch.
- Device registration is required before enabling the M2 location uploader.
- Update OpenAPI, Android secure-auth tests, device ownership/foreign-ID tests,
  cross-Instance queue tests, and device revocation/location deletion tests
  together if this binding changes.
