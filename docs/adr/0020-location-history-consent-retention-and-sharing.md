# ADR 0020: Location History Consent, Retention, and Sharing

- Status: Accepted; M4 implementation and automated runtime validation passed (2026-11-25).
- Date: 2026-11-25

## Context

M4 adds precise historical location samples and trip playback. A friend relationship or
latest-location grant is not consent to retain or read history. The original database sketch
also allowed persisted trip summaries, which could duplicate sensitive information and survive
sample deletion if cleanup were incomplete. History must remain unavailable to administrators
and must not infer M5 Places.

## Decisions

1. **Explicit per-owner opt-in.** A missing preference row is disabled. The preference default is
   `enabled=false`, `retention_days=30`. Only successfully accepted location ingests after consent
   may write `location_samples`; client request fields cannot enable storage. Disabling history
   deletes samples and trip groups in the same transaction.
2. **Bounded retention.** Owner retention is 1 through the configured server maximum (default 30,
   absolute maximum 90 days). Reads use the current minimum of owner retention and server cap,
   independent of the cleanup schedule. Cleanup runs at startup and every 15 minutes, shortens
   expiry, deletes expired/disabled samples and removes orphan trip groups. A clear operation
   deletes samples/trips without changing the consent preference. Deleted backup copies expire
   only according to the configured backup cycle; user-facing disclosure is required.
3. **Trips are derived, not a second route store.** Trip rows contain only grouping metadata.
   Summary distance/counts and route points are derived from currently retained samples. A gap
   greater than two minutes is marked and is never bridged by distance calculation or UI line
   interpolation. M4 does not query or return Place data.
4. **Every read is policy checked in its own database snapshot.** Self reads bind both viewer and
   owner to the authenticated principal. Friend reads additionally require active viewer/owner,
   accepted and unblocked friendship, current active `can_view_latest` and `can_view_history`,
   owner opt-in, and an active primary device. The same checks run for each route page. Admin or
   Owner role does not bypass these requirements. Missing and denied friend resources have the
   same generic 404 response with no trip/route/coordinate/Place fields.
5. **REST only.** History is not published over WebSocket or exposed in the Admin Console. There
   is no history cache. Pagination/date-range bounds keep each read small.

## Consequences

- The `location_samples` table is the only persistent source of route coordinates; clearing or
  expiring samples cannot leave a duplicate route behind.
- Read-time retention checks protect users if cleanup is delayed. Tests must cover both
  authorization denial/revocation and retention before cleanup.
- Friend history requires an independent `can_view_history` grant in addition to latest access;
  revocation takes effect on the next trip-list or route-page request.
- M5 Place icons/geofences remain out of scope and cannot be inferred from M4 route data.

## Alternatives considered

- **Persist full trip geometry and aggregate fields:** rejected because it duplicates precise
  location data and creates additional deletion/retention paths.
- **Reuse `can_view_latest` for history:** rejected because latest sharing does not imply consent
  to historical movement disclosure.
- **Expose histories to administrators or over WebSocket:** rejected because operational roles
  and realtime delivery do not grant location access; REST gives every page an explicit current
  policy check.

## References

- `docs/03-domain-model.md`
- `docs/09-security-privacy.md`
- `docs/16-database-spec.md`
- `docs/04-api-contract.md`
- `contracts/openapi.yaml`
