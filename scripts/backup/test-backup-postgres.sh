#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
tmp="$(mktemp -d "${TMPDIR:-/tmp}/orbit-backup-mock.XXXXXX")"
cleanup() {
  rm -rf -- "$tmp"
}
trap cleanup EXIT
mkdir -p "$tmp/bin"
cat >"$tmp/bin/docker" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == *"exec -T db"* ]] || exit 2
printf 'PGDMP-synthetic-dump'
MOCK
cat >"$tmp/bin/age" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
output=""
while (($#)); do
  case "$1" in
    --output|-o) output="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[[ -n "$output" ]]
{
  printf 'AGE-TEST-ENVELOPE\n'
  cat
} >"$output"
MOCK
cat >"$tmp/bin/pg_dump" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ "$*" == *"--format=custom"* && "$*" == *"--dbname="* ]]
printf 'PGDMP-synthetic-container-dump'
MOCK
cat >"$tmp/bin/mountpoint" <<'MOCK'
#!/usr/bin/env bash
exit 1
MOCK
chmod 700 "$tmp/bin/docker" "$tmp/bin/age" "$tmp/bin/pg_dump" "$tmp/bin/mountpoint"
mkdir -p "$tmp/backups"
cat >"$tmp/test.env" <<EOF
ORBIT_BACKUP_DIR=$tmp/backups
ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient
ORBIT_BACKUP_RETENTION_DAYS=1
EOF

PATH="$tmp/bin:$PATH" ORBIT_ENV_FILE="$tmp/test.env" \
  bash "$repo_root/scripts/backup/backup-postgres.sh"

mapfile -t archives < <(find "$tmp/backups" -maxdepth 1 -type f -name 'orbit-postgres-*.dump.age')
[[ "${#archives[@]}" == 1 ]]
archive="${archives[0]}"
manifest="$archive.manifest"
[[ -f "$manifest" && "$(stat -c '%a' "$archive")" == 600 ]]
grep -Fxq 'format=orbit-postgres-backup-v1' "$manifest"
grep -Eq '^ciphertext_sha256=[a-f0-9]{64}$' "$manifest"
grep -Eq '^ciphertext_bytes=[1-9][0-9]*$' "$manifest"
grep -q '^AGE-TEST-ENVELOPE$' "$archive"
grep -q 'PGDMP-synthetic-dump' "$archive"

touch -d '2 days ago' "$archive" "$manifest"
sleep 1
PATH="$tmp/bin:$PATH" ORBIT_ENV_FILE="$tmp/test.env" \
  bash "$repo_root/scripts/backup/backup-postgres.sh"
[[ "$(find "$tmp/backups" -maxdepth 1 -type f -name 'orbit-postgres-*.dump.age' | wc -l)" == 1 ]]

cat >"$tmp/unsafe.env" <<EOF
ORBIT_BACKUP_DIR=$repo_root/.orbit-backup-unsafe-test
ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient
EOF
if PATH="$tmp/bin:$PATH" ORBIT_ENV_FILE="$tmp/unsafe.env" \
  bash "$repo_root/scripts/backup/backup-postgres.sh" >/dev/null 2>&1; then
  echo "backup accepted a repository-local output directory" >&2
  exit 1
fi
[[ ! -e "$repo_root/.orbit-backup-unsafe-test" ]]

cat >"$tmp/missing-mount.env" <<EOF
ORBIT_BACKUP_DIR=$tmp/unmounted/orbit
ORBIT_BACKUP_MOUNT_POINT=$tmp/unmounted
ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient
EOF
if PATH="$tmp/bin:$PATH" ORBIT_ENV_FILE="$tmp/missing-mount.env" \
  bash "$repo_root/scripts/backup/backup-postgres.sh" >/dev/null 2>&1; then
  echo "backup wrote to a directory when its required external mount was unavailable" >&2
  exit 1
fi
[[ ! -e "$tmp/unmounted" ]]

container_backups="$tmp/container-backups"
mkdir -p "$container_backups"
printf 'orbit-backup-volume-v1\n' >"$container_backups/.orbit-backup-volume"
chmod 600 "$container_backups/.orbit-backup-volume"
PATH="$tmp/bin:$PATH" \
  ORBIT_BACKUP_EXECUTION_MODE=container \
  ORBIT_BACKUP_DIR="$container_backups" \
  ORBIT_BACKUP_VOLUME_MARKER="$container_backups/.orbit-backup-volume" \
  ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient \
  ORBIT_BACKUP_RETENTION_DAYS=30 \
  POSTGRES_DB=orbit_test POSTGRES_USER=orbit_test POSTGRES_PASSWORD=synthetic-password \
  ORBIT_BACKUP_REPO_ROOT="$repo_root" \
  bash "$repo_root/scripts/backup/backup-postgres.sh"
[[ "$(find "$container_backups" -maxdepth 1 -type f -name 'orbit-postgres-*.dump.age' | wc -l)" == 1 ]]

if PATH="$tmp/bin:$PATH" \
  ORBIT_BACKUP_EXECUTION_MODE=container \
  ORBIT_BACKUP_DIR=/backups \
  ORBIT_BACKUP_VOLUME_MARKER="$tmp/missing-marker" \
  ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient \
  POSTGRES_DB=orbit_test POSTGRES_USER=orbit_test POSTGRES_PASSWORD=synthetic-password \
  bash "$repo_root/scripts/backup/backup-postgres.sh" >/dev/null 2>&1; then
  echo "container backup accepted a missing external-volume marker" >&2
  exit 1
fi

if ORBIT_BACKUP_VOLUME_MARKER="$tmp/missing-entrypoint-marker" \
  ORBIT_BACKUP_AGE_RECIPIENT=age1syntheticpublicrecipient \
  POSTGRES_PASSWORD=synthetic-password \
  bash "$repo_root/scripts/backup/backup-container-entrypoint.sh" true >/dev/null 2>&1; then
  echo "backup scheduler entrypoint accepted a missing external-volume marker" >&2
  exit 1
fi

echo "PASS: host/container pg_dump-age streams, manifests, retention and mount guards"
