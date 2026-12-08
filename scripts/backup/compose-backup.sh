#!/usr/bin/env bash
set -euo pipefail

source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

action="${1:-run}"
case "$action" in
  run|up|down) ;;
  *)
    echo "Usage: compose-backup.sh {run|up|down}" >&2
    exit 2
    ;;
esac

env_file="${ORBIT_ENV_FILE:-$ORBIT_BACKUP_REPO_ROOT/.env}"
compose_file="${ORBIT_COMPOSE_FILE:-$ORBIT_BACKUP_REPO_ROOT/infrastructure/compose.yaml}"
[[ -f "$env_file" ]] || { echo "ORBIT_ENV_FILE does not exist" >&2; exit 2; }
[[ -f "$compose_file" ]] || { echo "Compose file does not exist" >&2; exit 2; }

export ORBIT_ENV_FILE="$env_file"
compose_args=(docker compose --env-file "$env_file" -f "$compose_file" --profile ops)
project_name="$(backup_read_setting ORBIT_COMPOSE_PROJECT || true)"
[[ -z "$project_name" ]] || compose_args+=(--project-name "$project_name")
if [[ "$action" == down ]]; then
  "${compose_args[@]}" stop backup-scheduler
  exit 0
fi

backup_dir_setting="$(backup_read_setting ORBIT_BACKUP_DIR || true)"
mount_point="$(backup_read_setting ORBIT_BACKUP_MOUNT_POINT || true)"
recipient="$(backup_read_setting ORBIT_BACKUP_AGE_RECIPIENT || true)"
[[ -n "$backup_dir_setting" ]] || { echo "ORBIT_BACKUP_DIR is required" >&2; exit 2; }
[[ -n "$recipient" ]] || { echo "ORBIT_BACKUP_AGE_RECIPIENT is required" >&2; exit 2; }

backup_dir="$(backup_external_directory "$backup_dir_setting" "$mount_point")"
marker="$backup_dir/.orbit-backup-volume"
if [[ -e "$marker" ]]; then
  grep -Fxq 'orbit-backup-volume-v1' "$marker" || {
    echo "Backup volume marker exists but is invalid" >&2
    exit 1
  }
else
  tmp_marker="$(mktemp "$backup_dir/.orbit-backup-volume.XXXXXX")"
  trap 'rm -f -- "${tmp_marker:-}"' EXIT
  printf 'orbit-backup-volume-v1\n' >"$tmp_marker"
  chmod 600 -- "$tmp_marker"
  mv -- "$tmp_marker" "$marker"
  tmp_marker=""
fi

export ORBIT_BACKUP_DIR="$backup_dir"

case "$action" in
  run)
    "${compose_args[@]}" config --quiet
    "${compose_args[@]}" run --rm backup-job
    ;;
  up)
    "${compose_args[@]}" config --quiet
    "${compose_args[@]}" up -d --build backup-scheduler
    ;;
esac
