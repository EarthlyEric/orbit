#!/bin/sh
# Only run against the dedicated disposable M0 acceptance deployment.
set -eu
project=orbit-m0-check
env_file=${1:?Pass the private M0 test env file path}
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
compose() {
    docker compose -p "$project" --env-file "$env_file" -f "$repo/infrastructure/compose.yaml" "$@"
}
compose exec -T api wget -qO- http://127.0.0.1:8080/orbit/health/ready
trap 'compose start redis >/dev/null' EXIT
compose stop redis
result=$(compose exec -T api sh -c 'wget -S -O- http://127.0.0.1:8080/orbit/health/ready 2>&1' || true)
printf '%s\n' "$result"
printf '%s\n' "$result" | grep -q '503'
compose start redis
compose up -d --wait --pull never
compose exec -T api wget -qO- http://127.0.0.1:8080/orbit/health/ready
printf '\nPASS: internal readiness 200 -> Redis failure 503 -> recovered 200\n'
