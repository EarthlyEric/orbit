import { useEffect, useState } from "react";
import { Link } from "react-router-dom";

type State = "loading" | "ok" | "error" | "denied" | "offline";

const MESSAGES: Record<State, string> = {
  loading: "正在檢查…",
  ok: "Orbit Server 正在運行",
  error: "無法取得服務狀態，請檢查連線或稍後重試。",
  denied: "服務拒絕存取。",
  offline: "目前離線，無法檢查服務。",
};

const DOTS: Record<State, string> = {
  loading: "status-dot",
  ok: "status-dot status-dot-success",
  error: "status-dot status-dot-error",
  denied: "status-dot status-dot-warning",
  offline: "status-dot",
};

export function HealthPage() {
  const [state, setState] = useState<State>("loading");
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setState("loading");
    // Console is deployed at {base}/console/. Never send credentials to health.
    const endpoint = new URL("../health/live", new URL(".", window.location.href));
    fetch(endpoint, { signal: controller.signal, credentials: "omit", redirect: "error", cache: "no-store" })
      .then(async (response) => {
        if (cancelled) return;
        if (response.status === 401 || response.status === 403) { setState("denied"); return; }
        if (!response.ok) { setState("error"); return; }
        const body: unknown = await response.json();
        if (cancelled) return;
        setState(typeof body === "object" && body !== null && "status" in body && body.status === "ok" ? "ok" : "error");
      })
      .catch(() => { if (!cancelled) setState(navigator.onLine ? "error" : "offline"); })
      .finally(() => window.clearTimeout(timeout));
    return () => { cancelled = true; controller.abort(); window.clearTimeout(timeout); };
  }, [retry]);

  return (
    <section className="auth-card" aria-labelledby="health-title">
      <h1 id="health-title">服務狀態</h1>
      <p className="health-status" role="status" aria-live="polite">
        <span className={DOTS[state]} aria-hidden="true" />
        {MESSAGES[state]}
      </p>
      <div className="auth-links">
        <button className="btn-tonal" onClick={() => setRetry((n) => n + 1)} disabled={state === "loading"}>重新檢查</button>
        <Link className="btn btn-text" to="/login">管理登入</Link>
      </div>
    </section>
  );
}
