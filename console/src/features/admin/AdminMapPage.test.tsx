import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminMapPage, isSafeMapStyleURL } from "./AdminMapPage";

vi.mock("maplibre-gl", () => {
  class FakeMap {
    private handlers = new Map<string, () => void>();
    private readonly style: string;

    constructor(options: { style: string }) {
      this.style = options.style;
    }

    addControl() {}

    once(event: string, handler: () => void) {
      this.handlers.set(event, handler);
      queueMicrotask(() => {
        if (this.style.includes("/broken/")) this.handlers.get("error")?.();
        else this.handlers.get(event)?.();
      });
    }

    on(event: string, handler: () => void) {
      this.handlers.set(event, handler);
    }

    remove() {}
  }

  class FakeAttributionControl {
    constructor(_options: unknown) {}
  }

  return { Map: FakeMap, AttributionControl: FakeAttributionControl };
});

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const SETTINGS = {
  registration_mode: "invite_only",
  registration_invite_code_configured: true,
  history_retention_max_days: 30,
  history_retention_enabled: false,
  map_style_url: "https://tiles.example.invalid/orbit/style.json",
  push_provider_configured: false,
  requires_redeploy: true,
};

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function accessResponse(capabilities = ["admin.settings.read"]) {
  return jsonResponse({ instance_id: INSTANCE_ID, role: "admin", capabilities });
}

function renderPage() {
  return render(<MemoryRouter><AdminMapPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("MAP-01 MapLibre style preview", () => {
  it("accepts only credential-free HTTPS style URLs", () => {
    expect(isSafeMapStyleURL("https://tiles.example.invalid/orbit/style.json")).toBe(true);
    expect(isSafeMapStyleURL("http://tiles.example.invalid/orbit/style.json")).toBe(false);
    expect(isSafeMapStyleURL("https://user:secret@tiles.example.invalid/style.json")).toBe(false);
    expect(isSafeMapStyleURL("https://tiles.example.invalid/style.json?token=secret")).toBe(false);
    expect(isSafeMapStyleURL("https://tiles.example.invalid/style.json#fragment")).toBe(false);
  });

  it("renders a no-style state without requesting a map", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...SETTINGS, map_style_url: null });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText(/尚未設定地圖樣式 URL/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "查看設定" })).toHaveAttribute("href", "/settings");
  });

  it("keeps the preview synthetic and exposes attribution", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse(SETTINGS);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("img", { name: /不含任何位置/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "© OpenStreetMap contributors" })).toHaveAttribute(
      "href",
      "https://www.openstreetmap.org/copyright",
    );
    expect(screen.getByText(/確認自架地圖樣式/)).toBeInTheDocument();
  });

  it("fails closed for unsafe URLs and MapLibre load errors", async () => {
    const unsafeFetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...SETTINGS, map_style_url: "https://tiles.example.invalid/style.json?token=secret" });
    });
    vi.stubGlobal("fetch", unsafeFetcher);
    renderPage();
    expect(await screen.findByText(/地圖樣式設定無效或無法載入/)).toBeInTheDocument();

    const errorFetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...SETTINGS, map_style_url: "https://tiles.example.invalid/broken/style.json" });
    });
    vi.stubGlobal("fetch", errorFetcher);
    renderPage();
    expect(await screen.findByRole("alert")).toHaveTextContent(/圖磚載入失敗/);
  });
});
