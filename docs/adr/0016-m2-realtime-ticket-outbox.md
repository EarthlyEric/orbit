# ADR 0016: M2 session-bound WebSocket and metadata-only outbox

- Status: Accepted
- Date: 2026-11-24

## Context

M2 requires a one-use WebSocket ticket, authenticated fixed-channel subscription,
heartbeat, cross-worker location/revocation events, and immediate authorization
rechecks. PostgreSQL is authoritative; Redis is only a rebuildable notification
transport. The existing HTTP server has finite request timeouts that cannot be
applied to long-lived upgraded connections.

## Decisions

1. `POST /realtime/ticket` requires the ordinary Bearer session. It creates a
   cryptographically random opaque ticket whose SHA-256 hash alone is stored;
   expiry is at most 30 seconds and the record binds user, session,
   `auth_revision`, and `server_instance.instance_id`. Consume is atomic and
   one-use. Logout, role revision, session expiry/revocation, or a different
   Instance makes consumption or subsequent connection checks fail.
2. `GET /api/v1/ws` rejects query parameters and browser `Origin` headers. The
   Android client sends the ticket only in the first bounded JSON `auth` frame;
   no location event is written before successful ticket consumption. Only
   `friends.latest` is accepted. Client `ping` gets a `pong`; native WebSocket
   ping/pong frames and read/write deadlines also bound idle connections.
3. A single writer owns each socket; each outbound queue is bounded. A slow
   consumer is disconnected and recovers through the authoritative REST
   snapshot. No arbitrary user/channel subscription or history query is allowed.
4. Accepted latest-location writes and sharing revocations append an outbox row
   in the same PostgreSQL transaction. Rows contain only event UUID, event kind,
   owner/viewer IDs, revision, and timestamps—never coordinates, battery,
   tokens, or payload JSON. A worker claims rows with a lease and publishes
   metadata to Redis Pub/Sub on an Instance-namespaced channel. Delivery is
   at-least-once; `event_id` deduplicates and lost notifications recover by REST.
5. Before every `location.updated` send, the server validates the connected
   session and queries the viewer's current friend locations through the same
   PostgreSQL policy path as REST, selecting only the event owner. If current
   authorization is absent, nothing is sent. `sharing.revoked` is targeted to
   the viewer, contains no coordinates, and the client clears the owner marker.
   A grant/revision change is never trusted from Redis as authorization.
6. Use `github.com/coder/websocket` v1.8.15, pinned in `go.mod`/`go.sum`; the
   WebSocket handler enforces per-message size/deadlines. The HTTP server retains
   `ReadHeaderTimeout` and `IdleTimeout`; upgraded-socket read/write deadlines
   are controlled by the WebSocket handler instead of global request
   `ReadTimeout`/`WriteTimeout`.

## Consequences

- REST remains the source of truth and works if Redis is unavailable; the
  metadata outbox retries publication without leaking precise location.
- Multi-worker fanout is safe against stale grants because every send rechecks
  current session, device, friendship, and sharing policy.
- M2 implements only `friends.latest`. Notifications, presence, history, and
  Place determination remain outside this ADR; `current_place` stays null until
  M5.
- The integration Compose stack needs isolated PostgreSQL/PostGIS and Redis;
  production/serving Compose projects are not reused for destructive tests.
