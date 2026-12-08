# ADR 0009: Android server profiles and fail-closed discovery

- Status: Accepted for M1 SERVER-01
- Date: 2026-11-22

## Context

Orbit accepts only a user-selected self-hosted server. The profile is local
configuration, not server identity or authorization. Discovery is public and
must retain reverse-proxy path prefixes. A stale or replaced `instance_id`
must never silently inherit a previous profile's session.

## Decision

1. Persist profiles only on-device using AndroidX Preferences DataStore
   `androidx.datastore:datastore-preferences:1.3.0` (stable release listed by
   Google's Android Maven metadata on 2026-11-22). This is configuration, not a
   credential store; no password or token is stored in a profile.
2. Canonicalize a user URL once: trim whitespace and trailing `/`, lowercase
   scheme/host, omit default HTTPS port, preserve the explicit raw path prefix.
   Reject non-HTTPS, userinfo, query, fragment, malformed authority, backslash,
   dot segments, duplicate separators, and encoded slash/backslash/dot.
3. Test only the resulting `{base_url}/.well-known/orbit` using platform TLS
   validation, no redirect, 8-second connect/read bounds, `Cache-Control:
   no-store`, bounded JSON, and a cancellable request. No certificate override,
   HTTP downgrade, or backend URL proxy is introduced.
4. A compatible server must return the Orbit discovery contract, including a
   UUID instance ID, product `orbit`, API version 1, `/api/v1`, non-empty
   version, and password auth mode. A saved-but-offline profile stays
   unverified and cannot enable login.
5. If a previously verified canonical URL now returns a different
   `instance_id`, leave the old profile untouched. Show both identities and
   require explicit confirmation to add a separate profile with a new local
   profile ID; never rewrite the old profile or reuse its auth context.
6. Use a profile for login only after the user explicitly selects it (or
   explicitly marked it default). Server switching side effects for active
   network, WebSocket, GPS queue, and cache remain the SERVER-02 scope.

## Consequences

- Server profile records remain local; no Go schema/API or Console feature is
  added.
- Offline profile CRUD is supported, but UI status must not imply a connection
  test succeeded.
- Production shell never falls back to a default Orbit service or insecure
  HTTP. Full active-session switch isolation is not claimed by SERVER-01.
