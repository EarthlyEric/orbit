import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminServicesPage } from "./AdminServicesPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const CHECKED_AT = "2026-11-24T07:00:00Z";
const SERVICES = [
  { name: "api", status: "healthy", updated_at: CHECKED_AT },
  { name: "postgres", status: "healthy", updated_at: CHECKED_AT },
  { name: "redis", status: "down", updated_at: CHECKED_AT },
];

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function accessResponse(capabilities = ["admin.services.read"]) {
  return jsonResponse({
    instance_id: INSTANCE_ID,
    role: "admin",
    capabilities,
  });
}

function servicesResponse(items: unknown[] = SERVICES) {
  return jsonResponse({ items });
}

function renderPage() {
  return render(<MemoryRouter><AdminServicesPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 services health page", () => {
  it("checks capability first and renders only service health metadata", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/services")) return servicesResponse();
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("table", { name: "服務健康狀態" })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /PostgreSQL.*正常/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /Redis.*無法連線/ })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
    const accessURL = new URL(String(fetcher.mock.calls[0][0]));
    const servicesURL = new URL(String(fetcher.mock.calls[1][0]));
    expect(accessURL.pathname).toMatch(/\/api\/v1\/admin\/access\/me$/);
    expect(servicesURL.pathname).toMatch(/\/api\/v1\/admin\/services$/);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("does not fetch service details without admin.services.read", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse(["admin.audit.read"]);
      throw new Error("service status must not be requested without capability");
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("rejects expanded service data and never renders probe error details", async () => {
    const privateProbeError = "postgres://synthetic:secret@private-host";
    const expanded = [
      SERVICES[0],
      { ...SERVICES[1], connection_string: privateProbeError },
      SERVICES[2],
    ];
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/services")) return servicesResponse(expanded);
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText(privateProbeError)).toBeNull();
    expect(screen.getByRole("button", { name: "重試" })).toBeInTheDocument();
  });

  it("shows an explicit empty state and handles unauthenticated access", async () => {
    const emptyFetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return servicesResponse([]);
    });
    vi.stubGlobal("fetch", emptyFetcher);
    const { unmount } = renderPage();
    expect(await screen.findByText("目前沒有服務健康資料。")).toBeInTheDocument();
    unmount();

    const unauthenticatedFetcher = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", unauthenticatedFetcher);
    renderPage();
    expect(await screen.findByText(/登入已過期/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    expect(unauthenticatedFetcher).toHaveBeenCalledTimes(1);
  });
});
