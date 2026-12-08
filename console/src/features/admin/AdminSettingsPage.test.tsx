import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminSettingsPage } from "./AdminSettingsPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const SETTINGS = {
  registration_mode: "invite_only",
  registration_invite_code_configured: true,
  history_retention_max_days: 30,
  history_retention_enabled: false,
  map_style_url: null,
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
  return render(<MemoryRouter><AdminSettingsPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 settings status page", () => {
  it("checks capability first and renders non-secret deployment settings", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/settings")) return jsonResponse(SETTINGS);
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("僅限邀請")).toBeInTheDocument();
    expect(screen.getByText("共用邀請碼").nextElementSibling).toHaveTextContent("已設定");
    expect(screen.getByText("歷史保留上限").nextElementSibling).toHaveTextContent("30 天歷史功能未啟用");
    expect(screen.getByText("推播服務").nextElementSibling).toHaveTextContent("未設定");
    expect(screen.getByText(/修改後需重新啟動 API/)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(new URL(String(fetcher.mock.calls[0][0])).pathname).toMatch(/\/admin\/access\/me$/);
    expect(new URL(String(fetcher.mock.calls[1][0])).pathname).toMatch(/\/admin\/settings$/);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("does not fetch settings without admin.settings.read", async () => {
    const fetcher = vi.fn(async () => accessResponse(["admin.services.read"]));
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("rejects expanded settings responses instead of rendering secrets", async () => {
    const secret = "synthetic-invite-secret";
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...SETTINGS, invite_code: secret });
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText(secret)).toBeNull();
  });

  it("handles unauthenticated and offline states", async () => {
    const unauthenticated = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", unauthenticated);
    const { unmount } = renderPage();
    expect(await screen.findByText(/登入已過期/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    unmount();

    Object.defineProperty(navigator, "onLine", { configurable: true, value: false });
    const offline = vi.fn(async () => { throw new TypeError("network unavailable"); });
    vi.stubGlobal("fetch", offline);
    renderPage();
    expect(await screen.findByText("目前離線，連線後再重試。")).toBeInTheDocument();
  });
});
