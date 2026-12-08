import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminInvitationsPage } from "./AdminInvitationsPage";

const INVITATION_ID = "3f92a8a6-5a3a-4b66-9f8f-4f4bf4a1bb12";
const CREATOR_ID = "a7a0e479-34ab-47f2-97a4-4ca587f53b55";
const INVITATION_CODE = "Abcdefghijklmnopqrstu_";
const INSTANCE_ID = "63c33fc7-fd12-41ca-9a1d-c3ff1885af80";

function policyResponse(registration_mode = "invite_only", invitation_creators = "allowlist") {
  return { ok: true, status: 200, json: async () => ({ registration_mode, invitation_creators }) };
}

function accessResponse(capabilities = ["admin.invitations.manage"]) {
  return {
    ok: true,
    status: 200,
    json: async () => ({
      instance_id: INSTANCE_ID,
      role: "admin",
      capabilities,
    }),
  };
}

function invitation(overrides: Partial<Record<string, unknown>> = {}) {
  return {
    id: INVITATION_ID,
    creator_id: CREATOR_ID,
    created_at: "2026-11-20T07:00:00Z",
    expires_at: "2099-11-20T07:00:00Z",
    max_uses: 1,
    use_count: 0,
    revoked_at: null,
    consumed_at: null,
    ...overrides,
  };
}

