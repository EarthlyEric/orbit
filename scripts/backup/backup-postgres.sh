#!/usr/bin/env bash
set -euo pipefail
umask 077

source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

execution_mode="${ORBIT_BACKUP_EXECUTION_MODE:-host}"
case "$execution_mode" in
  host)
    env_file="${ORBIT_ENV_FILE:-$ORBIT_BACKUP_REPO_ROOT/.env}"
    compose_file="${ORBIT_COMPOSE_FILE:-$ORBIT_BACKUP_REPO_ROOT/infrastructure/compose.yaml}"
    [[ -f "$env_file" ]] || { echo "ORBIT_ENV_FILE does not exist" >&2; exit 2; }
    [[ -f "$compose_file" ]] || { echo "Compose file does not exist" >&2; exit 2; }
    ;;
  container)
    marker="${ORBIT_BACKUP_VOLUME_MARKER:-/backups/.orbit-backup-volume}"
    [[ -r "$marker" ]] &&
      grep -Fxq 'orbit-backup-volume-v1' "$marker" || {
        echo "Backup volume marker is missing or invalid" >&2
        exit 2
      }
    ;;
  *)
    echo "ORBIT_BACKUP_EXECUTION_MODE must be host or container" >&2
    exit 2
    ;;
esac

backup_dir_setting="$(backup_read_setting ORBIT_BACKUP_DIR || true)"
mount_point="$(backup_read_setting ORBIT_BACKUP_MOUNT_POINT || true)"
recipient="$(backup_read_setting ORBIT_BACKUP_AGE_RECIPIENT || true)"
retention_days="$(backup_read_setting ORBIT_BACKUP_RETENTION_DAYS || true)"
retention_days="${retention_days:-30}"

[[ -n "$backup_dir_setting" ]] || { echo "ORBIT_BACKUP_DIR is required" >&2; exit 2; }
[[ -n "$recipient" ]] || { echo "ORBIT_BACKUP_AGE_RECIPIENT is required" >&2; exit 2; }
[[ "$retention_days" =~ ^[1-9][0-9]{0,2}$ ]] &&
  ((retention_days <= 365)) || {
    echo "ORBIT_BACKUP_RETENTION_DAYS must be an integer from 1 to 365" >&2
  exit 2
}
if [[ "$execution_mode" == container ]]; then
  mount_point=""
fi
backup_dir="$(backup_external_directory "$backup_dir_setting" "$mount_point")"
required_commands=(age sha256sum awk date find mktemp realpath stat mv rm)
if [[ "$execution_mode" == host ]]; then
  required_commands+=(docker)
else
  required_commands+=(pg_dump)
fi
for command in "${required_commands[@]}"; do
  command -v "$command" >/dev/null || {
    echo "Required backup command is unavailable: $command" >&2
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

timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
created_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
archive="$backup_dir/orbit-postgres-$timestamp.dump.age"
manifest="$archive.manifest"
[[ ! -e "$archive" && ! -e "$manifest" ]] || {
  echo "A backup already exists for this UTC timestamp" >&2
  exit 1
}
tmp_archive="$(mktemp "$backup_dir/.orbit-postgres-backup.XXXXXX")"
tmp_manifest=""
committed=false
cleanup() {
  [[ -z "$tmp_archive" ]] || rm -f -- "$tmp_archive"
  [[ -z "$tmp_manifest" ]] || rm -f -- "$tmp_manifest"
  if [[ "$committed" != true ]]; then
    rm -f -- "$archive" "$manifest"
  fi
}
trap cleanup EXIT

set -o pipefail
if [[ "$execution_mode" == container ]]; then
  : "${POSTGRES_DB:?POSTGRES_DB is required in container mode}"
  : "${POSTGRES_USER:?POSTGRES_USER is required in container mode}"
  : "${POSTGRES_PASSWORD:?POSTGRES_PASSWORD is required in container mode}"
  PGPASSWORD="$POSTGRES_PASSWORD" pg_dump \
    --host="${ORBIT_BACKUP_DATABASE_HOST:-db}" \
    --port="${ORBIT_BACKUP_DATABASE_PORT:-5432}" \
    --format=custom --no-owner --no-acl \
    --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" |
    age --encrypt --recipient "$recipient" --output "$tmp_archive"
else
  compose exec -T db sh -ec \
    'exec pg_dump --format=custom --no-owner --no-acl --username="$POSTGRES_USER" --dbname="$POSTGRES_DB"' |
    age --encrypt --recipient "$recipient" --output "$tmp_archive"
fi

bytes="$(stat -c '%s' -- "$tmp_archive")"
((bytes > 0)) || { echo "Encrypted backup output is empty" >&2; exit 1; }
digest="$(sha256sum -- "$tmp_archive" | awk '{print $1}')"
[[ "$digest" =~ ^[a-f0-9]{64}$ ]] || { echo "Could not calculate backup checksum" >&2; exit 1; }
tmp_manifest="$(mktemp "$backup_dir/.orbit-postgres-manifest.XXXXXX")"
{
  printf 'format=orbit-postgres-backup-v1\n'
  printf 'created_at=%s\n' "$created_at"
  printf 'ciphertext_bytes=%s\n' "$bytes"
  printf 'ciphertext_sha256=%s\n' "$digest"
} >"$tmp_manifest"
mv -- "$tmp_archive" "$archive"
tmp_archive=""
mv -- "$tmp_manifest" "$manifest"
tmp_manifest=""
committed=true

while IFS= read -r -d '' expired; do
  rm -f -- "$expired" "$expired.manifest"
done < <(
  find "$backup_dir" -maxdepth 1 -type f \
    -name 'orbit-postgres-*.dump.age' \
    -mmin "+$((retention_days * 1440))" -print0
)

printf 'backup_status=created file=%s ciphertext_bytes=%s sha256=%s\n' \
  "$(basename -- "$archive")" "$bytes" "$digest"
