# ADR 0026 — Cloudflare Tunnel as the default deployment edge

- Status: Accepted
- Date: 2026-12-08
- Amends: DEC-006 / ADR-0001 ("Docker Compose + Caddy"; "TLS 由 Caddy 管理")

## Context

The product owner asked for Cloudflare Tunnel to become part of the default
deployment. Until now the only documented path published Caddy on host ports
80/443 and let it obtain an ACME certificate. That requires a public IP,
inbound firewall rules and working port 80 for the HTTP-01 challenge, which
many self-hosters (home servers, CGNAT, residential ISPs) do not have.
Cloudflare Tunnel was already used for every public acceptance run
(SERVER-01/03, RBAC-03, the 2026-11-27 public-origin smoke test) with a pinned
`cloudflared` digest, so the request path is known to work end to end,
including WebSockets.

## Decision

1. **Default**: `infrastructure/compose.tunnel.yaml` is layered over
   `infrastructure/compose.yaml`. It adds a `cloudflared` service running a
   remotely managed tunnel (`ORBIT_CLOUDFLARE_TUNNEL_TOKEN`), and removes
   Caddy's host ports with `!reset []`. The host publishes **no** inbound
   ports. Public TLS is terminated at Cloudflare's edge.
2. **Caddy stays in the chain** and keeps owning routing, the readiness 404,
   the console prefix and all security headers (HSTS, CSP, etc.). Behind the
   tunnel it serves plain HTTP on `:80` (`ORBIT_SITE` defaults to `:80` in the
   overlay); the public hostname is configured in Cloudflare as
   `http://caddy:80`.
3. **Network isolation**: `cloudflared` joins only the Compose `edge` network.
   It can reach Caddy but not the `internal: true` `private` network with API,
   PostgreSQL and Redis. `scripts/test-tunnel-compose.sh` (CI and
   `make security-test`) asserts this, the absence of published ports, the
   digest pin and `cap_drop: [ALL]`.
4. **Direct-TLS mode is kept** as the documented alternative: running
   `compose.yaml` alone is unchanged (Caddy on 80/443 with automatic ACME).
   CI and `make dev` keep using `compose.yaml` alone, so local development and
   the existing smoke tests are not affected.
5. The `cloudflared` image is pinned by digest (the one used in the earlier
   acceptance runs) and overridable with `ORBIT_CLOUDFLARED_IMAGE`; operators
   must keep a digest pin.

## Consequences

- **Privacy trade-off (must be disclosed)**: Cloudflare decrypts traffic at its
  edge, so it can observe request contents in transit, including credentials,
  access/refresh tokens, realtime tickets and location coordinates. Orbit's
  authorization is unaffected (every check still runs in the Go service), but
  the operator adds Cloudflare as a data processor. `DEPLOY.md` states this at
  the top and offers direct-TLS mode for deployments that cannot accept it.
  Cloudflare is not used for Orbit authentication, Access policies or caching
  of API responses.
- Cloudflare features that rewrite HTML (Rocket Loader, Web Analytics
  auto-injection) break the Console CSP; Bot Fight Mode / JS challenges break
  Android API calls. `DEPLOY.md` lists the required zone settings. These are
  operator settings in Cloudflare and cannot be verified by this repository.
- WebSocket control pings every 25 s (docs/05) are well inside Cloudflare's
  100 s idle timeout.
- The backend does not read client IP, `X-Forwarded-*` or `r.TLS`, so no trusted
  proxy configuration is needed; cookie `Secure` and Origin checks rely on the
  configured `console_origin`, which is still the public `https://` origin.
- Anyone who can reach the host on the edge network bypasses Cloudflare. In
  tunnel mode no port is published, so this is limited to the host itself.

## Verification boundary

`scripts/test-tunnel-compose.sh` is a static Compose check. It does not
contact Cloudflare. A production tunnel, zone settings and the privacy notice
to users remain operator acceptance items; OPS-01 is not closed by this ADR.
