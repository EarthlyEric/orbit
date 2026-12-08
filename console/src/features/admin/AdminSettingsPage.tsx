import { useEffect, useState } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, Page, PageStatus } from "../../design-system/Page";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type RegistrationMode = "invite_only" | "open" | "disabled";
type SettingsSnapshot = {
  registration_mode: RegistrationMode;
  registration_invite_code_configured: boolean;
  history_retention_max_days: number;
  history_retention_enabled: boolean;
  map_style_url: string | null;
  push_provider_configured: boolean;
  requires_redeploy: true;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; settings: SettingsSnapshot };

const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const SETTINGS_FIELDS = [
  "registration_mode",
  "registration_invite_code_configured",
  "history_retention_max_days",
  "history_retention_enabled",
  "map_style_url",
  "push_provider_configured",
  "requires_redeploy",
] as const;
const REGISTRATION_MODES = ["invite_only", "open", "disabled"] as const;
const REGISTRATION_LABELS: Record<RegistrationMode, string> = {
  invite_only: "僅限邀請",
  open: "開放註冊",
  disabled: "停用註冊",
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

function parseSettings(value: unknown): SettingsSnapshot | null {
  const body = asRecord(value);
  if (
    !body ||
    !hasExactFields(body, SETTINGS_FIELDS) ||
    typeof body.registration_mode !== "string" ||
    !REGISTRATION_MODES.includes(body.registration_mode as RegistrationMode) ||
    typeof body.registration_invite_code_configured !== "boolean" ||
    !Number.isInteger(body.history_retention_max_days) ||
    (body.history_retention_max_days as number) < 1 ||
    (body.history_retention_max_days as number) > 90 ||
    typeof body.history_retention_enabled !== "boolean" ||
    !(body.map_style_url === null || typeof body.map_style_url === "string") ||
    typeof body.push_provider_configured !== "boolean" ||
    body.requires_redeploy !== true
  ) {
    return null;
  }
  return {
    registration_mode: body.registration_mode as RegistrationMode,
    registration_invite_code_configured: body.registration_invite_code_configured,
    history_retention_max_days: body.history_retention_max_days as number,
    history_retention_enabled: body.history_retention_enabled,
    map_style_url: body.map_style_url as string | null,
    push_provider_configured: body.push_provider_configured,
    requires_redeploy: true,
  };
}

export function AdminSettingsPage() {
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
        if (accessResponse.status === 401) return setPage({ status: "unauthenticated" });
        if (accessResponse.status === 403) return setPage({ status: "forbidden" });
        if (!accessResponse.ok) return setPage({ status: "error" });
        const access = parseAdminAccess(await accessResponse.json());
        if (!active) return;
        if (!access) return setPage({ status: "error" });
        if (!access.capabilities.includes("admin.settings.read")) {
          return setPage({ status: "forbidden" });
        }

        const settingsResponse = await fetch(adminAPI("settings"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (settingsResponse.status === 401) return setPage({ status: "unauthenticated" });
        if (settingsResponse.status === 403) return setPage({ status: "forbidden" });
        if (!settingsResponse.ok) return setPage({ status: "error" });
        const settings = parseSettings(await settingsResponse.json());
        if (!active) return;
        setPage(settings ? { status: "ready", access, settings } : { status: "error" });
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
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-settings-title" title="設定">
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const { settings } = page;
  return (
    <Page titleId="admin-settings-title" title="設定" meta={<span>存在資料庫 <code>server_settings</code> 表，修改後需重新啟動 API。修改方式見 DEPLOY.md。</span>}>
      <div className="card card-flush">
        <dl className="kv" aria-label="伺服器設定">
          <div>
            <dt>註冊方式</dt>
            <dd>{REGISTRATION_LABELS[settings.registration_mode]}</dd>
          </div>
          <div>
            <dt>共用邀請碼</dt>
            <dd>{settings.registration_invite_code_configured ? <Badge tone="success">已設定</Badge> : <Badge tone="neutral">未設定</Badge>}</dd>
          </div>
          <div>
            <dt>歷史保留上限</dt>
            <dd>
              {settings.history_retention_max_days} 天
              {!settings.history_retention_enabled && <Badge tone="neutral">歷史功能未啟用</Badge>}
            </dd>
          </div>
          <div>
            <dt>地圖樣式 URL</dt>
            <dd>{settings.map_style_url ? <code>{settings.map_style_url}</code> : <Badge tone="neutral">未設定</Badge>}</dd>
          </div>
          <div>
            <dt>推播服務</dt>
            <dd>{settings.push_provider_configured ? <Badge tone="success">已設定</Badge> : <Badge tone="warning">未設定</Badge>}</dd>
          </div>
        </dl>
      </div>
    </Page>
  );
}
