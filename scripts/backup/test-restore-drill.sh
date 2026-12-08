#!/usr/bin/env bash
set -euo pipefail
umask 077

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/orbit-backup-e2e.XXXXXX")"
env_file="$tmp/test.env"
identity="$tmp/age-identity.txt"
project="orbit-backup-test-$$"
compose_file="$repo_root/infrastructure/compose.yaml"
compose_args=(
  docker compose --env-file "$env_file" -f "$compose_file" --project-name "$project" --profile ops
)

cleanup() {
  "${compose_args[@]}" down --volumes --remove-orphans >/dev/null 2>&1 || true
  rm -rf -- "$tmp"
}
trap cleanup EXIT

for command in docker openssl; do
  command -v "$command" >/dev/null || {
    echo "Required end-to-end backup test command is unavailable: $command" >&2
    exit 2
  }
done

docker build --tag orbit-backup-job:0.4.0-dev \
  --file "$repo_root/infrastructure/backup/Dockerfile" "$repo_root"
test_uid="$(id -u):$(id -g)"
docker run --rm --network none --read-only --cap-drop ALL --user "$test_uid" \
  --security-opt no-new-privileges:true --entrypoint age-keygen \
  --mount "type=bind,source=$tmp,target=/test" \
  orbit-backup-job:0.4.0-dev -o /test/age-identity.txt >/dev/null 2>&1
identity="$tmp/age-identity.txt"
chmod 600 -- "$identity"
recipient="$(docker run --rm --network none --read-only --cap-drop ALL --user "$test_uid" \
  --security-opt no-new-privileges:true --entrypoint age-keygen \
  --mount "type=bind,source=$identity,target=/test/age-identity.txt,readonly" \
  orbit-backup-job:0.4.0-dev -y /test/age-identity.txt)"
mfa_key="$(openssl rand -base64 32 | tr -d '\n')"
db_password="$(openssl rand -hex 24)"
cat >"$env_file" <<EOF
ORBIT_COMPOSE_PROJECT=$project
ORBIT_LISTEN_ADDR=:8080
ORBIT_BASE_PATH=
ORBIT_MFA_ENCRYPTION_KEY=$mfa_key
ORBIT_API_IMAGE=orbit-api:0.4.0-dev
ORBIT_POSTGRES_IMAGE=postgis/postgis:17-3.5
ORBIT_REDIS_IMAGE=redis:7.4.7-alpine
ORBIT_BACKUP_DIR=$tmp/backups
ORBIT_BACKUP_AGE_RECIPIENT=$recipient
ORBIT_BACKUP_AGE_IDENTITY_FILE=$identity
ORBIT_BACKUP_RETENTION_DAYS=30
ORBIT_BACKUP_RESTORE_MAX_AGE_DAYS=35
DATABASE_URL=postgres://orbit:replace-me@localhost:5432/orbit?sslmode=disable
REDIS_URL=redis://localhost:6379/0
POSTGRES_DB=orbit
POSTGRES_USER=orbit
POSTGRES_PASSWORD=$db_password
ORBIT_SITE=http://localhost
EOF
chmod 600 -- "$env_file"
unset mfa_key db_password
export ORBIT_ENV_FILE="$env_file"
mkdir -p "$tmp/backups"
printf 'orbit-backup-volume-v1\n' >"$tmp/backups/.orbit-backup-volume"
chmod 600 "$tmp/backups/.orbit-backup-volume"
if ! "${compose_args[@]}" run --rm --no-deps --user "$test_uid" --entrypoint sh backup-job \
  -c 'grep -Fxq "orbit-backup-volume-v1" /backups/.orbit-backup-volume' \
  >/dev/null; then
  echo "Compose backup bind mount cannot read the generated volume marker" >&2
  exit 1
fi

"${compose_args[@]}" up --build --detach db redis api
api_container="$("${compose_args[@]}" ps --quiet api)"
[[ -n "$api_container" ]] || { echo "Synthetic API container was not created" >&2; exit 1; }
ready=false
for _ in {1..180}; do
  if docker exec "$api_container" wget -q -T 2 -O /dev/null \
    http://127.0.0.1:8080/health/ready; then
    ready=true
    break
  fi
  sleep 1
done
[[ "$ready" == true ]] || { echo "Synthetic Compose stack did not become ready" >&2; exit 1; }

"${compose_args[@]}" run --rm --user "$test_uid" backup-job
mapfile -t archives < <(find "$tmp/backups" -maxdepth 1 -type f -name 'orbit-postgres-*.dump.age' | sort)
[[ "${#archives[@]}" == 1 ]] || { echo "Expected exactly one synthetic backup archive" >&2; exit 1; }
"${compose_args[@]}" down --volumes --remove-orphans >/dev/null
bash "$repo_root/scripts/backup/restore-latest.sh"

echo "PASS: synthetic encrypted PostgreSQL backup, latest-archive selection, isolated restore, migrations, API readiness and location authorization"
