import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, Page, PageStatus, RefreshButton, formatDateTime, roleLabel } from "../../design-system/Page";

type AdminRole = "owner" | "admin";
type AdminAccess = {
  instance_id: string;
  role: AdminRole;
  capabilities: string[];
};
type AdminOverview = {
  active_devices: number;
  ws_connections: number;
  location_ingest_5m: number;
  generated_at: string;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; overview: AdminOverview };

function adminAPI(path: string): URL {
  return new URL(`../api/v1/admin/${path}`, new URL(".", window.location.href));
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function parseAdminAccess(value: unknown): AdminAccess | null {
  const body = asRecord(value);
  if (
    !body ||
    typeof body.instance_id !== "string" ||
    (body.role !== "owner" && body.role !== "admin") ||
    !Array.isArray(body.capabilities) ||
    body.capabilities.some((capability) => typeof capability !== "string")
  ) {
    return null;
  }
  return {
    instance_id: body.instance_id,
    role: body.role,
    capabilities: body.capabilities,
  };
}

function parseOverview(value: unknown): AdminOverview | null {
  const body = asRecord(value);
  if (
    !body ||
    !Number.isSafeInteger(body.active_devices) ||
    (body.active_devices as number) < 0 ||
    !Number.isSafeInteger(body.ws_connections) ||
    (body.ws_connections as number) < 0 ||
    !Number.isSafeInteger(body.location_ingest_5m) ||
    (body.location_ingest_5m as number) < 0 ||
    typeof body.generated_at !== "string" ||
    !Number.isFinite(Date.parse(body.generated_at))
  ) {
    return null;
  }
  return {
    active_devices: body.active_devices as number,
    ws_connections: body.ws_connections as number,
    location_ingest_5m: body.location_ingest_5m as number,
    generated_at: body.generated_at,
  };
}

export function AdminOverviewPage() {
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
        if (!access.capabilities.includes("admin.overview.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const overviewResponse = await fetch(adminAPI("overview"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (overviewResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (overviewResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!overviewResponse.ok) {
          setPage({ status: "error" });
          return;
        }
        const overview = parseOverview(await overviewResponse.json());
        if (!active) return;
        setPage(overview ? { status: "ready", access, overview } : { status: "error" });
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
      <Page titleId="admin-overview-title" title="總覽" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const { overview, access } = page;
  const shortcuts = SHORTCUTS.filter((item) => access.capabilities.includes(item.capability));
  return (
    <Page
      titleId="admin-overview-title"
      title="總覽"
      actions={refreshButton}
      meta={(
        <>
          <Badge tone="info">{roleLabel(access.role)}</Badge>
          <span role="status" aria-live="polite">
            更新於 <time dateTime={overview.generated_at}>{formatDateTime(overview.generated_at)}</time>
          </span>
        </>
      )}
    >
      <div className="stat-grid" aria-label="伺服器指標">
        <Stat label="活動裝置" value={overview.active_devices} hint="近 2 分鐘有回報" />
        <Stat label="即時連線" value={overview.ws_connections} hint="目前的 WebSocket 連線" />
        <Stat label="位置更新" value={overview.location_ingest_5m} hint="近 5 分鐘" />
      </div>
      {shortcuts.length > 0 && (
        <nav className="card" aria-label="快速前往">
          <h2>快速前往</h2>
          <div className="auth-links">
            {shortcuts.map((item) => <Link className="btn btn-tonal" key={item.to} to={item.to}>{item.label}</Link>)}
          </div>
        </nav>
      )}
    </Page>
  );
}

const SHORTCUTS = [
  { capability: "admin.services.read", to: "/services", label: "服務狀態" },
  { capability: "admin.users.status", to: "/users", label: "使用者" },
  { capability: "admin.invitations.manage", to: "/invitations", label: "建立邀請" },
  { capability: "admin.backups.read", to: "/backups", label: "備份" },
] as const;

function Stat({ label, value, hint }: { label: string; value: number; hint: string }) {
  return (
    <article className="stat">
      <h2 className="stat-label">{label}</h2>
      <p className="stat-value">{value.toLocaleString("zh-TW")}</p>
      <p className="stat-hint">{hint}</p>
    </article>
  );
}
