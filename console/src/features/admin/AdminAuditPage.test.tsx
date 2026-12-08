import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminAuditPage } from "./AdminAuditPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const ACTOR_ID = "3f92a8a6-5a3a-4b66-9f8f-4f4bf4a1bb12";
const TARGET_ID = "a7a0e479-34ab-47f2-97a4-4ca587f53b55";
const NEXT_CURSOR = "9007199254740993";
const EVENT = {
  id: "9223372036854775806",
  actor_id: ACTOR_ID,
  action: "admin.user.suspended",
  target_type: "user",
  target_id: TARGET_ID,
  result: "success",
  request_id: "request-synthetic-12345678901234567890",
  occurred_at: "2026-11-24T07:00:00Z",
};

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function accessResponse(capabilities = ["admin.audit.read"]) {
  return jsonResponse({
    instance_id: INSTANCE_ID,
    role: "admin",
    capabilities,
  });
}

function auditResponse(
  events: unknown[] = [EVENT],
  nextCursor: string | null = null,
) {
  return jsonResponse({ items: events, next_cursor: nextCursor });
}

function renderPage() {
  return render(<MemoryRouter><AdminAuditPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 audit page", () => {
  it("checks the audit capability before fetching and renders only the strict safe DTO", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) return auditResponse();
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("table", { name: "管理操作紀錄" })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /使用者停權/ })).toBeInTheDocument();
    expect(screen.getByText("成功")).toBeInTheDocument();
    expect(screen.getByText(EVENT.id)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
    const auditCall = new URL(String(fetcher.mock.calls[1][0]));
    expect(auditCall.pathname).toMatch(/\/api\/v1\/admin\/audit-events$/);
    expect(auditCall.searchParams.get("limit")).toBe("50");
    expect(auditCall.searchParams.has("cursor")).toBe(false);
    expect(fetcher.mock.calls[1][1]).toMatchObject({
      credentials: "include",
      redirect: "error",
      cache: "no-store",
    });
  });

  it("renders self-service account recovery events", async () => {
    const events = [
      { ...EVENT, id: "18", action: "auth.device_link.approved" },
      { ...EVENT, id: "17", action: "auth.mfa_reset" },
      { ...EVENT, id: "16", action: "admin.user.password_reset_revoked" },
      { ...EVENT, id: "15", action: "admin.user.password_reset_issued" },
      { ...EVENT, id: "14", action: "auth.password_recovered" },
      { ...EVENT, id: "13", action: "auth.recovery_codes.regenerated" },
    ];
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) return auditResponse(events);
      throw new Error(`unexpected endpoint ${path}`);
    }));

    renderPage();

    expect(await screen.findByRole("row", { name: /使用者重設忘記的密碼/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /使用者重新產生復原碼/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /發出密碼重設碼/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /撤銷密碼重設碼/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /Owner 於主機重新綁定 MFA/ })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: /使用者核准新裝置登入/ })).toBeInTheDocument();
  });

  it("renders invitation permission and registration policy events", async () => {
    const events = [
      { ...EVENT, id: "12", action: "admin.registration_policy.changed", target_type: "server_settings", target_id: INSTANCE_ID },
      { ...EVENT, id: "11", action: "admin.user.invitation_permission_changed" },
    ];
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) return auditResponse(events);
      throw new Error(`unexpected endpoint ${path}`);
    }));

    renderPage();

    expect(await screen.findByRole("row", { name: /註冊與邀請設定變更/ })).toHaveTextContent("伺服器");
    expect(screen.getByRole("row", { name: /邀請權限變更/ })).toBeInTheDocument();
  });

  it("rejects an unknown audit target type", async () => {
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) return auditResponse([{ ...EVENT, target_type: "device" }]);
      throw new Error(`unexpected endpoint ${path}`);
    }));

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
  });

  it("does not request audit records without admin.audit.read", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse([]);
      throw new Error("audit list must not be requested without capability");
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("uses the canonical decimal cursor returned by the server", async () => {
    let listCalls = 0;
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) {
        listCalls++;
        return auditResponse([EVENT], listCalls === 1 ? NEXT_CURSOR : null);
      }
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "下一頁" }));
    await waitFor(() => expect(listCalls).toBe(2));

    const auditCalls = fetcher.mock.calls
      .filter(([input]) => new URL(String(input)).pathname.endsWith("/admin/audit-events"));
    expect(new URL(String(auditCalls[1][0])).searchParams.get("cursor")).toBe(NEXT_CURSOR);
  });

  it("rejects an over-expanded event without rendering reason, metadata, or location values", async () => {
    const privateReason = "Synthetic private reason must never render";
    const privateAddress = "Synthetic private location must never render";
    const expandedEvent = {
      ...EVENT,
      reason: privateReason,
      metadata: { token: "synthetic-secret" },
      latitude: 47.6,
      current_place: privateAddress,
    };
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/audit-events")) return auditResponse([expandedEvent]);
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText(privateReason)).toBeNull();
    expect(screen.queryByText(privateAddress)).toBeNull();
    expect(screen.queryByText("synthetic-secret")).toBeNull();
    expect(screen.getByRole("button", { name: "重試" })).toBeInTheDocument();
  });

  it("shows a deliberate empty state and handles unauthenticated access", async () => {
    const emptyFetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return auditResponse([], null);
    });
    vi.stubGlobal("fetch", emptyFetcher);
    const { unmount } = renderPage();
    expect(await screen.findByText("目前沒有操作紀錄。")).toBeInTheDocument();
    unmount();

    const unauthenticatedFetcher = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", unauthenticatedFetcher);
    renderPage();
    expect(await screen.findByText(/登入已過期/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    expect(unauthenticatedFetcher).toHaveBeenCalledTimes(1);
  });
});
