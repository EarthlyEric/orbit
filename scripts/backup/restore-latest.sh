#!/usr/bin/env bash
set -euo pipefail
umask 077

source "$(dirname -- "${BASH_SOURCE[0]}")/backup-common.sh"

env_file="${ORBIT_ENV_FILE:-$ORBIT_BACKUP_REPO_ROOT/.env}"
[[ -f "$env_file" ]] || { echo "ORBIT_ENV_FILE does not exist" >&2; exit 2; }

backup_dir_setting="$(backup_read_setting ORBIT_BACKUP_DIR || true)"
mount_point="$(backup_read_setting ORBIT_BACKUP_MOUNT_POINT || true)"
max_age_days="$(backup_read_setting ORBIT_BACKUP_RESTORE_MAX_AGE_DAYS || true)"
max_age_days="${max_age_days:-35}"
[[ -n "$backup_dir_setting" ]] || { echo "ORBIT_BACKUP_DIR is required" >&2; exit 2; }
backup_dir="$(backup_external_directory "$backup_dir_setting" "$mount_point")"
archive="$(backup_latest_archive "$backup_dir")"
backup_require_recent_archive "$archive" "$max_age_days"

exec "$(dirname -- "${BASH_SOURCE[0]}")/restore-drill.sh" "$archive"
