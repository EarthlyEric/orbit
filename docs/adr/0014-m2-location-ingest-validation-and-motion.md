# ADR 0014: M2 location ingest bounds and bounded motion state

- Status: Accepted
- Date: 2026-11-24

## Context

M2 requires validated latest-location ingestion, device ownership, deduplication,
per-device rate limiting, and server-derived motion/freshness. The product
contracts specify coordinate/speed ranges, a 24-hour precise-location TTL, and
motion thresholds, but leave timestamp skew, speed-accuracy trust, GPS-jump
tolerance, and how to avoid storing M4 history unspecified.

## Decision

1. The server stamps `received_at`. It accepts `recorded_at` only within
   `[received_at - 24h, received_at + 2m]`. A valid sample older than 15 minutes
   may be retained as an explicitly offline latest value; a sample older than
   24 hours is rejected and cannot resurrect expired coordinates.
2. Coordinates and horizontal accuracy are validated against the OpenAPI and
   database bounds. Physical-jump validation runs when both adjacent samples
   have `accuracy_m <= 100`: distance may not exceed
   `120m/s * elapsed + previous_accuracy + current_accuracy`. Coarser samples
   may be stored but cannot qualify motion or speed.
3. A speed pair must be both present or both absent, with `speed_mps` in
   `[0,120]` and `speed_accuracy_mps` in `[0,50]`. It is trusted only when
   `speed_accuracy_mps <= 5`. Moving qualification uses the conservative lower
   bound `speed_mps - speed_accuracy_mps >= 1m/s`; stationary speed uses the
   conservative upper bound `speed_mps + speed_accuracy_mps < 0.7m/s`.
4. Motion state is derived only from accepted, strictly newer samples. Moving
   requires three consecutive trusted moving samples spanning at least 15
   seconds; a gap over 120 seconds resets the window. Stationary requires two
   consecutive trusted low-speed samples spanning at least 30 seconds, or
   adjacent accurate samples (each <=100m accuracy) at least 30 seconds apart
   whose displacement is no larger than their combined accuracy. All other
   cases are `unknown`. At read time stale motion is downgraded to `unknown`,
   and speed is null unless the latest sample is fresh and trusted.
5. The database retains one coordinate row per device, plus bounded counters
   and window timestamps needed for motion qualification. It does not persist
   a coordinate sample history. Dedup retains only device/event IDs and
   timestamps; dedup and precise locations are cleaned after 24 hours.
6. Every non-replay accepted upload is serialized on its registered active
   primary device and limited to one per second in PostgreSQL. A device which
   loses primary status is immediately rejected for further uploads. Replays return the
   original receipt before rate limiting and never overwrite latest state.
   Upload authorization requires an authenticated user and a device owned by
   and active/primary for that user; the HTTP layer must additionally require
   the registered device to match the authenticated session binding.
7. M2 always returns `current_place: null` (or omits it). No Place evaluation,
   coordinate history, or M4/M5 data is introduced by this ADR.

## Consequences

- These limits provide a bounded clock-skew allowance, prevent stale queue
  resurrection, and make drift tests deterministic without logging coordinates.
- Three-sample motion state can be computed without retaining a route/history.
- Device registration must bind the active Android session before location
  upload routes are enabled; a client-supplied device UUID alone is never proof
  of identity.
- Any change to these bounds requires updating this ADR, OpenAPI, Android
  validation, and both REST/WS tests together.
