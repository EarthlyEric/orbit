#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/orbit-backup-schedule-test.XXXXXX")"
cleanup() {
  rm -rf -- "$tmp"
}
trap cleanup EXIT

mkdir -p "$tmp/bin" "$tmp/mounted"
cat >"$tmp/bin/mountpoint" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$#" == 3 && "$1" == "-q" && "$2" == "--" &&
   "$3" == "${ORBIT_EXPECT_MOUNT_POINT:-}" && -d "$3" ]]
MOCK
chmod 700 "$tmp/bin/mountpoint"
export PATH="$tmp/bin:$PATH"
source "$repo_root/scripts/backup/backup-common.sh"

backup_dir="$(ORBIT_EXPECT_MOUNT_POINT="$tmp/mounted" \
  backup_external_directory "$tmp/mounted/orbit" "$tmp/mounted")"
[[ "$(stat -c '%a' "$backup_dir")" == 700 ]]

unmounted="$tmp/not-mounted"
if ORBIT_EXPECT_MOUNT_POINT="$unmounted" \
  backup_external_directory "$unmounted/orbit" "$unmounted" >/dev/null 2>&1; then
  echo "backup path accepted an unmounted filesystem" >&2
  exit 1
fi
[[ ! -e "$unmounted" ]]

outside="$tmp/outside/orbit"
if ORBIT_EXPECT_MOUNT_POINT="$tmp/mounted" \
  backup_external_directory "$outside" "$tmp/mounted" >/dev/null 2>&1; then
  echo "backup path outside the configured mount was accepted" >&2
  exit 1
fi
[[ ! -e "$tmp/outside" ]]

old_archive="$backup_dir/orbit-postgres-20200101T000000Z.dump.age"
latest_archive="$backup_dir/orbit-postgres-20200102T000000Z.dump.age"
: >"$old_archive"
: >"$latest_archive"
created_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
printf 'created_at=%s\n' "$created_at" >"$latest_archive.manifest"
selected="$(backup_latest_archive "$backup_dir")"
[[ "$selected" == "$latest_archive" ]]
backup_require_recent_archive "$selected" 35

printf 'created_at=2000-01-01T00:00:00Z\n' >"$old_archive.manifest"
if backup_require_recent_archive "$old_archive" 35 >/dev/null 2>&1; then
  echo "stale backup passed the restore freshness gate" >&2
  exit 1
fi
printf 'created_at=2099-01-01T00:00:00Z\n' >"$old_archive.manifest"
if backup_require_recent_archive "$old_archive" 35 >/dev/null 2>&1; then
  echo "future-dated backup passed the restore freshness gate" >&2
  exit 1
fi
printf 'created_at=not-a-timestamp\n' >"$old_archive.manifest"
if backup_require_recent_archive "$old_archive" 35 >/dev/null 2>&1; then
  echo "malformed backup timestamp passed the restore freshness gate" >&2
  exit 1
fi
if backup_require_recent_archive "$selected" 0 >/dev/null 2>&1; then
  echo "invalid restore freshness limit was accepted" >&2
  exit 1
fi

systemd_dir="$repo_root/infrastructure/systemd"
grep -Fqx 'OnCalendar=*-*-01 04:00:00 UTC' "$systemd_dir/orbit-restore-drill.timer"
! grep -q 'orbit-backup.service' "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'ExecStartPre=/usr/bin/mountpoint -q ${ORBIT_BACKUP_MOUNT_POINT}' \
  "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'ExecStart=/usr/bin/env bash ${ORBIT_INSTALL_ROOT}/scripts/backup/restore-latest.sh' \
  "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'ReadWritePaths=/mnt/orbit-backups /tmp /run/orbit-restore-drill' \
  "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'Environment=DOCKER_CONFIG=/run/orbit-restore-drill/docker' \
  "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'RuntimeDirectory=orbit-restore-drill' \
  "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'ProtectHome=read-only' "$systemd_dir/orbit-restore-drill.service"
grep -Fqx 'RequiresMountsFor=/mnt/orbit-backups' \
  "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'ProtectHome=read-only' "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'Environment=DOCKER_CONFIG=/run/orbit-backup-scheduler/docker' \
  "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'RuntimeDirectory=orbit-backup-scheduler' \
  "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'ReadWritePaths=/mnt/orbit-backups /tmp /run/orbit-backup-scheduler' \
  "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'ExecStart=/usr/bin/env bash ${ORBIT_INSTALL_ROOT}/scripts/backup/compose-backup.sh up' \
  "$systemd_dir/orbit-backup-scheduler.service"
grep -Fqx 'ExecStop=/usr/bin/env bash ${ORBIT_INSTALL_ROOT}/scripts/backup/compose-backup.sh down' \
  "$systemd_dir/orbit-backup-scheduler.service"
if grep -Eq '^(AGE-SECRET-KEY-|ORBIT_MFA_ENCRYPTION_KEY=)' \
  "$systemd_dir/orbit-backup.env.example"; then
  echo "systemd env example must not contain private or MFA encryption keys" >&2
  exit 1
fi
grep -Fqx '15 2 * * * /opt/orbit/scripts/backup/backup-postgres.sh >>/proc/1/fd/1 2>>/proc/1/fd/2' \
  "$repo_root/infrastructure/backup/root.crontab"
grep -Fq 'create_host_path: false' "$repo_root/infrastructure/compose.yaml"
! grep -q '/var/run/docker.sock' "$repo_root/infrastructure/compose.yaml"
grep -Fq 'backup-scheduler' "$repo_root/infrastructure/compose.yaml"
backup_template="$(sed -n '/^x-orbit-backup-job:/,/^services:/p' \
  "$repo_root/infrastructure/compose.yaml")"
if grep -Eq 'ORBIT_BACKUP_AGE_IDENTITY_FILE|ORBIT_MFA_ENCRYPTION_KEY|docker.sock' \
  <<<"$backup_template"; then
  echo "daily backup Compose service must not receive private keys or Docker socket" >&2
  exit 1
fi
grep -Fq -- '--network none --cap-drop ALL' \
  "$repo_root/scripts/backup/restore-drill.sh"
grep -Fq -- '--user "$restore_owner"' \
  "$repo_root/scripts/backup/restore-drill.sh"
grep -Fq 'target=/run/age/identity,readonly' \
  "$repo_root/scripts/backup/restore-drill.sh"
grep -Fq 'target=/run/age/archive,readonly' \
  "$repo_root/scripts/backup/restore-drill.sh"
grep -Fq 'systemctl enable --now orbit-backup-scheduler.service' \
  "$repo_root/scripts/backup/install-ops.sh"
grep -Fq 'initial backup and restore drill passed; monthly timer enabled' \
  "$repo_root/scripts/backup/install-ops.sh"
if grep -Fq 'production backup and restore drill passed' \
  "$repo_root/scripts/backup/install-ops.sh"; then
  echo "installer output must not label synthetic/local runs as production" >&2
  exit 1
fi
[[ ! -e "$systemd_dir/orbit-backup.service" && ! -e "$systemd_dir/orbit-backup.timer" ]]
grep -Fq 'sudo make backup-install' "$repo_root/scripts/backup/install-ops.sh"

echo "PASS: backup mount/freshness guards, Compose scheduler and monthly restore timer contract"
