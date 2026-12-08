import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, EmptyState, Page, PageStatus, Pager, RefreshButton, formatDateTime } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type AdminDevice = {
  device_ref: string;
  platform: "android";
  app_version: string | null;
  status: "active" | "revoked";
  last_seen_at: string | null;
  battery_pct: number | null;
};
type AdminDevicePage = {
  items: AdminDevice[];
  next_cursor: string | null;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; devices: AdminDevice[]; nextCursor: string | null };

const PAGE_SIZE = 50;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DEVICE_REF_PATTERN = /^[0-9a-f]{64}$/;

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

function parseAdminDevicePage(value: unknown): AdminDevicePage | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["items", "next_cursor"]) ||
    !Array.isArray(body.items) ||
    !(body.next_cursor === null ||
      (typeof body.next_cursor === "string" && DEVICE_REF_PATTERN.test(body.next_cursor)))
  ) {
    return null;
  }
  const devices: AdminDevice[] = [];
  const refs = new Set<string>();
  for (const value of body.items) {
    const item = asRecord(value);
    if (
      !item ||
      !hasExactFields(item, [
        "device_ref", "platform", "app_version", "status", "last_seen_at", "battery_pct",
      ]) ||
      typeof item.device_ref !== "string" ||
      !DEVICE_REF_PATTERN.test(item.device_ref) ||
      refs.has(item.device_ref) ||
      item.platform !== "android" ||
      !(item.app_version === null ||
        (typeof item.app_version === "string" && item.app_version.length <= 80)) ||
      (item.status !== "active" && item.status !== "revoked") ||
      !(item.last_seen_at === null ||
        (typeof item.last_seen_at === "string" && Number.isFinite(Date.parse(item.last_seen_at)))) ||
      !(item.battery_pct === null ||
        (typeof item.battery_pct === "number" &&
          Number.isInteger(item.battery_pct) && item.battery_pct >= 0 && item.battery_pct <= 100))
    ) {
      return null;
    }
    refs.add(item.device_ref);
    devices.push({
      device_ref: item.device_ref,
      platform: item.platform,
      app_version: item.app_version,
      status: item.status,
      last_seen_at: item.last_seen_at,
      battery_pct: item.battery_pct,
    });
  }
  if (body.next_cursor !== null && !refs.has(body.next_cursor as string)) return null;
  return { items: devices, next_cursor: body.next_cursor };
}

export function AdminDevicesPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [cursor, setCursor] = useState<string | null>(null);
  const [previousCursors, setPreviousCursors] = useState<Array<string | null>>([]);
  const [pageNumber, setPageNumber] = useState(1);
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
        if (!access.capabilities.includes("admin.devices.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const listURL = adminAPI("devices");
        listURL.searchParams.set("limit", String(PAGE_SIZE));
        if (cursor) listURL.searchParams.set("cursor", cursor);
        const devicesResponse = await fetch(listURL, {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (devicesResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (devicesResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!devicesResponse.ok) {
          setPage({ status: "error" });
          return;
        }

        const devices = parseAdminDevicePage(await devicesResponse.json());
        if (!active) return;
        setPage(devices
          ? { status: "ready", access, devices: devices.items, nextCursor: devices.next_cursor }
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
  }, [cursor, refresh, retry]);

  function previousPage() {
    const nextHistory = [...previousCursors];
    const previous = nextHistory.pop();
    if (nextHistory.length < previousCursors.length) {
      setPreviousCursors(nextHistory);
      setCursor(previous ?? null);
      setPageNumber((value) => Math.max(1, value - 1));
    }
  }

  function nextPage() {
    if (page.status !== "ready" || !page.nextCursor) return;
    setPreviousCursors((history) => [...history, cursor]);
    setCursor(page.nextCursor);
    setPageNumber((value) => value + 1);
  }

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-devices-title" title="裝置" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  return (
    <Page
      titleId="admin-devices-title"
      title="裝置"
      actions={refreshButton}
      meta="裝置以匿名代號顯示，不含使用者或位置。"
    >
      <div className="card card-flush">
        {page.devices.length === 0 ? (
          <EmptyState icon="smartphone">目前沒有裝置。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">裝置清單</caption>
              <thead>
                <tr>
                  <th scope="col">裝置代號</th>
                  <th scope="col">狀態</th>
                  <th scope="col">App 版本</th>
                  <th scope="col">最後回報</th>
                  <th scope="col" className="num">電量</th>
                </tr>
              </thead>
              <tbody>
                {page.devices.map((device) => (
                  <tr key={device.device_ref}>
                    <th scope="row"><code>{device.device_ref.slice(0, 12)}</code></th>
                    <td>
                      {device.status === "active"
                        ? <Badge tone="success">已註冊</Badge>
                        : <Badge tone="neutral">已撤銷</Badge>}
                    </td>
                    <td>{device.app_version ?? <span className="muted">—</span>}</td>
                    <td className="muted">
                      {device.last_seen_at
                        ? <time dateTime={device.last_seen_at}>{formatDateTime(device.last_seen_at)}</time>
                        : "尚未回報"}
                    </td>
                    <td className="num">{device.battery_pct === null ? <span className="muted">—</span> : `${device.battery_pct}%`}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pager
          label="裝置清單分頁"
          summary={`第 ${pageNumber} 頁`}
          hasPrevious={previousCursors.length > 0}
          hasNext={Boolean(page.nextCursor)}
          onPrevious={previousPage}
          onNext={nextPage}
        />
      </div>
    </Page>
  );
}
