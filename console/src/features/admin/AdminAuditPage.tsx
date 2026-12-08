import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, EmptyState, Page, PageStatus, Pager, RefreshButton, formatDateTime, type Tone } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type AuditAction =
  | "admin.user.role_changed"
  | "admin.owner.transferred"
  | "admin.user.suspended"
  | "admin.user.reactivated"
  | "admin.user.invitation_permission_changed"
  | "admin.registration_policy.changed"
  | "auth.recovery_codes.regenerated"
  | "auth.password_recovered"
  | "admin.user.password_reset_issued"
  | "admin.user.password_reset_revoked"
  | "auth.mfa_reset"
  | "auth.device_link.approved";
type AuditTargetType = "user" | "server_settings";
type AuditResult = "success" | "denied" | "failed";
type AuditEvent = {
  id: string;
  actor_id: string;
  action: AuditAction;
  target_type: AuditTargetType;
  target_id: string;
  result: AuditResult;
  request_id: string;
  occurred_at: string;
};
type AuditPage = {
  items: AuditEvent[];
  next_cursor: string | null;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; events: AuditEvent[]; nextCursor: string | null };

const PAGE_SIZE = 50;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DECIMAL_ID_PATTERN = /^[1-9][0-9]*$/;
const EVENT_FIELDS = [
  "id",
  "actor_id",
  "action",
  "target_type",
  "target_id",
  "result",
  "request_id",
  "occurred_at",
] as const;
const ACTION_LABELS: Record<AuditAction, string> = {
  "admin.user.role_changed": "使用者角色變更",
  "admin.owner.transferred": "Owner 移轉",
  "admin.user.suspended": "使用者停權",
  "admin.user.reactivated": "使用者恢復",
  "admin.user.invitation_permission_changed": "邀請權限變更",
  "admin.registration_policy.changed": "註冊與邀請設定變更",
  "auth.recovery_codes.regenerated": "使用者重新產生復原碼",
  "auth.password_recovered": "使用者重設忘記的密碼",
  "admin.user.password_reset_issued": "發出密碼重設碼",
  "admin.user.password_reset_revoked": "撤銷密碼重設碼",
  "auth.mfa_reset": "Owner 於主機重新綁定 MFA",
  "auth.device_link.approved": "使用者核准新裝置登入",
};
const RESULT_LABELS: Record<AuditResult, string> = {
  success: "成功",
  denied: "遭拒",
  failed: "失敗",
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

function parseAuditEvent(value: unknown): AuditEvent | null {
  const item = asRecord(value);
  if (
    !item ||
    !hasExactFields(item, EVENT_FIELDS) ||
    typeof item.id !== "string" ||
    !DECIMAL_ID_PATTERN.test(item.id) ||
    typeof item.actor_id !== "string" ||
    !UUID_PATTERN.test(item.actor_id) ||
    typeof item.target_id !== "string" ||
    !UUID_PATTERN.test(item.target_id) ||
    typeof item.action !== "string" ||
    !Object.hasOwn(ACTION_LABELS, item.action) ||
    (item.target_type !== "user" && item.target_type !== "server_settings") ||
    typeof item.result !== "string" ||
    !Object.hasOwn(RESULT_LABELS, item.result) ||
    typeof item.request_id !== "string" ||
    item.request_id.length === 0 ||
    item.request_id.length > 128 ||
    typeof item.occurred_at !== "string" ||
    !Number.isFinite(Date.parse(item.occurred_at))
  ) {
    return null;
  }
  return {
    id: item.id,
    actor_id: item.actor_id,
    action: item.action as AuditAction,
    target_type: item.target_type,
    target_id: item.target_id,
    result: item.result as AuditResult,
    request_id: item.request_id,
    occurred_at: item.occurred_at,
  };
}

function parseAuditPage(value: unknown): AuditPage | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, ["items", "next_cursor"]) ||
    !Array.isArray(body.items) ||
    body.items.length > PAGE_SIZE ||
    !(body.next_cursor === null ||
      (typeof body.next_cursor === "string" && DECIMAL_ID_PATTERN.test(body.next_cursor)))
  ) {
    return null;
  }
  const items: AuditEvent[] = [];
  for (const value of body.items) {
    const event = parseAuditEvent(value);
    if (!event) return null;
    items.push(event);
  }
  return { items, next_cursor: body.next_cursor };
}

function shortID(id: string): string {
  return id.length > 16 ? `${id.slice(0, 16)}…` : id;
}

export function AdminAuditPage() {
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
        if (!access.capabilities.includes("admin.audit.read")) {
          setPage({ status: "forbidden" });
          return;
        }

        const auditURL = adminAPI("audit-events");
        auditURL.searchParams.set("limit", String(PAGE_SIZE));
        if (cursor) auditURL.searchParams.set("cursor", cursor);
        const auditResponse = await fetch(auditURL, {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (auditResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (auditResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!auditResponse.ok) {
          setPage({ status: "error" });
          return;
        }

        const audit = parseAuditPage(await auditResponse.json());
        if (!active) return;
        setPage(audit
          ? { status: "ready", access, events: audit.items, nextCursor: audit.next_cursor }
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

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-audit-title" title="操作紀錄" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  return (
    <Page titleId="admin-audit-title" title="操作紀錄" actions={refreshButton}>
      <div className="card card-flush">
        {page.events.length === 0 ? (
          <EmptyState icon="history">目前沒有操作紀錄。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">管理操作紀錄</caption>
              <thead>
                <tr>
                  <th scope="col">時間</th>
                  <th scope="col">操作</th>
                  <th scope="col">結果</th>
                  <th scope="col">執行者</th>
                  <th scope="col">對象</th>
                  <th scope="col">Request ID</th>
                  <th scope="col" className="num">#</th>
                </tr>
              </thead>
              <tbody>
                {page.events.map((event) => (
                  <tr key={event.id}>
                    <td className="muted"><time dateTime={event.occurred_at}>{formatDateTime(event.occurred_at)}</time></td>
                    <td>{ACTION_LABELS[event.action]}</td>
                    <td><Badge tone={RESULT_TONES[event.result]}>{RESULT_LABELS[event.result]}</Badge></td>
                    <td><code title={event.actor_id} aria-label={event.actor_id}>{shortID(event.actor_id)}</code></td>
                    <td>
                      {event.target_type === "server_settings"
                        ? "伺服器"
                        : <code title={event.target_id} aria-label={event.target_id}>{shortID(event.target_id)}</code>}
                    </td>
                    <td><code title={event.request_id} aria-label={event.request_id}>{shortID(event.request_id)}</code></td>
                    <td className="num"><code>{event.id}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pager
          label="操作紀錄分頁"
          summary={`本頁 ${page.events.length} 筆`}
          hasPrevious={previousCursors.length > 0}
          hasNext={Boolean(page.nextCursor)}
          onPrevious={() => {
            setPreviousCursors((values) => values.slice(0, -1));
            setCursor(previousCursors.length > 0 ? previousCursors[previousCursors.length - 1] : null);
          }}
          onNext={() => {
            if (!page.nextCursor) return;
            setPreviousCursors((values) => [...values, cursor]);
            setCursor(page.nextCursor);
          }}
        />
      </div>
    </Page>
  );
}

const RESULT_TONES: Record<AuditResult, Tone> = {
  success: "success",
  denied: "warning",
  failed: "error",
};
