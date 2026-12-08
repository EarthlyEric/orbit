import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminOverviewPage } from "./AdminOverviewPage";

const overview = {
  active_devices: 0,
  ws_connections: 3,
  location_ingest_5m: 7,
  generated_at: "2026-11-24T12:00:00Z",
};

function response(status: number, body?: unknown) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function mountPage() {
  return render(<MemoryRouter><AdminOverviewPage /></MemoryRouter>);
}

afterEach(() => {
  window.history.replaceState({}, "", "/");
});

describe("ADMIN-02 aggregate overview", () => {
  it.each([
    ["owner", "擁有者"],
    ["admin", "管理員"],
  ] as const)("loads actual aggregate metrics for %s without personal location data", async (role, label) => {
    window.history.replaceState({}, "", "/services/orbit/console/#/");
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        return response(200, {
          instance_id: "12345678-1234-1234-1234-123456789012",
          role,
          capabilities: ["admin.overview.read"],
        });
      }
      if (path.endsWith("/admin/overview")) {
        return response(200, {
          ...overview,
          latitude: 25.04,
          longitude: 121.56,
          user_email: "private@example.invalid",
        });
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    mountPage();

    expect(await screen.findByRole("heading", { name: "總覽" })).toBeInTheDocument();
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(screen.getByText("0")).toBeInTheDocument();
    expect(screen.getByText("3")).toBeInTheDocument();
    expect(screen.getByText("7")).toBeInTheDocument();
    expect(screen.getByText("近 2 分鐘有回報")).toBeInTheDocument();
    expect(screen.getByText("目前的 WebSocket 連線")).toBeInTheDocument();
    expect(screen.getByText("近 5 分鐘")).toBeInTheDocument();
    expect(screen.queryByText(/25\.04|121\.56|private@example/)).toBeNull();
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect(String(fetcher.mock.calls[0][0])).toContain("/services/orbit/api/v1/admin/access/me");
    expect(fetcher.mock.calls[0][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
    expect(fetcher.mock.calls[1][1]?.headers).toEqual({ Accept: "application/json" });
  });

  it("does not request overview for an unauthenticated account", async () => {
    const fetcher = vi.fn().mockResolvedValue(response(401));
    vi.stubGlobal("fetch", fetcher);

    mountPage();

    expect(await screen.findByText("登入已過期，請重新登入。")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("does not fetch aggregates when the server capability hint is absent", async () => {
    const fetcher = vi.fn().mockResolvedValue(response(200, {
      instance_id: "12345678-1234-1234-1234-123456789012",
      role: "admin",
      capabilities: [],
    }));
    vi.stubGlobal("fetch", fetcher);

    mountPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("honors a server-side 403 from the aggregate endpoint", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).endsWith("/admin/access/me")) {
        return response(200, {
          instance_id: "12345678-1234-1234-1234-123456789012",
          role: "owner",
          capabilities: ["admin.overview.read"],
        });
      }
      return response(403);
    });
    vi.stubGlobal("fetch", fetcher);

    mountPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("shows a retryable error for a failed overview request", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).endsWith("/admin/access/me")) {
        return response(200, {
          instance_id: "12345678-1234-1234-1234-123456789012",
          role: "admin",
          capabilities: ["admin.overview.read"],
        });
      }
      return response(500);
    });
    vi.stubGlobal("fetch", fetcher);

    mountPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重試" })).toBeInTheDocument();
  });

  it("reports offline state instead of rendering placeholder metrics", async () => {
    const descriptor = Object.getOwnPropertyDescriptor(window.navigator, "onLine");
    Object.defineProperty(window.navigator, "onLine", { configurable: true, value: false });
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("network")));

    mountPage();

    expect(await screen.findByText("目前離線，連線後再重試。")).toBeInTheDocument();
    expect(screen.queryByText("0")).toBeNull();
    if (descriptor) Object.defineProperty(window.navigator, "onLine", descriptor);
    else delete (window.navigator as { onLine?: boolean }).onLine;
  });
});
