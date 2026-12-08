#!/usr/bin/env bash
# Static check of the default Cloudflare Tunnel deployment overlay (ADR 0026).
# Uses throwaway values only; never connects to Cloudflare.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
infra="$repo_root/infrastructure"

POSTGRES_PASSWORD=test-only ORBIT_CLOUDFLARE_TUNNEL_TOKEN=test-only ORBIT_SITE= ORBIT_BACKUP_DIR=/tmp \
  docker compose -f "$infra/compose.yaml" -f "$infra/compose.tunnel.yaml" config --format json \
  | node -e '
const fail = (m) => { console.error("FAIL: " + m); process.exit(1); };
const cfg = JSON.parse(require("fs").readFileSync(0, "utf8"));
const s = cfg.services;
if (!s.cloudflared) fail("cloudflared service missing");
for (const [name, svc] of Object.entries(s)) {
  if ((svc.ports || []).length) fail(name + " publishes host ports in tunnel mode");
}
const nets = Object.keys(s.cloudflared.networks || {});
if (nets.length !== 1 || nets[0] !== "edge") fail("cloudflared must join only the edge network, got " + nets);
for (const name of ["api", "db", "redis", "console"]) {
  if (Object.keys(s[name].networks || {}).includes("edge")) fail(name + " must not join the edge network");
}
if (s.caddy.environment.ORBIT_SITE !== ":80") fail("caddy must serve plain :80 behind the tunnel");
if (!(s.cloudflared.cap_drop || []).includes("ALL")) fail("cloudflared must drop all capabilities");
if (!/^cloudflare\/cloudflared@sha256:[0-9a-f]{64}$/.test(s.cloudflared.image)) fail("cloudflared image must be digest-pinned");
console.log("PASS: tunnel overlay publishes no host ports; cloudflared is isolated to the edge network");
'
