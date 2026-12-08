#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
image="${ORBIT_CADDY_TEST_IMAGE:-caddy:2.10.2-alpine}"
config_file="$repo_root/infrastructure/Caddyfile"
adapted_file="$(mktemp)"

cleanup() {
  rm -f -- "$adapted_file"
}
trap cleanup EXIT

docker run --rm --network none \
  --env ORBIT_SITE=https://orbit.example.test \
  --env ORBIT_BASE_PATH= \
  --volume "$config_file:/etc/caddy/Caddyfile:ro" \
  "$image" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null
docker run --rm --network none \
  --env ORBIT_SITE=https://orbit.example.test \
  --env ORBIT_BASE_PATH= \
  --volume "$config_file:/etc/caddy/Caddyfile:ro" \
  "$image" caddy adapt --config /etc/caddy/Caddyfile --adapter caddyfile --pretty \
  >"$adapted_file"

for expected in \
  '"X-Content-Type-Options": [' \
  '"nosniff"' \
  '"Referrer-Policy": [' \
  '"no-referrer"' \
  '"X-Frame-Options": [' \
  '"DENY"' \
  '"Strict-Transport-Security": [' \
  '"max-age=31536000"' \
  '"Permissions-Policy": [' \
  '"geolocation=(), camera=(), microphone=()"' \
  '"Content-Security-Policy": [' \
  "default-src 'self'"
do
  if ! grep -Fq "$expected" "$adapted_file"; then
    echo "Caddy configuration missing security header directive: $expected" >&2
    exit 1
  fi
done

if grep -Eqi 'Access-Control-Allow-(Origin|Credentials|Methods|Headers)' "$adapted_file"; then
  echo "Caddy unexpectedly enabled cross-origin access" >&2
  exit 1
fi

if grep -Fq '/internal/metrics' "$config_file"; then
  echo "Caddy must not publish the internal metrics endpoint" >&2
  exit 1
fi

echo "PASS: Caddy configuration validates; security headers are configured with no permissive CORS"
