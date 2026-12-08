import { useEffect, useState, type ReactNode } from "react";
import { MaterialIcon } from "../design-system/MaterialIcon";
import { CURRENT_BUILD, isBuildCompatible, parseServerBuild, type BuildInfo, type ServerBuild } from "./buildInfo";

type GateState =
  | { kind: "checking" }
  | { kind: "compatible" }
  | { kind: "mismatch"; server: ServerBuild }
  | { kind: "error" }
  | { kind: "offline" };

/** Blocks a release/nightly Console until the server reports the identical build (ADR 0028). */
export function BuildGate({ children, build = CURRENT_BUILD }: { children: ReactNode; build?: BuildInfo }) {
  const skip = build.channel === "debug";
  const [state, setState] = useState<GateState>(skip ? { kind: "compatible" } : { kind: "checking" });
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    if (skip) return;
    let cancelled = false;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setState({ kind: "checking" });
    // Console is deployed at {base}/console/; discovery is public and never receives credentials.
    const endpoint = new URL("../.well-known/orbit", new URL(".", window.location.href));
    fetch(endpoint, { signal: controller.signal, credentials: "omit", redirect: "error", cache: "no-store" })
      .then(async (response) => {
        if (cancelled) return;
        if (!response.ok) { setState({ kind: "error" }); return; }
        const server = parseServerBuild(await response.json());
        if (cancelled) return;
        if (!server) setState({ kind: "error" });
        else setState(isBuildCompatible(build, server) ? { kind: "compatible" } : { kind: "mismatch", server });
      })
      .catch(() => { if (!cancelled) setState({ kind: navigator.onLine ? "error" : "offline" }); })
      .finally(() => window.clearTimeout(timeout));
    return () => { cancelled = true; controller.abort(); window.clearTimeout(timeout); };
  }, [build, skip, retry]);

  if (state.kind === "compatible") return <>{children}</>;
  return (
    <div className="public-shell">
      <main id="main" className="public-main" tabIndex={-1}>
        <section className="auth-card auth-card-wide" aria-labelledby="build-gate-title">
          <h1 id="build-gate-title">
            {state.kind === "mismatch" ? "Console 與伺服器版本不一致" : "正在確認伺服器版本"}
          </h1>
          {state.kind === "checking" && (
            <p className="health-status" role="status" aria-live="polite">
              <span className="status-dot" aria-hidden="true" />正在確認伺服器版本…
            </p>
          )}
          {state.kind === "mismatch" && (
            <>
              <p role="alert">
                <MaterialIcon name="error" /> 正式版與 nightly 的 Console 只能連線到以相同 commit 建置的 Orbit Server。
                請部署相同版本的 Console 與 Server。
              </p>
              <dl className="build-compare">
                <dt>Console</dt><dd><code>{build.version}</code></dd>
                <dt>Server</dt><dd><code>{state.server.version}</code></dd>
              </dl>
            </>
          )}
          {(state.kind === "error" || state.kind === "offline") && (
            <>
              <p role="alert">
                {state.kind === "offline" ? "目前離線，無法確認伺服器版本。" : "無法取得伺服器版本資訊，請稍後重試。"}
              </p>
              <button type="button" className="btn btn-tonal" onClick={() => setRetry((n) => n + 1)}>重試</button>
            </>
          )}
          <p className="build-version">Orbit Console {build.version}</p>
        </section>
      </main>
    </div>
  );
}

/** Small, non-interactive version label shown in the Console chrome. */
export function BuildVersion({ build = CURRENT_BUILD }: { build?: BuildInfo }) {
  return <p className="build-version" aria-label={`Orbit Console 版本 ${build.version}`}>{build.version}</p>;
}
