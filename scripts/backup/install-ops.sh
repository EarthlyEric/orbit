#!/usr/bin/env bash
set -euo pipefail

if ((EUID != 0)); then
  echo "Run this entry point as root: sudo make backup-install" >&2
  exit 2
fi

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$repo_root/scripts/backup/backup-common.sh"

systemd_env_file="${ORBIT_BACKUP_SYSTEMD_ENV_FILE:-/etc/orbit/backup.env}"
[[ -f "$systemd_env_file" ]] || {
  echo "Create /etc/orbit/backup.env from infrastructure/systemd/orbit-backup.env.example first" >&2
  exit 2
}

read_systemd_setting() {
  local name="$1"
  awk -v key="$name" '
    index($0, key "=") == 1 {
      count++
      value = substr($0, length(key) + 2)
      sub(/\r$/, "", value)
    }
    END {
      if (count != 1) exit 1
      print value
    }
  ' "$systemd_env_file"
}

systemd_env_mode="$(stat -c '%a' -- "$systemd_env_file")"
[[ "$systemd_env_mode" == 600 || "$systemd_env_mode" == 400 ]] || {
  echo "/etc/orbit/backup.env must be mode 0600 or 0400" >&2
  exit 2
}
[[ "$(stat -c '%u' -- "$systemd_env_file")" == 0 ]] || {
  echo "/etc/orbit/backup.env must be owned by root" >&2
  exit 2
}
install_root="$(read_systemd_setting ORBIT_INSTALL_ROOT)" || {
  echo "ORBIT_INSTALL_ROOT must appear exactly once in /etc/orbit/backup.env" >&2
  exit 2
}
env_file="$(read_systemd_setting ORBIT_ENV_FILE)" || {
  echo "ORBIT_ENV_FILE must appear exactly once in /etc/orbit/backup.env" >&2
  exit 2
}
mount_point="$(read_systemd_setting ORBIT_BACKUP_MOUNT_POINT)" || {
  echo "ORBIT_BACKUP_MOUNT_POINT must appear exactly once in /etc/orbit/backup.env" >&2
  exit 2
}
[[ "$install_root" == "$repo_root" ]] || {
  echo "ORBIT_INSTALL_ROOT must match the installed Orbit release directory" >&2
  exit 2
}
[[ "$install_root" =~ ^/[A-Za-z0-9._/-]+$ ]] || {
  echo "ORBIT_INSTALL_ROOT must be an absolute path without whitespace or shell metacharacters" >&2
  exit 2
}
[[ "$env_file" =~ ^/[A-Za-z0-9._/-]+$ ]] || {
  echo "ORBIT_ENV_FILE must be an absolute path without whitespace or shell metacharacters" >&2
  exit 2
}
[[ -f "$env_file" ]] || { echo "ORBIT_ENV_FILE does not exist" >&2; exit 2; }
env_mode="$(stat -c '%a' -- "$env_file")"
[[ "$env_mode" == 600 || "$env_mode" == 400 ]] || {
  echo "ORBIT_ENV_FILE must be mode 0600 or 0400" >&2
  exit 2
}
[[ "$(stat -c '%u' -- "$env_file")" == 0 ]] || {
  echo "ORBIT_ENV_FILE must be owned by root" >&2
  exit 2
}

export ORBIT_ENV_FILE="$env_file"
configured_mount="$(backup_read_setting ORBIT_BACKUP_MOUNT_POINT || true)"
[[ "$configured_mount" == "$mount_point" ]] || {
  echo "Systemd and Compose backup mount points must match" >&2
  exit 2
}
[[ "$mount_point" == "/mnt/orbit-backups" ]] || {
  echo "The restore unit is sandboxed for /mnt/orbit-backups; use that mount point" >&2
  exit 2
}
backup_dir_setting="$(backup_read_setting ORBIT_BACKUP_DIR || true)"
recipient="$(backup_read_setting ORBIT_BACKUP_AGE_RECIPIENT || true)"
identity_setting="$(backup_read_setting ORBIT_BACKUP_AGE_IDENTITY_FILE || true)"
mfa_key="$(backup_read_setting ORBIT_MFA_ENCRYPTION_KEY || true)"
[[ -n "$recipient" && -n "$identity_setting" && -n "$mfa_key" ]] || {
  echo "Backup recipient, age identity path and MFA encryption key must be configured" >&2
  exit 2
}
unset mfa_key ORBIT_MFA_ENCRYPTION_KEY
[[ "$recipient" == age1* ]] || {
  echo "ORBIT_BACKUP_AGE_RECIPIENT does not look like an age public recipient" >&2
  exit 2
}
backup_dir="$(backup_external_directory "$backup_dir_setting" "$mount_point")"
identity="$(realpath -- "$identity_setting")"
[[ -f "$identity" && -r "$identity" ]] || {
  echo "Age identity file is unavailable" >&2
  exit 2
}
[[ "$identity_setting" == /* ]] || {
  echo "ORBIT_BACKUP_AGE_IDENTITY_FILE must be an absolute path" >&2
  exit 2
}
identity_mode="$(stat -c '%a' -- "$identity")"
[[ "$identity_mode" == 400 || "$identity_mode" == 600 ]] || {
  echo "Age identity must be mode 0400 or 0600" >&2
  exit 2
}
[[ "$(stat -c '%u' -- "$identity")" == 0 ]] || {
  echo "Age identity must be owned by root" >&2
  exit 2
}
[[ "$identity" != "$backup_dir/"* &&
   "$identity" != "$repo_root/"* &&
   "$identity" != "$(realpath -- "$mount_point")/"* ]] || {
  echo "Age identity must be outside the repository and backup filesystem" >&2
  exit 2
}

for command in docker systemctl mountpoint; do
  command -v "$command" >/dev/null || {
    echo "Required ops installation command is unavailable: $command" >&2
    exit 2
  }
done

if systemctl is-enabled --quiet orbit-backup.timer 2>/dev/null; then
  echo "Legacy orbit-backup.timer is enabled; disable it before migrating to the Compose scheduler" >&2
  exit 2
fi

compose_file="$repo_root/infrastructure/compose.yaml"
[[ -f "$compose_file" ]] || { echo "Compose file does not exist" >&2; exit 2; }

install -o root -g root -m 0644 \
  "$repo_root/infrastructure/systemd/orbit-backup-scheduler.service" \
  /etc/systemd/system/orbit-backup-scheduler.service
install -o root -g root -m 0644 \
  "$repo_root/infrastructure/systemd/orbit-restore-drill.service" \
  /etc/systemd/system/orbit-restore-drill.service
install -o root -g root -m 0644 \
  "$repo_root/infrastructure/systemd/orbit-restore-drill.timer" \
  /etc/systemd/system/orbit-restore-drill.timer
systemctl daemon-reload

# This boot service only starts/stops the Compose scheduler; cron in the container
# owns the daily backup schedule, so no host-side daily backup timer is installed.
systemctl enable --now orbit-backup-scheduler.service

# Capture an initial encrypted backup and prove it restores before scheduling monthly drills.
ORBIT_ENV_FILE="$env_file" ORBIT_COMPOSE_FILE="$compose_file" \
  bash "$repo_root/scripts/backup/compose-backup.sh" run
systemctl start orbit-restore-drill.service
systemctl enable --now orbit-restore-drill.timer

echo "PASS: Compose backup scheduler started; initial backup and restore drill passed; monthly timer enabled"
