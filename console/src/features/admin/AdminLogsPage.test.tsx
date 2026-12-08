import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminLogsPage } from "./AdminLogsPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const ACCESS = {
  instance_id: INSTANCE_ID,
  role: "admin",
  capabilities: ["admin.logs.read"],
};
const FIRST_PAGE = {
  status: "configured",
  items: [{
    id: "8",
    event_code: "http.request.completed",
    level: "info",
    occurred_at: "2026-11-25T00:00:00Z",
    duration_ms: 23,
  }],
  next_cursor: "8",
};
const OLDER_PAGE = {
  status: "configured",
  items: [{
    id: "7",
    event_code: "server.started",
    level: "info",
    occurred_at: "2026-11-24T23:00:00Z",
  }],
  next_cursor: null,
};

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function renderPage() {
  return render(<MemoryRouter><AdminLogsPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 safe logs page", () => {
  it("checks capability first and renders sanitized events with cursor paging", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input));
      expect(init).toMatchObject({
        credentials: "include",
        redirect: "error",
        cache: "no-store",
      });
      if (url.pathname.endsWith("/admin/access/me")) return jsonResponse(ACCESS);
      if (url.pathname.endsWith("/admin/logs")) {
        return jsonResponse(url.searchParams.get("cursor") === "8" ? OLDER_PAGE : FIRST_PAGE);
      }
      throw new Error(`unexpected endpoint ${url.pathname}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("API 請求完成")).toBeInTheDocument();
    expect(screen.getByText("23 ms")).toBeInTheDocument();
    expect(screen.getByText(/伺服器重啟後清空/)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole("button", { name: "下一頁" }));
    expect(await screen.findByText("伺服器啟動")).toBeInTheDocument();
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(4));
    const logsURL = new URL(String(fetcher.mock.calls[3]?.[0]));
    expect(logsURL.searchParams.get("cursor")).toBe("8");
  });

  it("does not request logs without admin.logs.read", async () => {
    const fetcher = vi.fn(async () => jsonResponse({
      ...ACCESS,
      capabilities: ["admin.backups.read"],
    }));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("rejects raw messages and unexpected response fields", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input));
      if (url.pathname.endsWith("/admin/access/me")) return jsonResponse(ACCESS);
      return jsonResponse({
        ...FIRST_PAGE,
        items: [{
          ...FIRST_PAGE.items[0],
          message: "synthetic-private-token",
        }],
      });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText("synthetic-private-token")).toBeNull();
  });

  it("rejects unknown event codes", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input));
      if (url.pathname.endsWith("/admin/access/me")) return jsonResponse(ACCESS);
      return jsonResponse({
        ...FIRST_PAGE,
        items: [{ ...FIRST_PAGE.items[0], event_code: "user.location.read" }],
      });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
  });

  it("explains an unavailable feed without inventing log entries", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input));
      if (url.pathname.endsWith("/admin/access/me")) return jsonResponse(ACCESS);
      return jsonResponse({ status: "not_configured", items: [], next_cursor: null });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText(/尚未設定日誌來源/)).toBeInTheDocument();
    expect(screen.queryByText("API 請求完成")).toBeNull();
  });

  it("does not request logs without an admin session", async () => {
    const fetcher = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("登入已過期，請重新登入。")).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });
});
