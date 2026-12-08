#!/usr/bin/env bash

ORBIT_BACKUP_REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"

backup_read_setting() {
  local name="$1"
  local value="${!name:-}"
  if [[ -n "$value" ]]; then
    printf '%s' "$value"
    return 0
  fi

  local env_file="${ORBIT_ENV_FILE:-$ORBIT_BACKUP_REPO_ROOT/.env}"
  [[ -f "$env_file" ]] || return 1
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
  ' "$env_file"
}

backup_external_directory() {
  local requested="$1"
  local required_mount_point="${2:-}"
  [[ "$requested" == /* ]] || {
    echo "ORBIT_BACKUP_DIR must be an absolute path outside the repository" >&2
    return 1
  }
  local resolved
  resolved="$(realpath -m -- "$requested")"
  if [[ "$resolved" == "/" || "$resolved" == "$ORBIT_BACKUP_REPO_ROOT" ||
        "$resolved" == "$ORBIT_BACKUP_REPO_ROOT/"* ]]; then
    echo "ORBIT_BACKUP_DIR must be outside the repository and not /" >&2
    return 1
  fi
  if [[ -n "$required_mount_point" ]]; then
    [[ "$required_mount_point" == /* ]] || {
      echo "ORBIT_BACKUP_MOUNT_POINT must be an absolute path" >&2
      return 1
    }
    local resolved_mount_point
    resolved_mount_point="$(realpath -m -- "$required_mount_point")"
    if [[ "$resolved_mount_point" == "/" ||
          "$resolved_mount_point" == "$ORBIT_BACKUP_REPO_ROOT" ||
          "$resolved_mount_point" == "$ORBIT_BACKUP_REPO_ROOT/"* ]]; then
      echo "ORBIT_BACKUP_MOUNT_POINT must be outside the repository and not /" >&2
      return 1
    fi
    [[ "$resolved" == "$resolved_mount_point/"* ]] || {
      echo "ORBIT_BACKUP_DIR must be a child of ORBIT_BACKUP_MOUNT_POINT" >&2
      return 1
    }
    command -v mountpoint >/dev/null || {
      echo "Required backup mount check command is unavailable: mountpoint" >&2
      return 2
    }
    mountpoint -q -- "$resolved_mount_point" || {
      echo "ORBIT_BACKUP_MOUNT_POINT is not mounted" >&2
      return 1
    }
  fi
  mkdir -p -- "$resolved"
  resolved="$(realpath -- "$resolved")"
  if [[ "$resolved" == "/" || "$resolved" == "$ORBIT_BACKUP_REPO_ROOT" ||
        "$resolved" == "$ORBIT_BACKUP_REPO_ROOT/"* ]]; then
    echo "ORBIT_BACKUP_DIR must be outside the repository and not /" >&2
    return 1
  fi
  if [[ -n "$required_mount_point" &&
        "$resolved" != "$resolved_mount_point/"* ]]; then
    echo "Resolved ORBIT_BACKUP_DIR escaped ORBIT_BACKUP_MOUNT_POINT" >&2
    return 1
  fi
  chmod 700 -- "$resolved"
  printf '%s' "$resolved"
}

backup_latest_archive() {
  local backup_dir="$1"
  local filename
  filename="$(
    find "$backup_dir" -maxdepth 1 -type f \
      -name 'orbit-postgres-*.dump.age' -printf '%f\n' |
      LC_ALL=C sort | tail -n 1
  )"
  [[ -n "$filename" ]] || {
    echo "No encrypted PostgreSQL backups found" >&2
    return 1
  }
  [[ "$filename" =~ ^orbit-postgres-[0-9]{8}T[0-9]{6}Z\.dump\.age$ ]] || {
    echo "Latest backup filename is not recognized" >&2
    return 1
  }
  printf '%s/%s' "$backup_dir" "$filename"
}

backup_require_recent_archive() {
  local archive="$1"
  local max_age_days="$2"
  local manifest="$archive.manifest"
  [[ "$max_age_days" =~ ^[1-9][0-9]{0,2}$ ]] &&
    ((max_age_days <= 365)) || {
      echo "ORBIT_BACKUP_RESTORE_MAX_AGE_DAYS must be an integer from 1 to 365" >&2
      return 2
    }
  [[ -f "$manifest" && -r "$manifest" ]] || {
    echo "Latest backup manifest is missing" >&2
    return 1
  }
  local created_at
  created_at="$(
    awk -F= '
      $1 == "created_at" {
        count++
        value = substr($0, index($0, "=") + 1)
      }
      END {
        if (count != 1) exit 1
        print value
      }
    ' "$manifest"
  )" || {
    echo "Latest backup manifest has an invalid creation time" >&2
    return 1
  }
  [[ "$created_at" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]] || {
    echo "Latest backup manifest has an invalid creation time" >&2
    return 1
  }
  local created_epoch current_epoch age_seconds
  created_epoch="$(date -u -d "$created_at" +%s 2>/dev/null)" || {
    echo "Latest backup manifest has an invalid creation time" >&2
    return 1
  }
  current_epoch="$(date -u +%s)"
  age_seconds=$((current_epoch - created_epoch))
  ((age_seconds >= 0)) || {
    echo "Latest backup creation time is in the future" >&2
    return 1
  }
  ((age_seconds <= max_age_days * 86400)) || {
    echo "Latest backup is older than ORBIT_BACKUP_RESTORE_MAX_AGE_DAYS" >&2
    return 1
  }
}
