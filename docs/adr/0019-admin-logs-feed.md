# ADR 0019: Sanitized in-memory Admin log feed

- Status: Accepted
- Date: 2026-11-25

## Context

Orbit Server currently writes structured logs to deployment stdout. Exposing those
raw records through the Admin API could reveal request attributes, private data,
credentials, or future fields that were not designed for Console display.
The application has no durable log database or external log-service adapter.

## Decision

- `GET /admin/logs` requires Owner/Admin capability `admin.logs.read` on every request.
- Only exact allowlisted static messages are translated into fixed event codes.
  The Admin feed contains event ID, event code, level, timestamp, and (only for
  generic request-completion events) bounded elapsed milliseconds.
- Original message text and all arbitrary attributes are never stored in or
  returned by the Admin feed. The normal JSON stdout sink remains deployment-side.
- Retain at most 500 entries in process memory, paginate with decimal cursors,
  and clear the feed on process restart. When no safe sink is installed, return
  `not_configured` with an empty page.
- This feed is a short-lived operational view, not durable structured-log
  retention, alerting, audit storage, or a replacement for OPS-02.

## Consequences

- Admins can inspect a minimal set of operational events without reading raw
  request data or log attributes.
- Operators must configure deployment-side stdout collection and retention for
  durable logs; those functions remain part of OPS-02.
- The API and Console must never add arbitrary message/attribute rendering.
