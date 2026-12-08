import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, EmptyState, Page, PageStatus, RefreshButton, formatDateTime, type Tone } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type ServiceName = "api" | "postgres" | "redis";
type ServiceHealth = "healthy" | "degraded" | "down";
type ServiceStatus = {
  name: ServiceName;
  status: ServiceHealth;
  updated_at: string;
};
type ServicesSnapshot = { items: ServiceStatus[] };
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; items: ServiceStatus[] };

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const SERVICE_NAMES = ["api", "postgres", "redis"] as const;
const SERVICE_LABELS: Record<ServiceName, string> = {
  api: "Orbit API",
  postgres: "PostgreSQL",
  redis: "Redis",
};
const HEALTH_LABELS: Record<ServiceHealth, string> = {
  healthy: "正常",
  degraded: "降級",
  down: "無法連線",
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
  return {
    instance_id: body.instance_id,
    role: body.role,
    capabilities: body.capabilities,
  };
}

function parseServiceStatus(value: unknown): ServiceStatus | null {
  const item = asRecord(value);
  if (
    !item ||
    !hasExactFields(item, ["name", "status", "updated_at"]) ||
    typeof item.name !== "string" ||
    !SERVICE_NAMES.includes(item.name as ServiceName) ||
    typeof item.status !== "string" ||
    !Object.hasOwn(HEALTH_LABELS, item.status) ||
    typeof item.updated_at !== "string" ||
    !Number.isFinite(Date.parse(item.updated_at))
  ) {
    return null;
  }
  return {
    name: item.name as ServiceName,
    status: item.status as ServiceHealth,
    updated_at: item.updated_at,
  };
}

function parseServicesSnapshot(value: unknown): ServicesSnapshot | null {
  const body = asRecord(value);
  if (!body || !hasExactFields(body, ["items"]) || !Array.isArray(body.items) || body.items.length > 3) {
    return null;
  }
  const items: ServiceStatus[] = [];
  const names = new Set<ServiceName>();
  for (const value of body.items) {
    const item = parseServiceStatus(value);
    if (!item || names.has(item.name)) return null;
    names.add(item.name);
    items.push(item);
  }
  return { items };
}

export function AdminServicesPage() {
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
        if (!access.capabilities.includes("admin.services.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const servicesResponse = await fetch(adminAPI("services"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (servicesResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (servicesResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!servicesResponse.ok) {
          setPage({ status: "error" });
          return;
        }

        const services = parseServicesSnapshot(await servicesResponse.json());
        if (!active) return;
        setPage(services
          ? { status: "ready", access, items: services.items }
          : { status: "error" });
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
      <Page titleId="admin-services-title" title="服務" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const down = page.items.filter((item) => item.status !== "healthy").length;
  return (
    <Page
      titleId="admin-services-title"
      title="服務"
      actions={refreshButton}
      meta={page.items.length > 0 && (
        down === 0
          ? <Badge tone="success">全部正常</Badge>
          : <Badge tone="error">{down} 項異常</Badge>
      )}
    >
      <div className="card card-flush">
        {page.items.length === 0 ? (
          <EmptyState icon="dns">目前沒有服務健康資料。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">服務健康狀態</caption>
              <thead>
                <tr>
                  <th scope="col">服務</th>
                  <th scope="col">狀態</th>
                  <th scope="col">檢查時間</th>
                </tr>
              </thead>
              <tbody>
                {page.items.map((item) => (
                  <tr key={item.name}>
                    <th scope="row">{SERVICE_LABELS[item.name]}</th>
                    <td><Badge tone={HEALTH_TONES[item.status]}>{HEALTH_LABELS[item.status]}</Badge></td>
                    <td className="muted"><time dateTime={item.updated_at}>{formatDateTime(item.updated_at)}</time></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Page>
  );
}

const HEALTH_TONES: Record<ServiceHealth, Tone> = {
  healthy: "success",
  degraded: "warning",
  down: "error",
};
