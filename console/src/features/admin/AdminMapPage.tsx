import { useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { AttributionControl, Map } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { MaterialIcon } from "../../design-system/MaterialIcon";
import { EmptyState, Notice, Page, PageStatus } from "../../design-system/Page";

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
  | { status: "no-style"; access: AdminAccess }
  | { status: "ready"; access: AdminAccess; styleURL: string };

type MapState = "loading" | "ready" | "error";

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

/**
 * Only credential-free HTTPS style URLs are accepted. The browser fetches
 * the style and its declared sources; Orbit never proxies or dereferences it.
 */
export function isSafeMapStyleURL(value: unknown): value is string {
  if (typeof value !== "string" || value.length > 2048) return false;
  try {
    const url = new URL(value);
    return url.protocol === "https:"
      && url.username === ""
      && url.password === ""
      && url.search === ""
      && url.hash === ""
      && url.pathname.length > 1;
  } catch {
    return false;
  }
}

type ResponseStatus = Exclude<PageState["status"], "loading" | "offline" | "no-style" | "ready">;

function statusForResponse(response: Response): ResponseStatus | null {
  if (response.status === 401) return "unauthenticated";
  if (response.status === 403) return "forbidden";
  if (!response.ok) return "error";
  return null;
}

export function AdminMapPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [mapState, setMapState] = useState<MapState>("loading");
  const [retry, setRetry] = useState(0);
  const containerRef = useRef<HTMLDivElement>(null);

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
        const accessStatus = statusForResponse(accessResponse);
        if (accessStatus) return setPage({ status: accessStatus });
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
        const settingsStatus = statusForResponse(settingsResponse);
        if (settingsStatus) return setPage({ status: settingsStatus });
        const settings = parseSettings(await settingsResponse.json());
        if (!active || !settings) return setPage({ status: "error" });
        if (settings.map_style_url === null) return setPage({ status: "no-style", access });
        if (!isSafeMapStyleURL(settings.map_style_url)) return setPage({ status: "error" });
        setPage({ status: "ready", access, styleURL: settings.map_style_url });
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

  useEffect(() => {
    if (page.status !== "ready" || !containerRef.current) return;
    setMapState("loading");
    const map = new Map({
      container: containerRef.current,
      style: page.styleURL,
      center: [0, 0],
      zoom: 0.5,
      attributionControl: false,
      cooperativeGestures: true,
    });
    map.addControl(
      new AttributionControl({
        compact: false,
        customAttribution: "Orbit 自架圖磚與樣式",
      }),
      "bottom-right",
    );
    map.once("load", () => setMapState("ready"));
    map.on("error", () => setMapState("error"));
    return () => map.remove();
  }, [page]);

  if (page.status === "forbidden") return <AccessDeniedPage />;
  if (page.status !== "ready" && page.status !== "no-style") {
    return (
      <Page titleId="admin-map-title" title="地圖">
        {page.status === "error" ? (
          <div className="state state-error">
            <MaterialIcon className="state-icon" name="error" />
            <p role="status" aria-live="polite">地圖樣式設定無效或無法載入。請確認是 HTTPS 網址且不含帳密。</p>
            <button type="button" className="btn btn-tonal" onClick={() => setRetry((value) => value + 1)}>重試</button>
          </div>
        ) : (
          <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
        )}
      </Page>
    );
  }

  if (page.status === "no-style") {
    return (
      <Page titleId="admin-map-title" title="地圖">
        <div className="card">
          <EmptyState icon="map" action={<Link className="btn btn-tonal" to="/settings">查看設定</Link>}>
            尚未設定地圖樣式 URL（<code>server_settings.map_style_url</code>）。
          </EmptyState>
        </div>
      </Page>
    );
  }

  return (
    <Page titleId="admin-map-title" title="地圖" meta="用來確認自架地圖樣式與圖磚能正常載入。">
      <div
        ref={containerRef}
        className="maplibre-canvas"
        role="img"
        aria-label="地圖樣式預覽，不含任何位置"
      />
      {mapState === "loading" && <p className="muted" role="status">正在載入圖磚…</p>}
      {mapState === "error" && (
        <Notice tone="error">
          <span role="alert">地圖樣式或圖磚載入失敗，請檢查 style.json 與圖磚來源。</span>
        </Notice>
      )}
      <div className="map-attribution" role="note">
        <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">
          © OpenStreetMap contributors
        </a>
      </div>
    </Page>
  );
}