function renderPage() {
  return render(<MemoryRouter><AdminInvitationsPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("INVITE-04 Console invitation management", () => {
  it("checks capability and renders only invitation metadata", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/registration-policy")) return policyResponse();
      if (path.endsWith("/registration-invitations")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            items: [{
              ...invitation(),
              code: INVITATION_CODE,
              latitude: 47.6,
              longitude: -122.3,
              place: "Private Home",
            }],
          }),
        };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("table", { name: "邀請清單" })).toBeInTheDocument();
    expect(screen.getByText("有效")).toBeInTheDocument();
    expect(screen.queryByText(INVITATION_CODE)).toBeNull();
    expect(screen.queryByText("Private Home")).toBeNull();
    expect(screen.queryByText("47.6")).toBeNull();
    expect(fetcher).toHaveBeenCalledTimes(3);
    const listCall = new URL(String(fetcher.mock.calls[1][0]));
    expect(listCall.pathname).toMatch(/\/api\/v1\/registration-invitations$/);
    expect(listCall.searchParams.get("limit")).toBe("50");
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("does not request invitations without the management capability", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse([]);
      throw new Error("invitation list must not be requested");
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("creates an invitation and exposes the opaque code only in the one-time result", async () => {
    let listCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/registration-policy")) return policyResponse();
      if (path.endsWith("/registration-invitations") && init?.method === "POST") {
        expect(init.body).toBe(JSON.stringify({ expires_in_seconds: 604800 }));
        return {
          ok: true,
          status: 201,
          json: async () => ({ ...invitation(), code: INVITATION_CODE }),
        };
      }
      if (path.endsWith("/registration-invitations")) {
        listCalls++;
        return { ok: true, status: 200, json: async () => ({ items: [] }) };
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();
    await screen.findByText("目前沒有註冊邀請。");
    fireEvent.click(screen.getByRole("button", { name: "建立邀請" }));

    const link = await screen.findByText(/^orbit:\/\/invite\?/);
    const parsed = new URL(link.textContent ?? "");
    expect([...parsed.searchParams.keys()].sort()).toEqual(["code", "instance_id", "server"]);
    expect(parsed.searchParams.get("code")).toBe(INVITATION_CODE);
    expect(parsed.searchParams.get("instance_id")).toBe(INSTANCE_ID);
    expect(parsed.searchParams.get("server")).toBe(window.location.origin);
    expect(screen.getByRole("img", { name: "邀請 QR code" })).toBeInTheDocument();
    expect(screen.getByText(/只會顯示這一次/)).toBeInTheDocument();
    await waitFor(() => expect(listCalls).toBe(2));
  });

  it("revokes an active invitation with the admin CSRF header for cookie sessions", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    let listCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input));
      if (url.pathname.endsWith("/admin/access/me")) return accessResponse();
      if (url.pathname.endsWith("/admin/registration-policy")) return policyResponse();
      if (url.pathname.endsWith(`/registration-invitations/${INVITATION_ID}`)) {
        expect(init).toMatchObject({
          method: "DELETE",
          credentials: "include",
          redirect: "error",
          cache: "no-store",
        });
        expect((init?.headers as Record<string, string> | undefined)?.["X-CSRF-Token"]).toBe("synthetic-csrf-token");
        return { ok: false, status: 204 };
      }
      if (url.pathname.endsWith("/registration-invitations")) {
        listCalls++;
        return { ok: true, status: 200, json: async () => ({ items: listCalls === 1 ? [invitation()] : [] }) };
      }
      throw new Error(`unexpected endpoint ${url.pathname}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: /撤銷/ }));

    expect(await screen.findByText("邀請已撤銷。")).toBeInTheDocument();
    await waitFor(() => expect(listCalls).toBe(2));
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("hides invitation creation outside invite-only mode", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse(["admin.invitations.manage", "admin.settings.write"]);
      if (path.endsWith("/admin/registration-policy")) return policyResponse("open", "allowlist");
      if (path.endsWith("/registration-invitations")) return { ok: true, status: 200, json: async () => ({ items: [] }) };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("目前開放註冊，不需要邀請。")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "建立邀請" })).toBeNull();
    expect(screen.queryByRole("group", { name: "誰可以產生邀請" })).toBeNull();
  });

  it("lets an Admin change only who may invite, not the registration mode", async () => {
    const originalCookie = Object.getOwnPropertyDescriptor(document, "cookie");
    Object.defineProperty(document, "cookie", {
      configurable: true,
      value: "__Host-orbit-admin-csrf=synthetic-csrf-token",
    });
    let putBody: unknown = null;
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/registration-policy") && init?.method === "PUT") {
        expect((init.headers as Record<string, string>)["X-CSRF-Token"]).toBe("synthetic-csrf-token");
        putBody = JSON.parse(String(init.body));
        return { ok: true, status: 200, json: async () => ({ registration_mode: "invite_only", invitation_creators: "all_users" }) };
      }
      if (path.endsWith("/admin/registration-policy")) return policyResponse();
      if (path.endsWith("/registration-invitations")) return { ok: true, status: 200, json: async () => ({ items: [] }) };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("radio", { name: /開放註冊/ })).toBeDisabled();
    expect(screen.getByText("只有擁有者可以變更註冊方式。")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: /所有使用者/ }));
    const save = screen.getByRole("button", { name: "儲存" });
    expect(save).toBeDisabled();
    fireEvent.change(screen.getByLabelText("變更理由"), { target: { value: "讓成員邀請朋友" } });
    fireEvent.click(save);

    expect(await screen.findByText("已更新註冊與邀請設定。")).toBeInTheDocument();
    expect(putBody).toEqual({ registration_mode: "invite_only", invitation_creators: "all_users", reason: "讓成員邀請朋友" });
    expect(screen.getByRole("radio", { name: /所有使用者/ })).toBeChecked();
    if (originalCookie) Object.defineProperty(document, "cookie", originalCookie);
    else delete (document as unknown as { cookie?: string }).cookie;
  });

  it("explains a rejected policy change without applying it", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse(["admin.invitations.manage", "admin.settings.write"]);
      if (path.endsWith("/admin/registration-policy") && init?.method === "PUT") return { ok: false, status: 403 };
      if (path.endsWith("/admin/registration-policy")) return policyResponse();
      if (path.endsWith("/registration-invitations")) return { ok: true, status: 200, json: async () => ({ items: [] }) };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    fireEvent.click(await screen.findByRole("radio", { name: /開放註冊/ }));
    fireEvent.change(screen.getByLabelText("變更理由"), { target: { value: "Synthetic launch" } });
    fireEvent.click(screen.getByRole("button", { name: "儲存" }));

    expect(await screen.findByText(/變更遭拒/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "建立邀請" })).toBeInTheDocument();
  });

  it("rejects a malformed registration policy response", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/registration-policy")) {
        return { ok: true, status: 200, json: async () => ({ registration_mode: "public", invitation_creators: "allowlist" }) };
      }
      if (path.endsWith("/registration-invitations")) return { ok: true, status: 200, json: async () => ({ items: [] }) };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "建立邀請" })).toBeNull();
  });
});
