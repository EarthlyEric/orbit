import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AdminBackupsPage } from "./AdminBackupsPage";

const INSTANCE_ID = "b8d3b3fd-7e2b-4777-91fd-771cf84b43b2";
const NOT_CONFIGURED = {
  status: "not_configured",
  last_success_at: null,
  expires_at: null,
};

function jsonResponse(body: unknown, status = 200) {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  };
}

function accessResponse(capabilities = ["admin.backups.read"]) {
  return jsonResponse({
    instance_id: INSTANCE_ID,
    role: "admin",
    capabilities,
  });
}

function renderPage() {
  return render(<MemoryRouter><AdminBackupsPage /></MemoryRouter>);
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ADMIN-04 backup status page", () => {
  it("checks capability before fetching and truthfully shows unconfigured metadata", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      if (path.endsWith("/admin/backups")) {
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
    expect(screen.getByText(/還沒收到任何備份紀錄/)).toBeInTheDocument();
    expect(screen.getByText(/不提供下載或一鍵還原/)).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("does not request backup status without admin.backups.read", async () => {
    const fetcher = vi.fn(async () => accessResponse(["admin.services.read"]));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByRole("heading", { name: "沒有權限" })).toBeInTheDocument();
    expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("rejects extra backup fields instead of displaying archive or secret metadata", async () => {
    const privateArchivePath = "/srv/orbit/private/backup.sql.gz";
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/access/me")) return accessResponse();
      return jsonResponse({ ...NOT_CONFIGURED, archive_path: privateArchivePath });
    });
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("無法載入，請重試。")).toBeInTheDocument();
    expect(screen.queryByText(privateArchivePath)).toBeNull();
  });

  it("does not make a data request when admin session is absent", async () => {
    const fetcher = vi.fn(async () => jsonResponse({}, 401));
    vi.stubGlobal("fetch", fetcher);

    renderPage();

    expect(await screen.findByText("登入已過期，請重新登入。")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "重新登入" })).toHaveAttribute("href", "/login");
    expect(fetcher).toHaveBeenCalledTimes(1);
  });
});
