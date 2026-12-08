# ADR 0024 — UnifiedPush provider

- Status: Accepted
- Date: 2026-11-27

## Context

Orbit is self-hosted and privacy-sensitive. The in-app Inbox and foreground
WebSocket are server-owned, but a device that is backgrounded or fully closed
may need an external delivery channel. Making FCM the product default would
couple the deployment and Android client to one vendor.

## Decision

Orbit uses UnifiedPush as its only and required external push provider. A
deployment without the PostgreSQL subscriber/public key settings and the
private VAPID secret fails closed during startup; FCM and MQTT are not fallback
providers.

The backend owns notification authorization and persistence. External delivery
is only a wake-up hint:

- payloads contain exactly `{"notification_id":"<uuid>"}`;
- payloads never contain coordinates, Place data, addresses, message bodies,
  access tokens, or personal data;
- the App authenticates to Orbit and refetches the Inbox item after receiving
  the hint;
- Inbox and authenticated WebSocket remain usable when push is unavailable;
- delivery is best effort and must never be described as guaranteed. The
  server-backed delivery queue retries with bounded attempts and expiry, while
  the Inbox remains canonical.

The adapter boundary allows a self-hosted UnifiedPush distributor without
changing the Orbit API, Android domain model, or notification privacy rules.

## Security and operations

- Provider credentials and installation endpoints are server-side secrets;
  they must not be placed in Android source, normal logs, URLs, or notification
  payloads.
- Owner/Admin may see only aggregate provider status and delivery counters,
  never provider credentials or notification content.
- `not_configured` is retained only for fail-closed test/diagnostic snapshots;
  production startup requires configured UnifiedPush credentials.
- Push failure must not change sharing authorization, Place visibility,
  revocation behavior, or SOS semantics.

## Required implementation and tests

The future vertical slice must include:

1. a versioned adapter interface and configuration validation;
2. encrypted/secret-managed provider configuration and installation lifecycle;
3. retry, expiry, deduplication, rate limits, and secret-free audit events;
4. Android UnifiedPush registration, endpoint rotation, unregister and
   registration failure/temp-unavailable state handling;
5. opaque-ID payload tests proving no location/Place leakage;
6. provider-error, revoked-session, authenticated refetch, and delivery ACK
   tests;
7. a live synthetic-device acceptance test that records delivery separately
   from `server_received`.

External provider delivery remains a separate acceptance concern until a real
distributor credential is supplied; no provider delivery PASS is claimed here.

## Implementation checkpoint — 2026-11-27

The first server-side slice is implemented:

- UnifiedPush is Orbit's only and required push provider. The subscriber and both
  VAPID values are required for a deployable Server and are never returned by
  the admin API.
- `backend/internal/push` uses RFC8291/VAPID Web Push through
  `github.com/SherClockHolmes/webpush-go`; it accepts only a recipient ID,
  notification ID, and persisted push subscription source.
- notification persistence remains canonical; SOS and quick-message delivery
  enqueues only an identifier/timing row after the database transaction succeeds.
- the PostgreSQL queue deduplicates by `notification_id`, claims with
  `FOR UPDATE SKIP LOCKED`, retries at most five times with capped backoff,
  expires delivery, and exposes only aggregate `failed_5m`/queue-depth health.
- Android refetches `/notifications` and sends `/notifications/{id}/ack`; the
  ACK never marks the item read and contains no notification content.
- payload tests require exactly the opaque lowercase `notification_id` field and
  reject invalid identifiers.

Subscription persistence, Android UnifiedPush Connector registration/rotation,
retry/expiry/deduplication, and ACK semantics are implemented in software.
Live distributor delivery acceptance remains `BLOCKED_EXTERNAL_PROVIDER` until
real provider credentials and a disposable distributor are available.
