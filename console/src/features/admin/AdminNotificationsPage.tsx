import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, Notice, Page, PageStatus, RefreshButton, formatDateTime } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type PushHealth = {
  provider: "unifiedpush" | "not_configured";
  queue_depth: number;
  failed_5m: number;
  generated_at: string;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; health: PushHealth };

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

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

function parsePushHealth(value: unknown): PushHealth | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["provider", "queue_depth", "failed_5m", "generated_at"]) ||
    (body.provider !== "unifiedpush" && body.provider !== "not_configured") ||
    typeof body.queue_depth !== "number" ||
    !Number.isInteger(body.queue_depth) ||
    body.queue_depth < 0 ||
    typeof body.failed_5m !== "number" ||
    !Number.isInteger(body.failed_5m) ||
    body.failed_5m < 0 ||
    typeof body.generated_at !== "string" ||
    !Number.isFinite(Date.parse(body.generated_at))
  ) {
    return null;
  }
  return {
    provider: body.provider,
    queue_depth: body.queue_depth,
    failed_5m: body.failed_5m,
    generated_at: body.generated_at,
  };
}

export function AdminNotificationsPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [retry, setRetry] = useState(0);
  const [refresh, setRefresh] = useState(0);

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
        if (!access.capabilities.includes("admin.notifications.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const response = await fetch(adminAPI("notifications"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (response.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (response.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!response.ok) {
          setPage({ status: "error" });
          return;
        }
        const health = parsePushHealth(await response.json());
        if (!active) return;
        setPage(health ? { status: "ready", access, health } : { status: "error" });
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
  }, [refresh, retry]);

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-notifications-title" title="推播" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const { health } = page;
  const configured = health.provider === "unifiedpush";
  return (
    <Page
      titleId="admin-notifications-title"
      title="推播"
      actions={refreshButton}
      meta={(
        <>
          {configured ? <Badge tone="success">UnifiedPush</Badge> : <Badge tone="warning">未設定</Badge>}
          <span>更新於 <time dateTime={health.generated_at}>{formatDateTime(health.generated_at)}</time></span>
        </>
      )}
    >
      {!configured && <Notice tone="warning">尚未設定 UnifiedPush，App 收不到推播通知。</Notice>}
      <div className="stat-grid">
        <article className="stat">
          <h2 className="stat-label">待送出</h2>
          <p className="stat-value">{health.queue_depth}</p>
          <p className="stat-hint">Orbit 佇列中</p>
        </article>
        <article className={health.failed_5m > 0 ? "stat stat-alert" : "stat"}>
          <h2 className="stat-label">送出失敗</h2>
          <p className="stat-value">{health.failed_5m}</p>
          <p className="stat-hint">近 5 分鐘</p>
        </article>
      </div>
      {configured && <p className="muted small">數字只反映 Orbit 自己的佇列，不代表推播已送達手機。</p>}
    </Page>
  );
}
