import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { BuildGate } from "./BuildGate";
import { CURRENT_BUILD, isBuildCompatible, parseServerBuild, type BuildInfo } from "./buildInfo";

const COMMIT_A = "0123456789abcdef0123456789abcdef01234567";
const COMMIT_B = "89abcdef0123456789abcdef0123456789abcdef";
const nightly: BuildInfo = { channel: "nightly", baseVersion: "0.4.0", commit: COMMIT_A, version: "0.4.0-nightly-0123456" };
const release: BuildInfo = { channel: "release", baseVersion: "0.4.0", commit: COMMIT_A, version: "0.4.0-release" };

function discovery(extra: Record<string, unknown>) {
  return {
    ok: true,
    status: 200,
    json: async () => ({ instance_id: "c72afe01-00b0-4000-8000-000000000001", product: "orbit", ...extra }),
  };
}

afterEach(() => vi.unstubAllGlobals());

describe("build identity (ADR 0028)", () => {
  it("the injected build stamp is well formed", () => {
    expect(["release", "nightly", "debug"]).toContain(CURRENT_BUILD.channel);
    expect(CURRENT_BUILD.version).toMatch(/^\d+\.\d+\.\d+-(release|debug|nightly-[0-9a-f]{7})$/);
  });

  it("requires identical channel and commit for nightly and release", () => {
    const nightlyServer = { version: "0.4.0-nightly-0123456", channel: "nightly" as const, commit: COMMIT_A };
    expect(isBuildCompatible(nightly, nightlyServer)).toBe(true);
    expect(isBuildCompatible(nightly, { ...nightlyServer, commit: COMMIT_B })).toBe(false);
    expect(isBuildCompatible(release, nightlyServer)).toBe(false);
    expect(isBuildCompatible(release, { ...nightlyServer, channel: "release" })).toBe(true);
    expect(isBuildCompatible(release, { version: "0.4.0-debug", channel: "debug", commit: null })).toBe(false);
    expect(isBuildCompatible({ ...CURRENT_BUILD, channel: "debug" }, { ...nightlyServer, commit: COMMIT_B })).toBe(true);
  });

  it("rejects malformed build fields", () => {
    expect(parseServerBuild({ server_version: "x", build_channel: "beta" })).toBeNull();
    expect(parseServerBuild({ server_version: "x", build_channel: "nightly", build_commit: "0123456" })).toBeNull();
    expect(parseServerBuild({ server_version: "0.4.0-debug", build_channel: "debug" }))
      .toEqual({ version: "0.4.0-debug", channel: "debug", commit: null });
  });

  it("debug Console renders without contacting discovery", () => {
    const fetcher = vi.fn();
    vi.stubGlobal("fetch", fetcher);
    render(<BuildGate build={{ ...CURRENT_BUILD, channel: "debug" }}><p>console body</p></BuildGate>);
    expect(screen.getByText("console body")).toBeInTheDocument();
    expect(fetcher).not.toHaveBeenCalled();
  });

  it("nightly Console opens only against the same commit", async () => {
    const fetcher = vi.fn().mockResolvedValue(discovery({
      server_version: "0.4.0-nightly-0123456", build_channel: "nightly", build_commit: COMMIT_A,
    }));
    vi.stubGlobal("fetch", fetcher);
    render(<BuildGate build={nightly}><p>console body</p></BuildGate>);
    expect(await screen.findByText("console body")).toBeInTheDocument();
    const [url, init] = fetcher.mock.calls[0] as [URL, RequestInit];
    expect(url.pathname.endsWith("/.well-known/orbit")).toBe(true);
    expect(init.credentials).toBe("omit");
  });

  it("nightly Console is blocked by a server from another commit", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(discovery({
      server_version: "0.4.0-nightly-89abcde", build_channel: "nightly", build_commit: COMMIT_B,
    })));
    render(<BuildGate build={nightly}><p>console body</p></BuildGate>);
    expect(await screen.findByRole("heading", { name: "Console 與伺服器版本不一致" })).toBeInTheDocument();
    expect(screen.getByText("0.4.0-nightly-89abcde")).toBeInTheDocument();
    expect(screen.queryByText("console body")).toBeNull();
  });

  it("release Console is blocked by a debug server and offers retry on errors", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(discovery({ server_version: "0.4.0-debug", build_channel: "debug" })));
    const { unmount } = render(<BuildGate build={release}><p>console body</p></BuildGate>);
    expect(await screen.findByRole("heading", { name: "Console 與伺服器版本不一致" })).toBeInTheDocument();
    unmount();
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 503 }));
    render(<BuildGate build={release}><p>console body</p></BuildGate>);
    expect(await screen.findByRole("button", { name: "重試" })).toBeInTheDocument();
    expect(screen.queryByText("console body")).toBeNull();
  });
});
