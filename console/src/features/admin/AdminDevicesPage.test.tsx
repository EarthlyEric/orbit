import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminDevicesPage } from "./AdminDevicesPage";

const FIRST_REF = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const SECOND_REF = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210";

function accessResponse(capabilities = ["admin.devices.read"]) {
  return {
    ok: true,
    status: 200,
    json: async () => ({
      instance_id: "63c33fc7-fd12-41ca-9a1d-c3ff1885af80",
      role: "admin",
      capabilities,
    }),
  };
}

function devicePage(
  deviceRef = FIRST_REF,
  nextCursor: string | null = null,
  batteryPct: number | null = null,
) {
  return {
    ok: true,
    status: 200,
    json: async () => ({
      items: [{
        device_ref: deviceRef,
        platform: "android",
        app_version: "0.4.1",
        status: "active",
        last_seen_at: "2026-11-24T12:00:00Z",
        battery_pct: batteryPct,
      }],
      next_cursor: nextCursor,
    }),
  };
}

function renderPage() {
  return render(<MemoryRouter><AdminDevicesPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-03 device summaries", () => {
  it("checks capability before fetching and renders only the privacy-minimized summary", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/devices")) return devicePage(FIRST_REF, null, 73);
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("table", { name: "裝置清單" }))
      .toBeInTheDocument();
    expect(screen.getByRole("row", { name: /0123456789ab/ })).toBeInTheDocument();
    expect(screen.getByText("已註冊")).toBeInTheDocument();
    expect(screen.getByText("73%")).toBeInTheDocument();
    expect(screen.getByText(/匿名代號/)).toBeInTheDocument();
    expect(screen.queryByText(/Private Home|private@example|device-uuid|user_id/)).toBeNull();
    expect(fetcher).toHaveBeenCalledTimes(2);

    const listCall = new URL(String(fetcher.mock.calls[1][0]));
    expect(listCall.pathname).toMatch(/\/api\/v1\/admin\/devices$/);
    expect(listCall.searchParams.get("limit")).toBe("50");
    expect(listCall.searchParams.has("cursor")).toBe(false);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("does not request devices without the server capability", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      if (new URL(String(input)).pathname.endsWith("/admin/access/me")) {
        return accessResponse([]);
      }
      throw new Error("device list must not be requested without capability");
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("uses opaque server-side cursors for next and previous pages", async () => {
    const listURLs: URL[] = [];
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input));
      if (url.pathname.endsWith("/admin/access/me")) return accessResponse();
      if (url.pathname.endsWith("/admin/devices")) {
        listURLs.push(url);
        return url.searchParams.get("cursor") === FIRST_REF
          ? devicePage(SECOND_REF)
          : devicePage(FIRST_REF, FIRST_REF);
      }
      throw new Error(`unexpected endpoint ${url.pathname}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();
    expect(await screen.findByRole("row", { name: /0123456789ab/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "下一頁" }));
    expect(await screen.findByRole("row", { name: /fedcba987654/ })).toBeInTheDocument();
    expect(await screen.findByText("第 2 頁")).toBeInTheDocument();
    expect(listURLs[1]?.searchParams.get("cursor")).toBe(FIRST_REF);

    fireEvent.click(screen.getByRole("button", { name: "上一頁" }));
    expect(await screen.findByText("第 1 頁")).toBeInTheDocument();
    await waitFor(() => expect(listURLs.at(-1)?.searchParams.has("cursor")).toBe(false));
  });

  it("rejects responses that include identity or extra sensitive fields", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/devices")) {
        const response = devicePage();
        const body = await response.json();
        const bodyWithExtraFields: unknown = {
          ...body,
          items: [{ ...body.items[0], user_id: "private-user-id", name: "Private Phone" }],
        };
        return { ...response, json: async () => bodyWithExtraFields };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText("Private Phone")).toBeNull();
    expect(screen.queryByText("private-user-id")).toBeNull();
  });

  it("shows unauthenticated and offline states", async () => {
    const unauthenticated = vi.fn(async () => ({ ok: false, status: 401 }));
    vi.stubGlobal("fetch", unauthenticated);
    const first = renderPage();
    expect(await screen.findByText(/登入已過期/)).toBeInTheDocument();
    first.unmount();

    vi.stubGlobal("navigator", { onLine: false });
    vi.stubGlobal("fetch", vi.fn(async () => { throw new Error("network unavailable"); }));
    renderPage();
    expect(await screen.findByText("目前離線，連線後再重試。")).toBeInTheDocument();
  });
});
