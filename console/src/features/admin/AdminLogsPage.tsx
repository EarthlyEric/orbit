import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, EmptyState, Page, PageStatus, Pager, RefreshButton, formatDateTime, type Tone } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type LogLevel = "debug" | "info" | "warn" | "error";
type EventCode =
  | "server.started"
  | "server.startup.failed"
  | "server.stopped_unexpectedly"
  | "server.shutdown.failed"
  | "auth.session_cleanup.failed"
  | "realtime.outbox.failed"
  | "realtime.cleanup.failed"
  | "http.request.completed";
type LogEntry = {
  id: string;
  event_code: EventCode;
  level: LogLevel;
  occurred_at: string;
  duration_ms?: number;
};
type LogsSnapshot = {
  status: "configured" | "not_configured";
  items: LogEntry[];
  next_cursor: string | null;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; snapshot: LogsSnapshot };

const PAGE_SIZE = 50;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DECIMAL_ID_PATTERN = /^[1-9][0-9]*$/;
const EVENT_LABELS: Record<EventCode, string> = {
  "server.started": "伺服器啟動",
  "server.startup.failed": "啟動檢查失敗",
  "server.stopped_unexpectedly": "伺服器異常停止",
  "server.shutdown.failed": "伺服器停止失敗",
  "auth.session_cleanup.failed": "Session 清理失敗",
  "realtime.outbox.failed": "即時事件佇列處理失敗",
  "realtime.cleanup.failed": "即時資料清理失敗",
  "http.request.completed": "API 請求完成",
};
const LEVEL_LABELS: Record<LogLevel, string> = {
  debug: "除錯",
  info: "資訊",
  warn: "警告",
  error: "錯誤",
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

function parseLogEntry(value: unknown): LogEntry | null {
  const item = asRecord(value);
  if (!item) return null;
  const exactBase = hasExactFields(item, ["id", "event_code", "level", "occurred_at"]);
  const exactWithDuration = hasExactFields(item, ["id", "event_code", "level", "occurred_at", "duration_ms"]);
  if (
    (!exactBase && !exactWithDuration) ||
    typeof item.id !== "string" ||
    !DECIMAL_ID_PATTERN.test(item.id) ||
    typeof item.event_code !== "string" ||
    !Object.hasOwn(EVENT_LABELS, item.event_code) ||
    typeof item.level !== "string" ||
    !Object.hasOwn(LEVEL_LABELS, item.level) ||
    typeof item.occurred_at !== "string" ||
    !Number.isFinite(Date.parse(item.occurred_at)) ||
    (exactWithDuration &&
      (typeof item.duration_ms !== "number" ||
        !Number.isInteger(item.duration_ms) ||
        item.duration_ms < 0 ||
        item.duration_ms > 600_000))
  ) {
    return null;
  }
  return {
    id: item.id,
    event_code: item.event_code as EventCode,
    level: item.level as LogLevel,
    occurred_at: item.occurred_at,
    ...(exactWithDuration ? { duration_ms: item.duration_ms as number } : {}),
  };
}

function parseLogsSnapshot(value: unknown): LogsSnapshot | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["status", "items", "next_cursor"]) ||
    (body.status !== "configured" && body.status !== "not_configured") ||
    !Array.isArray(body.items) ||
    body.items.length > PAGE_SIZE ||
    !(body.next_cursor === null ||
      (typeof body.next_cursor === "string" && DECIMAL_ID_PATTERN.test(body.next_cursor)))
  ) {
    return null;
  }
  const items: LogEntry[] = [];
  for (const value of body.items) {
    const event = parseLogEntry(value);
    if (!event) return null;
    items.push(event);
  }
  if (body.status === "not_configured" && (items.length > 0 || body.next_cursor !== null)) {
    return null;
  }
  return {
    status: body.status,
    items,
    next_cursor: body.next_cursor,
  };
}

export function AdminLogsPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [cursor, setCursor] = useState<string | null>(null);
  const [previousCursors, setPreviousCursors] = useState<Array<string | null>>([]);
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
        if (!access.capabilities.includes("admin.logs.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const logsURL = adminAPI("logs");
        logsURL.searchParams.set("limit", String(PAGE_SIZE));
        if (cursor) logsURL.searchParams.set("cursor", cursor);
        const logsResponse = await fetch(logsURL, {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (logsResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (logsResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!logsResponse.ok) {
          setPage({ status: "error" });
          return;
        }
        const snapshot = parseLogsSnapshot(await logsResponse.json());
        if (!active) return;
        setPage(snapshot ? { status: "ready", access, snapshot } : { status: "error" });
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

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-logs-title" title="系統日誌" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const snapshot = page.snapshot;
  if (snapshot.status === "not_configured") {
    return (
      <Page titleId="admin-logs-title" title="系統日誌" actions={refreshButton}>
        <div className="card">
          <EmptyState icon="list">
            尚未設定日誌來源。請在伺服器上用 <code>docker compose logs api</code> 查看。
          </EmptyState>
        </div>
      </Page>
    );
  }

  return (
    <Page
      titleId="admin-logs-title"
      title="系統日誌"
      actions={refreshButton}
      meta="只保留目前程序的近期事件，伺服器重啟後清空。"
    >
      <div className="card card-flush">
        {snapshot.items.length === 0 ? (
          <EmptyState icon="list">目前沒有系統日誌事件。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">系統事件</caption>
              <thead>
                <tr>
                  <th scope="col">時間</th>
                  <th scope="col">等級</th>
                  <th scope="col">事件</th>
                  <th scope="col" className="num">耗時</th>
                </tr>
              </thead>
              <tbody>
                {snapshot.items.map((event) => (
                  <tr key={event.id}>
                    <td className="muted"><time dateTime={event.occurred_at}>{formatDateTime(event.occurred_at)}</time></td>
                    <td><Badge tone={LEVEL_TONES[event.level]}>{LEVEL_LABELS[event.level]}</Badge></td>
                    <td>{EVENT_LABELS[event.event_code]}</td>
                    <td className="num">{event.duration_ms === undefined ? <span className="muted">—</span> : `${event.duration_ms} ms`}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pager
          label="系統日誌分頁"
          summary={`本頁 ${snapshot.items.length} 筆`}
          hasPrevious={previousCursors.length > 0}
          hasNext={Boolean(snapshot.next_cursor)}
          onPrevious={() => {
            setPreviousCursors((values) => values.slice(0, -1));
            setCursor(previousCursors.length > 0 ? previousCursors[previousCursors.length - 1] : null);
          }}
          onNext={() => {
            if (!snapshot.next_cursor) return;
            setPreviousCursors((values) => [...values, cursor]);
            setCursor(snapshot.next_cursor);
          }}
        />
      </div>
    </Page>
  );
}

const LEVEL_TONES: Record<LogLevel, Tone> = {
  debug: "neutral",
  info: "info",
  warn: "warning",
  error: "error",
};
