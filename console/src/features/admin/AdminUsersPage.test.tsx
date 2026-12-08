import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminUsersPage } from "./AdminUsersPage";

const USER_ID = "3f92a8a6-5a3a-4b66-9f8f-4f4bf4a1bb12";
const NEXT_CURSOR = "a7a0e479-34ab-47f2-97a4-4ca587f53b55";

function accessResponse(capabilities = ["admin.users.status"]) {
  return {
    ok: true,
    status: 200,
    json: async () => ({ instance_id: "synthetic-instance-id", role: "admin", capabilities }),
  };
}

function userPage(status: "active" | "suspended" = "active", nextCursor: string | null = null) {
  return {
    ok: true,
    status: 200,
    json: async () => ({
      items: [{
         id: USER_ID,
         display_name: "Synthetic User",
         status,
         can_invite_users: false,
         created_at: "2026-11-20T07:00:00Z",
        email: "private@example.invalid",
        latitude: 47.6,
        longitude: -122.3,
        speed_kph: 12,
        current_place: "Private Home",
      }],
      next_cursor: nextCursor,
    }),
  };
}

function renderPage() {
  return render(<MemoryRouter><AdminUsersPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-03 user management", () => {
  it("checks server capability before fetching and renders only the minimal user fields", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users")) return userPage();
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("table", { name: "使用者清單" })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /Synthetic User/ })).toBeInTheDocument();
    expect(screen.getByText("正常")).toBeInTheDocument();
    expect(screen.queryByText("private@example.invalid")).toBeNull();
    expect(screen.queryByText("Private Home")).toBeNull();
    expect(screen.queryByText("47.6")).toBeNull();
    expect(screen.queryByText("12")).toBeNull();
    expect(fetcher).toHaveBeenCalledTimes(2);
    const listCall = new URL(String(fetcher.mock.calls[1][0]));
    expect(listCall.pathname).toMatch(/\/api\/v1\/admin\/users$/);
    expect(listCall.searchParams.get("limit")).toBe("50");
    expect(listCall.searchParams.has("cursor")).toBe(false);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("does not fetch the user list when access is unauthenticated or lacks capability", async () => {
    const fetcher = vi.fn(async () => ({ ok: false, status: 401 }));
    vi.stubGlobal("fetch", fetcher);
    const { unmount } = renderPage();
    expect(await screen.findByText(/登入已過期/)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
    unmount();

    const noCapabilityFetcher = vi.fn(async (input: RequestInfo | URL) => {
      if (new URL(String(input)).pathname.endsWith("/admin/access/me")) return accessResponse([]);
      throw new Error("user list must not be requested without capability");
    });
    vi.stubGlobal("fetch", noCapabilityFetcher);
    renderPage();
    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(noCapabilityFetcher).toHaveBeenCalledTimes(1);
  });

  it("uses cursor pagination returned by the server", async () => {
    let listCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users")) {
        listCalls++;
        return userPage("active", listCalls === 1 ? NEXT_CURSOR : null);
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "下一頁" }));
    await waitFor(() => expect(listCalls).toBe(2));
    const listCallsWithCursor = fetcher.mock.calls
      .filter(([input]) => new URL(String(input)).pathname.endsWith("/admin/users"));
    expect(new URL(String(listCallsWithCursor[1][0])).searchParams.get("cursor")).toBe(NEXT_CURSOR);
  });

  it("opens a confirmation dialog that can be cancelled without sending a mutation", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users") && !init?.method) return userPage();
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "停權 Synthetic User" }));
    const dialog = screen.getByRole("dialog", { name: "停權 Synthetic User？" });
    expect(screen.getByLabelText("操作理由（5–250 字）")).toHaveFocus();
    expect(screen.getByRole("button", { name: "確認停權" })).toBeDisabled();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(dialog).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "停權 Synthetic User" }));
    fireEvent.click(screen.getByRole("button", { name: "取消" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("submits a CSRF-protected status change with a reason and reloads the server state", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    let currentStatus: "active" | "suspended" = "active";
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users") && init?.method !== "POST") return userPage(currentStatus);
      if (path.endsWith(`/admin/users/${USER_ID}/suspend`)) {
        currentStatus = "suspended";
        return { ok: false, status: 204 };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "停權 Synthetic User" }));
    fireEvent.change(screen.getByLabelText("操作理由（5–250 字）"), {
      target: { value: "Confirmed support review" },
    });
    fireEvent.click(screen.getByRole("button", { name: "確認停權" }));

    expect(await screen.findByText("已停權：Synthetic User")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "恢復 Synthetic User" })).toBeInTheDocument();
    const suspendCall = fetcher.mock.calls.find(([input]) => String(input).endsWith(`/admin/users/${USER_ID}/suspend`));
    expect(suspendCall?.[1]).toMatchObject({
      method: "POST",
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-CSRF-Token": "synthetic-csrf-token",
      },
      body: JSON.stringify({ reason: "Confirmed support review" }),
    });
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("allows invitation capability holders to change a User's invitation permission", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        return accessResponse(["admin.users.status", "admin.invitations.manage"]);
      }
      if (path.endsWith("/admin/users") && init?.method !== "PUT") return userPage();
      if (path.endsWith(`/admin/users/${USER_ID}/invitation-permission`)) {
        return { ok: false, status: 204 };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "授予邀請權限 Synthetic User" }));
    fireEvent.change(screen.getByLabelText("操作理由（5–250 字）"), {
      target: { value: "Enable trusted onboarding" },
    });
    fireEvent.click(screen.getByRole("button", { name: "確認授予邀請權限" }));

    expect(await screen.findByText("已授予邀請權限：Synthetic User")).toBeInTheDocument();
    const permissionCall = fetcher.mock.calls.find(([input]) =>
      String(input).endsWith(`/admin/users/${USER_ID}/invitation-permission`));
    expect(permissionCall?.[1]).toMatchObject({
      method: "PUT",
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-CSRF-Token": "synthetic-csrf-token",
      },
      body: JSON.stringify({
        can_invite_users: true,
        reason: "Enable trusted onboarding",
      }),
    });
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("hides the reset action without admin.users.password_reset", async () => {
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users")) return userPage();
      throw new Error(`unexpected endpoint ${path}`);
    }));
    renderPage();

    expect(await screen.findByRole("button", { name: "停權 Synthetic User" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /密碼重設碼/ })).not.toBeInTheDocument();
  });

  it("issues a one-time reset code with reason and CSRF, shows a local QR and countdown, and revokes it", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const code = "ABCD-EFGH-JKMN-PQRS";
    const expiresAt = new Date(Date.now() + 30 * 60 * 1000).toISOString();
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        return accessResponse(["admin.users.status", "admin.users.password_reset"]);
      }
      if (path.endsWith("/admin/users")) return userPage();
      if (path.endsWith(`/admin/users/${USER_ID}/password-reset-codes`) && init?.method === "POST") {
        return { ok: true, status: 201, json: async () => ({ code, expires_at: expiresAt }) };
      }
      if (path.endsWith(`/admin/users/${USER_ID}/password-reset-codes`) && init?.method === "DELETE") {
        return { ok: false, status: 204 };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "發出密碼重設碼給 Synthetic User" }));
    const confirm = screen.getByRole("button", { name: "發出重設碼" });
    expect(confirm).toBeDisabled();
    fireEvent.change(screen.getByLabelText("操作理由（5–250 字）"), {
      target: { value: "Lost password and recovery codes" },
    });
    fireEvent.click(confirm);

    expect(await screen.findByText(code)).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "密碼重設 QR code" })).toBeInTheDocument();
    expect(screen.getByRole("timer")).toHaveTextContent(/剩下 (30:00|29:5\d) 失效/);
    const issueCall = fetcher.mock.calls.find(([input, init]) =>
      String(input).endsWith(`/admin/users/${USER_ID}/password-reset-codes`) && init?.method === "POST");
    expect(issueCall?.[1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-CSRF-Token": "synthetic-csrf-token",
      },
      body: JSON.stringify({ reason: "Lost password and recovery codes" }),
    });

    fireEvent.click(screen.getByRole("button", { name: "撤銷重設碼" }));
    expect(await screen.findByText("已撤銷重設碼：Synthetic User")).toBeInTheDocument();
    expect(screen.queryByText(code)).not.toBeInTheDocument();
    const revokeCall = fetcher.mock.calls.find(([input, init]) =>
      String(input).endsWith(`/admin/users/${USER_ID}/password-reset-codes`) && init?.method === "DELETE");
    expect(revokeCall?.[1]).toMatchObject({
      credentials: "include",
      headers: { "X-CSRF-Token": "synthetic-csrf-token" },
    });
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("drops an already expired reset code instead of showing it", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const code = "ABCD-EFGH-JKMN-PQRS";
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) {
        return accessResponse(["admin.users.status", "admin.users.password_reset"]);
      }
      if (path.endsWith("/admin/users")) return userPage();
      if (path.endsWith(`/admin/users/${USER_ID}/password-reset-codes`) && init?.method === "POST") {
        return { ok: true, status: 201, json: async () => ({ code, expires_at: "2020-01-01T00:00:00Z" }) };
      }
      throw new Error(`unexpected endpoint ${path}`);
    }));
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "發出密碼重設碼給 Synthetic User" }));
    fireEvent.change(screen.getByLabelText("操作理由（5–250 字）"), {
      target: { value: "Lost password and recovery codes" },
    });
    fireEvent.click(screen.getByRole("button", { name: "發出重設碼" }));

    expect(await screen.findByText("重設碼已過期。需要的話請重新發出。")).toBeInTheDocument();
    expect(screen.queryByText(code)).not.toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "密碼重設 QR code" })).not.toBeInTheDocument();
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("explains recent-MFA rejection without treating the mutation as successful", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/users")) return userPage();
      if (path.endsWith(`/admin/users/${USER_ID}/suspend`)) return { ok: false, status: 403 };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "停權 Synthetic User" }));
    fireEvent.change(screen.getByLabelText("操作理由（5–250 字）"), {
      target: { value: "Confirmed support review" },
    });
    fireEvent.click(screen.getByRole("button", { name: "確認停權" }));

    expect(await screen.findByText(/距上次 MFA 驗證已超過 5 分鐘/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "安全登出後重新登入" })).toHaveAttribute("href", "/login");
    expect(screen.getByText("正常")).toBeInTheDocument();
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("shows retryable list errors and an explicit empty state", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return { ok: false, status: 500 };
    });
    vi.stubGlobal("fetch", fetcher);
    const { unmount } = renderPage();
    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "重試" })).toBeInTheDocument();
    unmount();

    const emptyFetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return { ok: true, status: 200, json: async () => ({ items: [], next_cursor: null }) };
    });
    vi.stubGlobal("fetch", emptyFetcher);
    renderPage();
    expect(await screen.findByText("目前沒有一般 User。")).toBeInTheDocument();
  });
});
