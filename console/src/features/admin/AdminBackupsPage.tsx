import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, EmptyState, Page, PageStatus, RefreshButton, formatDateTime, type Tone } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type BackupStatus = {
  status: "ok" | "warning" | "failed" | "not_configured";
  last_success_at: string | null;
  expires_at: string | null;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; backup: BackupStatus };

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const BACKUP_STATUSES = ["ok", "warning", "failed", "not_configured"] as const;
const STATUS_LABELS: Record<BackupStatus["status"], string> = {
  ok: "正常",
  warning: "需要注意",
  failed: "失敗",
  not_configured: "未設定",
};

function adminAPI(path: string): URL {
  return new URL(`../api/v1/admin/${path}`, new URL(".", window.location.href));
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function hasExactFields(record: Record<string, unknown>, fields: readonly string[]): boolean {
  const keys = Object.keys(record).sort();
  const expected = [...fields].sort();
  return keys.length === expected.length && expected.every((field, index) => keys[index] === field);
}

function parseAdminAccess(value: unknown): AdminAccess | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["instance_id", "role", "capabilities"]) ||
    typeof body.instance_id !== "string" ||
    !UUID_PATTERN.test(body.instance_id) ||
    (body.role !== "owner" && body.role !== "admin") ||
    !Array.isArray(body.capabilities) ||
    body.capabilities.some((capability) => typeof capability !== "string")
  ) {
    return null;
  }
  return { instance_id: body.instance_id, role: body.role, capabilities: body.capabilities };
}

function isNullableTimestamp(value: unknown): value is string | null {
  return value === null || (
    typeof value === "string" &&
    Number.isFinite(Date.parse(value))
  );
}

function parseBackupStatus(value: unknown): BackupStatus | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["status", "last_success_at", "expires_at"]) ||
    typeof body.status !== "string" ||
    !BACKUP_STATUSES.includes(body.status as BackupStatus["status"]) ||
    !isNullableTimestamp(body.last_success_at) ||
    !isNullableTimestamp(body.expires_at) ||
    (body.status === "not_configured" && (body.last_success_at !== null || body.expires_at !== null))
  ) {
    return null;
  }
  return {
    status: body.status as BackupStatus["status"],
    last_success_at: body.last_success_at,
    expires_at: body.expires_at,
  };
}

export function AdminBackupsPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setPage({ status: "loading" });

    async function load() {
      try {
        const accessResponse = await fetch(adminAPI("access/me"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (accessResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (accessResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!accessResponse.ok) {
          setPage({ status: "error" });
          return;
        }
        const access = parseAdminAccess(await accessResponse.json());
        if (!active) return;
        if (!access) {
          setPage({ status: "error" });
          return;
        }
        if (!access.capabilities.includes("admin.backups.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const backupResponse = await fetch(adminAPI("backups"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (backupResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (backupResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!backupResponse.ok) {
          setPage({ status: "error" });
          return;
        }
        const backup = parseBackupStatus(await backupResponse.json());
        if (!active) return;
        setPage(backup ? { status: "ready", access, backup } : { status: "error" });
      } catch {
        if (active) setPage({ status: navigator.onLine ? "error" : "offline" });
      } finally {
        window.clearTimeout(timeout);
      }
    }

    void load();
    return () => {
      active = false;
      controller.abort();
      window.clearTimeout(timeout);
    };
  }, [retry]);

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRetry((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-backups-title" title="備份" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const { backup } = page;
  return (
    <Page
      titleId="admin-backups-title"
      title="備份"
      actions={refreshButton}
      meta={<Badge tone={STATUS_TONES[backup.status]}>{STATUS_LABELS[backup.status]}</Badge>}
    >
      {backup.status === "not_configured" ? (
        <div className="card">
          <EmptyState icon="backup">
            伺服器還沒收到任何備份紀錄。請依部署教程設定備份排程。
          </EmptyState>
        </div>
      ) : (
        <div className="card card-flush">
          <dl className="kv" aria-label="備份狀態">
            <div>
              <dt>最近成功備份</dt>
              <dd>{backup.last_success_at ? <time dateTime={backup.last_success_at}>{formatDateTime(backup.last_success_at)}</time> : "—"}</dd>
            </div>
            <div>
              <dt>備份到期</dt>
              <dd>{backup.expires_at ? <time dateTime={backup.expires_at}>{formatDateTime(backup.expires_at)}</time> : "—"}</dd>
            </div>
          </dl>
        </div>
      )}
      <p className="muted small">還原需要在伺服器上執行，Console 不提供下載或一鍵還原。</p>
    </Page>
  );
}

const STATUS_TONES: Record<BackupStatus["status"], Tone> = {
  ok: "success",
  warning: "warning",
  failed: "error",
  not_configured: "neutral",
};
