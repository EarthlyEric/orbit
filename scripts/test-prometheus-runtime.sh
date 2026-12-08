#!/usr/bin/env bash
set -euo pipefail
umask 077

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/orbit-observability.XXXXXX")"
env_file="$tmp/test.env"
project="orbit-observability-test-$$"
compose_file="$repo_root/infrastructure/compose.yaml"
postgres_image="postgis/postgis:17-3.5"
redis_image="redis:7.4.7-alpine"
api_image="orbit-api:observability-test"
prometheus_image="prom/prometheus:v3.16.0"
client_image="caddy:2.10.2-alpine"
mkdir -p -- "$tmp/backup"
compose_args=(
  docker compose --profile observability --env-file "$env_file"
  -f "$compose_file" --project-name "$project"
)

cleanup() {
  "${compose_args[@]}" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf -- "$tmp"
}
trap cleanup EXIT

for command in docker openssl; do
  command -v "$command" >/dev/null || {
    echo "Required observability runtime test command is unavailable: $command" >&2
    exit 2
  }
done

mfa_key="$(openssl rand -base64 32 | tr -d '\n')"
db_password="$(openssl rand -hex 24)"
vapid_private="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '= \n')"
vapid_public="$(openssl rand -base64 65 | tr '+/' '-_' | tr -d '= \n')"
cat >"$env_file" <<EOF
ORBIT_COMPOSE_PROJECT=$project
ORBIT_SITE=http://localhost
ORBIT_BASE_PATH=
ORBIT_MFA_ENCRYPTION_KEY=$mfa_key
ORBIT_UNIFIEDPUSH_VAPID_PRIVATE_KEY=$vapid_private
ORBIT_API_IMAGE=$api_image
ORBIT_POSTGRES_IMAGE=$postgres_image
ORBIT_REDIS_IMAGE=$redis_image
ORBIT_PROMETHEUS_IMAGE=$prometheus_image
ORBIT_BACKUP_DIR=$tmp/backup
POSTGRES_DB=orbit
POSTGRES_USER=orbit
POSTGRES_PASSWORD=$db_password
EOF
chmod 600 -- "$env_file"
unset mfa_key vapid_private

# The API migration creates the singleton server_settings row with empty
# UnifiedPush public configuration. Seed disposable, syntactically valid
# settings before starting the health-checked API. This is not a provider
# credential or delivery test; live UnifiedPush remains an external boundary.
"${compose_args[@]}" up --build --detach --wait --wait-timeout 180 db redis
"${compose_args[@]}" run --rm --no-deps api >/dev/null 2>&1 || true
docker run --rm --network "${project}_private" \
  --env PGPASSWORD="$db_password" \
  "$postgres_image" \
  psql -h db -U orbit -d orbit -v ON_ERROR_STOP=1 \
  -c "UPDATE server_settings SET console_origin = 'https://metrics-test.invalid', registration_mode = 'disabled', unifiedpush_subscriber = 'https://push.invalid', unifiedpush_vapid_public_key = '$vapid_public' WHERE singleton = true;"
unset vapid_public
"${compose_args[@]}" up --build --detach --wait --wait-timeout 180 api prometheus
unset db_password

api_container="$("${compose_args[@]}" ps --quiet api)"
prometheus_container="$("${compose_args[@]}" ps --quiet prometheus)"
db_container="$("${compose_args[@]}" ps --quiet db)"
redis_container="$("${compose_args[@]}" ps --quiet redis)"
[[ -n "$api_container" && -n "$prometheus_container" &&
  -n "$db_container" && -n "$redis_container" ]] || {
  echo "API or Prometheus container was not created" >&2
  exit 1
}

for container in "$api_container" "$prometheus_container" "$db_container" "$redis_container"; do
  published_ports="$(docker port "$container" 2>/dev/null || true)"
  [[ -z "$published_ports" ]] || {
    echo "Observability runtime test unexpectedly published a host port" >&2
    exit 1
  }
  logging="$(
    docker inspect "$container" \
      --format '{{.HostConfig.LogConfig.Type}}|{{index .HostConfig.LogConfig.Config "max-size"}}|{{index .HostConfig.LogConfig.Config "max-file"}}'
  )"
  [[ "$logging" == 'local|10m|5' ]] || {
    echo "Observability runtime test requires bounded local log rotation" >&2
    exit 1
  }
done

private_network="$(
  docker inspect "$api_container" \
    --format '{{range $name, $network := .NetworkSettings.Networks}}{{$name}}{{end}}'
)"
[[ -n "$private_network" ]] || {
  echo "Could not determine the private Compose network" >&2
  exit 1
}

query_url='http://prometheus:9090/api/v1/query?query=up%7Bjob%3D%22orbit-api%22%7D'
target_up=false
for _ in {1..60}; do
  result="$(
    docker run --rm --network "$private_network" --entrypoint /bin/sh "$client_image" \
      -c 'wget -q -T 3 -O - "$1"' sh "$query_url" 2>/dev/null || true
  )"
  if grep -Fq '"job":"orbit-api"' <<<"$result" &&
    grep -Eq '"value":\[[0-9]+(\.[0-9]+)?,"1"\]' <<<"$result"; then
    target_up=true
    break
  fi
  sleep 1
done

[[ "$target_up" == true ]] || {
  echo "Prometheus did not report the private Orbit API scrape target as up" >&2
  exit 1
}

echo "PASS: private Prometheus scrape up=1; all runtime services have unpublished ports and bounded local logs"
