import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { App } from "../../App";
import { SetupPage } from "./SetupPage";

describe("Console first-install setup", () => {
  it("keeps bootstrap material in the request flow and completes MFA enrollment", async () => {
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = new URL(String(input)).pathname;
      if (path.endsWith("/admin/bootstrap/status")) {
        return { ok: true, status: 200, json: async () => ({ state: "setup_required" }) };
      }
      if (path.endsWith("/admin/bootstrap/challenge")) {
        return {
          ok: true,
          status: 200,
          json: async () => ({
            challenge_token: "challenge-token-with-at-least-32-characters",
            provisioning_uri: "otpauth://totp/Orbit%3Aowner%40example.invalid?secret=SYNTHETIC",
            expires_at: "2099-01-01T00:00:00Z",
          }),
        };
      }
      if (path.endsWith("/admin/bootstrap/complete")) return { ok: true, status: 204 };
      throw new Error(`unexpected endpoint ${path}`);
    });
    vi.stubGlobal("fetch", fetcher);

    render(<MemoryRouter initialEntries={["/setup"]}><App /></MemoryRouter>);
    expect(await screen.findByRole("heading", { name: "建立 Orbit Owner" })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Bootstrap Token"), { target: { value: "synthetic-bootstrap-token" } });
    fireEvent.change(screen.getByLabelText("Owner 帳號名稱"), { target: { value: "Synthetic-Owner" } });
    fireEvent.change(screen.getByLabelText("顯示名稱"), { target: { value: "Synthetic Owner" } });
    fireEvent.change(screen.getByLabelText("密碼"), { target: { value: "sufficiently-long-password" } });
    fireEvent.change(screen.getByLabelText("確認密碼"), { target: { value: "sufficiently-long-password" } });
    fireEvent.click(screen.getByRole("button", { name: "下一步" }));
    expect(await screen.findByLabelText("一次性驗證碼")).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("一次性驗證碼"), { target: { value: "123456" } });
    fireEvent.click(screen.getByRole("button", { name: "完成 Owner 初始化" }));
    expect(await screen.findByRole("heading", { name: "Owner 已建立" })).toBeInTheDocument();

    const challengeCall = fetcher.mock.calls.find(([input]) => String(input).endsWith("/admin/bootstrap/challenge"));
    const completeCall = fetcher.mock.calls.find(([input]) => String(input).endsWith("/admin/bootstrap/complete"));
    expect(JSON.parse(String(challengeCall?.[1]?.body))).toMatchObject({ username: "synthetic-owner" });
    expect(challengeCall?.[1]).toMatchObject({
      credentials: "omit",
      cache: "no-store",
      headers: {
        "X-Orbit-Bootstrap-Token": "synthetic-bootstrap-token",
      },
    });
    expect(completeCall?.[1]).toMatchObject({
      credentials: "omit",
      cache: "no-store",
      headers: {
        "X-Orbit-Bootstrap-Token": "synthetic-bootstrap-token",
      },
    });
    expect(localStorage.length).toBe(0);
  });

  it("does not expose the setup form after owner initialization", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ state: "initialized" }),
    }));
    render(<MemoryRouter initialEntries={["/setup"]}><App /></MemoryRouter>);
    expect(await screen.findByRole("heading", { name: "管理登入" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "建立 Orbit Owner" })).toBeNull();
  });
});
