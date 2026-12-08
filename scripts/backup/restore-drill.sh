#!/usr/bin/env bash
set -euo pipefail
umask 077

source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

usage() {
  echo "Usage: restore-drill.sh /absolute/path/to/orbit-postgres-*.dump.age" >&2
  exit 2
}
[[ $# == 1 ]] || usage

env_file="${ORBIT_ENV_FILE:-$ORBIT_BACKUP_REPO_ROOT/.env}"
compose_file="${ORBIT_COMPOSE_FILE:-$ORBIT_BACKUP_REPO_ROOT/infrastructure/compose.yaml}"
[[ -f "$env_file" ]] || { echo "ORBIT_ENV_FILE does not exist" >&2; exit 2; }
[[ -f "$compose_file" ]] || { echo "Compose file does not exist" >&2; exit 2; }

backup_dir_setting="$(backup_read_setting ORBIT_BACKUP_DIR || true)"
mount_point="$(backup_read_setting ORBIT_BACKUP_MOUNT_POINT || true)"
identity_setting="$(backup_read_setting ORBIT_BACKUP_AGE_IDENTITY_FILE || true)"
[[ -n "$backup_dir_setting" ]] || { echo "ORBIT_BACKUP_DIR is required" >&2; exit 2; }
[[ -n "$identity_setting" ]] || { echo "ORBIT_BACKUP_AGE_IDENTITY_FILE is required" >&2; exit 2; }
backup_dir="$(backup_external_directory "$backup_dir_setting" "$mount_point")"
archive="$(realpath -- "$1")"
identity="$(realpath -- "$identity_setting")"
[[ "$(dirname -- "$archive")" == "$backup_dir" ]] || {
  echo "Restore archive must be a direct child of ORBIT_BACKUP_DIR" >&2
  exit 2
}
[[ "$(basename -- "$archive")" =~ ^orbit-postgres-[0-9]{8}T[0-9]{6}Z\.dump\.age$ ]] || {
  echo "Restore archive name is not recognized" >&2
  exit 2
}
[[ -f "$archive" && -r "$identity" ]] || {
  echo "Restore archive or age identity is unavailable" >&2
  exit 2
}
[[ "$identity" != "$backup_dir/"* && "$identity" != "$ORBIT_BACKUP_REPO_ROOT/"* ]] || {
  echo "Age identity must be stored separately from repository and backups" >&2
  exit 2
}
identity_mode="$(stat -c '%a' -- "$identity")"
[[ "$identity_mode" == 400 || "$identity_mode" == 600 ]] || {
  echo "Age identity file permissions must be 400 or 600" >&2
  exit 2
}
restore_owner="$(id -u):$(id -g)"
archive_owner="$(stat -c '%u:%g' -- "$archive")"
identity_owner="$(stat -c '%u:%g' -- "$identity")"
[[ "$archive_owner" == "$restore_owner" && "$identity_owner" == "$restore_owner" ]] || {
  echo "Restore archive and age identity must be owned by the invoking account" >&2
  exit 2
}

manifest="$archive.manifest"
[[ -f "$manifest" && -r "$manifest" ]] || {
  echo "Backup manifest is missing" >&2
  exit 2
}
manifest_value() {
  awk -F= -v key="$1" '
    $1 == key {
      count++
      value = substr($0, index($0, "=") + 1)
    }
    END {
      if (count != 1) exit 1
      print value
    }
  ' "$manifest"
}
format="$(manifest_value format)" || { echo "Invalid backup manifest" >&2; exit 1; }
expected_hash="$(manifest_value ciphertext_sha256)" || { echo "Invalid backup manifest" >&2; exit 1; }
expected_bytes="$(manifest_value ciphertext_bytes)" || { echo "Invalid backup manifest" >&2; exit 1; }
[[ "$format" == orbit-postgres-backup-v1 &&
   "$expected_hash" =~ ^[a-f0-9]{64}$ &&
   "$expected_bytes" =~ ^[1-9][0-9]*$ ]] || {
  echo "Unsupported or malformed backup manifest" >&2
  exit 1
}
actual_hash="$(sha256sum -- "$archive" | awk '{print $1}')"
actual_bytes="$(stat -c '%s' -- "$archive")"
[[ "$actual_hash" == "$expected_hash" && "$actual_bytes" == "$expected_bytes" ]] || {
  echo "Encrypted backup integrity check failed" >&2
  exit 1
}

for command in docker sha256sum awk date mktemp realpath stat grep sleep; do
  command -v "$command" >/dev/null || {
    echo "Required restore command is unavailable: $command" >&2
    exit 2
  }
done

compose() {
  local -a arguments=(
    docker compose --env-file "$env_file" -f "$compose_file"
  )
  local project_name
  project_name="$(backup_read_setting ORBIT_COMPOSE_PROJECT || true)"
  [[ -z "$project_name" ]] || arguments+=(--project-name "$project_name")
  "${arguments[@]}" "$@"
}

tag="$(date -u +%s)-$$"
network="orbit-restore-$tag"
db_container="orbit-restore-db-$tag"
redis_container="orbit-restore-redis-$tag"
api_container="orbit-restore-api-$tag"
restore_env=""
cleanup() {
  docker rm -f "$api_container" "$redis_container" "$db_container" >/dev/null 2>&1 || true
  docker network rm "$network" >/dev/null 2>&1 || true
  [[ -z "$restore_env" ]] || rm -f -- "$restore_env"
}
trap cleanup EXIT

postgres_image="$(backup_read_setting ORBIT_POSTGRES_IMAGE || true)"
postgres_image="${postgres_image:-postgis/postgis:17-3.5}"
redis_image="$(backup_read_setting ORBIT_REDIS_IMAGE || true)"
redis_image="${redis_image:-redis:7.4.7-alpine}"
api_image="$(backup_read_setting ORBIT_API_IMAGE || true)"
api_image="${api_image:-orbit-api:0.4.0-dev}"
backup_image="$(backup_read_setting ORBIT_BACKUP_IMAGE || true)"
backup_image="${backup_image:-orbit-backup-job:0.4.0-dev}"
echo "restore_drill_step=build_api_image"
compose build api
echo "restore_drill_step=create_internal_network"
docker network create --internal "$network" >/dev/null
echo "restore_drill_step=start_disposable_postgres"
docker run --detach --rm --name "$db_container" \
  --network "$network" --network-alias restore-db \
  --env POSTGRES_HOST_AUTH_METHOD=trust \
  --env POSTGRES_DB=postgres --env POSTGRES_USER=orbit_restore \
  "$postgres_image" >/dev/null

ready=false
for _ in {1..60}; do
  if docker exec "$db_container" psql -X -qAt -U orbit_restore \
    -d postgres -c 'SELECT 1' >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
[[ "$ready" == true ]] || { echo "Disposable restore PostgreSQL did not become ready" >&2; exit 1; }
docker exec "$db_container" createdb --maintenance-db=postgres \
  --template=template0 --owner=orbit_restore --username=orbit_restore orbit_restore

ready=false
for _ in {1..60}; do
  if docker run --rm --network "$network" "$postgres_image" \
    pg_isready -q -h restore-db -p 5432 -U orbit_restore -d orbit_restore \
    >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
[[ "$ready" == true ]] || {
  echo "Disposable restore PostgreSQL is not reachable from the isolated restore network" >&2
  exit 1
}

echo "restore_drill_step=decrypt_and_restore_database"
if docker run --rm --read-only --network none --cap-drop ALL --user "$restore_owner" \
  --security-opt no-new-privileges:true --tmpfs /tmp:rw,noexec,nosuid,size=16m \
  --mount "type=bind,source=$identity,target=/run/age/identity,readonly" \
  --mount "type=bind,source=$archive,target=/run/age/archive,readonly" \
  --entrypoint age "$backup_image" \
  --decrypt --identity /run/age/identity /run/age/archive |
  docker run --rm --interactive --network "$network" "$postgres_image" \
    pg_restore --host restore-db --port 5432 --exit-on-error --no-owner --no-acl \
    --username orbit_restore --dbname orbit_restore; then
  :
else
  restore_status=("${PIPESTATUS[@]}")
  printf 'Restore pipeline failed: age_exit=%s pg_restore_exit=%s\n' \
    "${restore_status[0]:-unknown}" "${restore_status[1]:-unknown}" >&2
  echo "The isolated restore failed; temporary containers will be removed" >&2
  exit 1
fi

docker run --detach --rm --name "$redis_container" \
  --network "$network" --network-alias restore-redis \
  "$redis_image" redis-server --save "" --appendonly no >/dev/null

mfa_key="$(backup_read_setting ORBIT_MFA_ENCRYPTION_KEY || true)"
[[ "$mfa_key" =~ ^[A-Za-z0-9+/=]*$ ]] || {
  echo "ORBIT_MFA_ENCRYPTION_KEY has invalid dotenv characters" >&2
  exit 2
}
base_path="$(backup_read_setting ORBIT_BASE_PATH || true)"
[[ "$base_path" == "" || "$base_path" =~ ^(/[A-Za-z0-9_-]+)+$ ]] || {
  echo "ORBIT_BASE_PATH has invalid dotenv characters" >&2
  exit 2
}
restore_env="$(mktemp "${TMPDIR:-/tmp}/orbit-restore-drill-env.XXXXXX")"
chmod 600 -- "$restore_env"
{
  printf 'ORBIT_LISTEN_ADDR=:8080\n'
  printf 'ORBIT_BASE_PATH=%s\n' "$base_path"
  printf 'ORBIT_MFA_ENCRYPTION_KEY=%s\n' "$mfa_key"
  printf 'DATABASE_URL=postgres://orbit_restore@restore-db:5432/orbit_restore?sslmode=disable\n'
  printf 'REDIS_URL=redis://restore-redis:6379/0\n'
} >"$restore_env"
unset mfa_key

echo "restore_drill_step=start_restored_api"
docker run --detach --rm --name "$api_container" \
  --network "$network" --network-alias restore-api \
  --env-file "$restore_env" "$api_image" >/dev/null

health_path="${base_path}/health/ready"
ready=false
for _ in {1..60}; do
  if docker exec "$api_container" wget -q -T 2 -O /dev/null \
    "http://127.0.0.1:8080$health_path"; then
    ready=true
    break
  fi
  sleep 1
done
[[ "$ready" == true ]] || {
  echo "Restored Orbit API did not pass readiness (DB/Redis/migration/MFA-key check)" >&2
  exit 1
}

echo "restore_drill_step=verify_private_location_denial"
unauthorized_path="${base_path}/api/v1/locations/friends/latest"
unauthorized_response="$(
  docker exec "$api_container" sh -c \
    "wget -S -O /dev/null 'http://127.0.0.1:8080$unauthorized_path' 2>&1 || true"
)"
grep -Eq 'HTTP/1\.[01] 401' <<<"$unauthorized_response" || {
  echo "Restored API did not deny unauthenticated friend-location access" >&2
  exit 1
}
schema_version="$(
  docker exec "$db_container" psql -X -qAt -U orbit_restore -d orbit_restore \
    -c 'SELECT COALESCE(MAX(version), 0) FROM schema_migrations'
)"
[[ "$schema_version" =~ ^[1-9][0-9]*$ ]] || {
  echo "Restored schema migration version is missing" >&2
  exit 1
}

printf 'restore_drill=PASS schema_version=%s api_readiness=200 unauthenticated_friend_locations=401\n' \
  "$schema_version"
