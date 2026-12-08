#!/usr/bin/env bash
set -euo pipefail

marker="${ORBIT_BACKUP_VOLUME_MARKER:-/backups/.orbit-backup-volume}"
[[ -r "$marker" ]] &&
  grep -Fxq 'orbit-backup-volume-v1' "$marker" || {
    echo "Backup volume marker is missing or invalid" >&2
    exit 2
  }
[[ -n "${ORBIT_BACKUP_AGE_RECIPIENT:-}" ]] || {
  echo "ORBIT_BACKUP_AGE_RECIPIENT is required" >&2
  exit 2
}
[[ -n "${POSTGRES_PASSWORD:-}" ]] || {
  echo "POSTGRES_PASSWORD is required" >&2
  exit 2
}

exec "$@"
