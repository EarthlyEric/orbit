#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
image="${ORBIT_PROMETHEUS_IMAGE:-prom/prometheus:v3.16.0}"
config_dir="$repo_root/infrastructure/prometheus"

docker run --rm --network none \
  --entrypoint promtool \
  --volume "$config_dir:/etc/prometheus:ro" \
  "$image" check config /etc/prometheus/prometheus.yml

docker run --rm --network none \
  --entrypoint promtool \
  --volume "$config_dir:/etc/prometheus:ro" \
  "$image" check rules /etc/prometheus/alerts.yml

echo "PASS: Prometheus scrape configuration and alert rules validate"
