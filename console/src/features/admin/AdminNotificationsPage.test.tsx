import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminNotificationsPage } from "./AdminNotificationsPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const NOT_CONFIGURED = {
  provider: "not_configured",
  queue_depth: 0,
  failed_5m: 0,
  generated_at: "2026-11-25T00:00:00Z",
};

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function accessResponse(capabilities = ["admin.notifications.read"]) {
  return jsonResponse({
    instance_id: INSTANCE_ID,
    role: "admin",
    capabilities,
  });
}

function renderPage() {
  return render(<MemoryRouter><AdminNotificationsPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 notification status page", () => {
  it("checks capability first and clearly reports that no provider is configured", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/notifications")) {
        expect(init).toMatchObject({
          credentials: "include",
          redirect: "error",
          cache: "no-store",
        });
        return jsonResponse(NOT_CONFIGURED);
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("未設定")).toBeInTheDocument();
    expect(screen.getAllByText("0", { selector: ".stat-value" })).toHaveLength(2);
    expect(screen.getByText(/App 收不到推播通知/)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("does not request push status without admin.notifications.read", async () => {
    const fetcher = vi.fn(async () => accessResponse(["admin.backups.read"]));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("rejects message content and unknown response fields", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...NOT_CONFIGURED, message_body: "synthetic-private-message" });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText("synthetic-private-message")).toBeNull();
  });

  it("does not label a provider as healthy when it is not configured", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...NOT_CONFIGURED, provider: "fcm" });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText("fcm")).toBeNull();
  });

  it("does not make a status request without an admin session", async () => {
    const fetcher = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("登入已過期，請重新登入。")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    expect(fetcher).toHaveBeenCalledTimes(1);
  });
});
