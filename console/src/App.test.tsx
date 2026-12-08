import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { App } from "./App";

describe("M1 Console authentication shell", () => {
  it("skip link focuses main without corrupting hash routes", () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 401 }));
    render(<MemoryRouter initialEntries={["/login"]}><App /></MemoryRouter>);
    fireEvent.click(screen.getByRole("link", { name: "跳至主要內容" }));
    expect(screen.getByRole("main")).toHaveFocus();
    expect(screen.getByRole("heading", { name: "管理登入" })).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "管理工作區" })).toBeNull();
  });

  it("opens the bare Console entry at public login without the workspace toolbar", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 401 }));
    render(<MemoryRouter initialEntries={["/"]}><App /></MemoryRouter>);
    expect(await screen.findByRole("heading", { name: "管理登入" })).toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "管理工作區" })).toBeNull();
  });

  it("shows an accessible 403 page without private account data", () => {
    render(<MemoryRouter initialEntries={["/403"]}><App /></MemoryRouter>);
    expect(screen.getByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("這個帳號不能使用此頁面");
    expect(screen.getByRole("link", { name: "切換帳號" })).toHaveAttribute("href", "/login");
    expect(screen.getByRole("link", { name: "回到總覽" })).toHaveAttribute("href", "/overview");
    expect(screen.queryByText(/座標：|經緯度|位置歷史/)).toBeNull();
  });

  it("completes the same-account password and MFA flow without storing bearer tokens", async () => {
    let accessCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        accessCalls++;
        if (accessCalls === 1) return { ok: false, status: 401 };
        return {
          ok: true,
          status: 200,
          json: async () => ({ instance_id: "synthetic-instance", role: "admin", capabilities: ["console.login"] }),
        };
      }
      if (path.endsWith("/admin/auth/login")) {
        return { ok: true, status: 200, json: async () => ({ mfa_required: true }) };
      }
      if (path.endsWith("/admin/auth/mfa/verify")) {
        return { ok: false, status: 204, json: async () => ({}) };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/login"]}><App /></MemoryRouter>);
    fireEvent.change(await screen.findByLabelText("帳號名稱"), { target: { value: "synthetic-admin" } });
    fireEvent.change(screen.getByLabelText("密碼"), { target: { value: "synthetic password" } });
    fireEvent.click(screen.getByRole("button", { name: "繼續" }));
    const code = await screen.findByLabelText("一次性驗證碼");
    expect(screen.queryByLabelText("密碼")).toBeNull();
    fireEvent.change(code, { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "驗證並登入" }));
    expect(await screen.findByText((_, element) => element?.textContent?.trim() === "已登入為 管理員")).toBeInTheDocument();
    const loginCall = fetcher.mock.calls.find(([input]) => String(input).includes("/admin/auth/login"));
    const verifyCall = fetcher.mock.calls.find(([input]) => String(input).includes("/admin/auth/mfa/verify"));
    expect(loginCall?.[1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      body: JSON.stringify({ username: "synthetic-admin", password: "synthetic password" }),
    });
    expect(verifyCall?.[1]).toMatchObject({
      credentials: "include",
      body: JSON.stringify({ code: "123456" }),
    });
    expect(localStorage.length).toBe(0);
  });

  it("shows the same generic denial for a User account", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return { ok: false, status: 401 };
      if (path.endsWith("/admin/auth/login")) return { ok: false, status: 401 };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/login"]}><App /></MemoryRouter>);
    fireEvent.change(await screen.findByLabelText("帳號名稱"), { target: { value: "synthetic-user" } });
    fireEvent.change(screen.getByLabelText("密碼"), { target: { value: "synthetic password" } });
    fireEvent.click(screen.getByRole("button", { name: "繼續" }));
    expect(await screen.findByText("帳號或密碼無效，或此帳號沒有管理權限。")).toBeInTheDocument();
    expect(screen.queryByLabelText("一次性驗證碼")).toBeNull();
  });

  it("uses same-origin base-path URLs and CSRF-protected cookie logout", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({ instance_id: "synthetic-instance", role: "owner", capabilities: [] }),
        };
      }
      if (path.endsWith("/admin/auth/logout")) return { ok: false, status: 204 };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    window.history.replaceState({}, "", "/services/orbit/console/#/login");
    render(<MemoryRouter initialEntries={["/login"]}><App /></MemoryRouter>);
    expect(await screen.findByText((_, element) => element?.textContent?.trim() === "已登入為 擁有者")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "登出" }));
    await waitFor(() => expect(screen.getByText("已登出。")).toBeInTheDocument());
    const logoutCall = fetcher.mock.calls.find(([input]) => String(input).includes("/admin/auth/logout"));
    expect(String(logoutCall?.[0])).toContain("/services/orbit/api/v1/admin/auth/logout");
    expect(logoutCall?.[1]).toMatchObject({
      credentials: "include",
      headers: { "X-CSRF-Token": "synthetic-csrf-token" },
    });
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
    window.history.replaceState({}, "", "/");
  });
  it("logs out directly from the workspace sidebar", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/auth/logout")) return { ok: false, status: 204 };
      return { ok: false, status: 401 };
    });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/services"]}><App /></MemoryRouter>);
    fireEvent.click(screen.getByRole("button", { name: "登出" }));
    expect(await screen.findByRole("heading", { name: "管理登入" })).toBeInTheDocument();
    const logoutCall = fetcher.mock.calls.find(([input]) => String(input).includes("/admin/auth/logout"));
    expect(logoutCall?.[1]).toMatchObject({ method: "POST", headers: { "X-CSRF-Token": "synthetic-csrf-token" } });
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("opens the overview after MFA when the account can read it", async () => {
    let accessCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        accessCalls++;
        if (accessCalls === 1) return { ok: false, status: 401 };
        return {
          ok: true,
          status: 200,
          json: async () => ({ instance_id: "synthetic-instance", role: "owner", capabilities: ["admin.overview.read"] }),
        };
      }
      if (path.endsWith("/admin/auth/login")) return { ok: true, status: 200, json: async () => ({ mfa_required: true }) };
      if (path.endsWith("/admin/auth/mfa/verify")) return { ok: false, status: 204 };
      return { ok: false, status: 503 };
    });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/login"]}><App /></MemoryRouter>);
    fireEvent.change(await screen.findByLabelText("帳號名稱"), { target: { value: "synthetic-owner" } });
    fireEvent.change(screen.getByLabelText("密碼"), { target: { value: "synthetic password" } });
    fireEvent.click(screen.getByRole("button", { name: "繼續" }));
    fireEvent.change(await screen.findByLabelText("一次性驗證碼"), { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "驗證並登入" }));
    expect(await screen.findByRole("navigation", { name: "管理工作區" })).toBeInTheDocument();
  });

  it("shows real liveness without invented metrics", async () => {
    const fetcher = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ status: "ok" }) });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/health"]}><App /></MemoryRouter>);
    expect(await screen.findByText("Orbit Server 正在運行")).toBeInTheDocument();
    expect(fetcher.mock.calls[0][1].credentials).toBe("omit");
  });
  it("routes the device summary through the capability-gated admin page", async () => {
    const fetcher = vi.fn(async () => ({
      ok: true,
      status: 200,
      json: async () => ({
        instance_id: "63c33fc7-fd12-41ca-9a1d-c3ff1885af80",
        role: "admin",
        capabilities: [],
      }),
    }));
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/devices"]}><App /></MemoryRouter>);
    expect(screen.getByRole("link", { name: "裝置" })).toHaveAttribute("href", "/devices");
    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });
  it.each([403, 500])("handles denied/error status %s", async (status) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status }));
    render(<MemoryRouter initialEntries={["/health"]}><App /></MemoryRouter>);
    expect(await screen.findByText(status === 403 ? /服務拒絕存取/ : /無法取得服務狀態/)).toBeInTheDocument();
  });
  it("handles network errors", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("network")));
    render(<MemoryRouter initialEntries={["/health"]}><App /></MemoryRouter>);
    expect(await screen.findByText(/無法取得服務狀態/)).toBeInTheDocument();
  });
  it("preserves deployment prefix and does not send credentials", async () => {
    window.history.replaceState({}, "", "/services/orbit/console/#/");
    const fetcher = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ status: "ok" }) });
    vi.stubGlobal("fetch", fetcher);
    render(<MemoryRouter initialEntries={["/health"]}><App /></MemoryRouter>);
    expect(await screen.findByText("Orbit Server 正在運行")).toBeInTheDocument();
    expect(fetcher.mock.calls[0][0].pathname).toBe("/services/orbit/health/live");
    expect(fetcher.mock.calls[0][1]).toMatchObject({ credentials: "omit", redirect: "error", cache: "no-store" });
    window.history.replaceState({}, "", "/");
  });
});
