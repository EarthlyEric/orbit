import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { MaterialIcon } from "../../design-system/MaterialIcon";
import { roleLabel } from "../../design-system/Page";

type Phase = "checking" | "password" | "mfa" | "signed-in";
type AdminRole = "owner" | "admin";

type AdminAccess = {
  instance_id: string;
  role: AdminRole;
  capabilities: string[];
};

function adminAPI(path: string): URL {
  return new URL(`../api/v1/admin/${path}`, new URL(".", window.location.href));
}

async function readAdminAccess(signal?: AbortSignal): Promise<AdminAccess | null> {
  const response = await fetch(adminAPI("access/me"), {
    signal,
    credentials: "include",
    redirect: "error",
    cache: "no-store",
    headers: { Accept: "application/json" },
  });
  if (response.status === 401) return null;
  if (!response.ok) throw new Error("Admin access unavailable");
  const value: unknown = await response.json();
  if (typeof value !== "object" || value === null) throw new Error("Invalid admin access response");
  const body = value as Record<string, unknown>;
  if (
    typeof body.instance_id !== "string" ||
    (body.role !== "owner" && body.role !== "admin") ||
    !Array.isArray(body.capabilities) ||
    body.capabilities.some((capability) => typeof capability !== "string")
  ) {
    throw new Error("Invalid admin access response");
  }
  return {
    instance_id: body.instance_id,
    role: body.role,
    capabilities: body.capabilities,
  };
}

export function csrfCookie(): string | null {
  const prefix = "__Host-orbit-admin-csrf=";
  const entry = document.cookie.split(";").map((cookie) => cookie.trim()).find((cookie) => cookie.startsWith(prefix));
  return entry ? entry.slice(prefix.length) : null;
}

/** POST the CSRF-protected logout; resolves true only on 204. */
export async function postAdminLogout(): Promise<boolean> {
  const csrf = csrfCookie();
  if (!csrf) return false;
  const controller = new AbortController();
  const timeout = window.setTimeout(() => controller.abort(), 8000);
  try {
    const response = await fetch(adminAPI("auth/logout"), {
      method: "POST",
      signal: controller.signal,
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      headers: { "X-CSRF-Token": csrf },
    });
    return response.status === 204;
  } finally {
    window.clearTimeout(timeout);
  }
}

export function AdminLoginPage() {
  const navigate = useNavigate();
  const [phase, setPhase] = useState<Phase>("checking");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [access, setAccess] = useState<AdminAccess | null>(null);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    readAdminAccess(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return;
        setAccess(result);
        setPhase(result ? "signed-in" : "password");
      })
      .catch(() => {
        if (controller.signal.aborted) return;
        setMessage("無法確認登入狀態，請重新登入。");
        setPhase("password");
      })
      .finally(() => window.clearTimeout(timeout));
    return () => {
      controller.abort();
      window.clearTimeout(timeout);
    };
  }, []);

  async function submitPassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setMessage("");
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    try {
      const response = await fetch(adminAPI("auth/login"), {
        method: "POST",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ username: username.trim(), password }),
      });
      setPassword("");
      if (response.status === 401 || response.status === 403) {
        setMessage("帳號或密碼無效，或此帳號沒有管理權限。");
        return;
      }
      if (!response.ok) {
        setMessage("無法登入，請稍後重試。");
        return;
      }
      const value: unknown = await response.json();
      if (typeof value !== "object" || value === null || !("mfa_required" in value) || value.mfa_required !== true) {
        setMessage("無法登入，請稍後重試。");
        return;
      }
      setCode("");
      setPhase("mfa");
    } catch {
      setPassword("");
      setMessage("無法連線到伺服器，請檢查網路。");
    } finally {
      window.clearTimeout(timeout);
      setBusy(false);
    }
  }

  async function submitMFA(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setMessage("");
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    try {
      const response = await fetch(adminAPI("auth/mfa/verify"), {
        method: "POST",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers: { Accept: "application/json", "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      setCode("");
      if (response.status === 401 || response.status === 403) {
        setMessage("驗證碼無效或已過期，請重新登入。");
        setPhase("password");
        return;
      }
      if (response.status !== 204) {
        setMessage("無法完成登入，請稍後重試。");
        return;
      }
      const result = await readAdminAccess(controller.signal);
      if (!result) {
        setMessage("無法確認登入狀態，請重新登入。");
        setPhase("password");
        return;
      }
      setAccess(result);
      setPhase("signed-in");
      if (result.capabilities.includes("admin.overview.read")) navigate("/overview");
    } catch {
      setMessage("無法完成登入，請檢查網路。");
    } finally {
      window.clearTimeout(timeout);
      setBusy(false);
    }
  }

  async function logout() {
    if (!csrfCookie()) {
      setMessage("無法登出，請重新載入頁面。");
      return;
    }
    setBusy(true);
    setMessage("");
    try {
      if (!(await postAdminLogout())) {
        setMessage("無法登出，請稍後重試。");
        return;
      }
      setAccess(null);
      setPhase("password");
      setMessage("已登出。");
    } catch {
      setMessage("無法登出，請檢查網路。");
    } finally {
      setBusy(false);
    }
  }

  const subtitle = phase === "mfa"
    ? "輸入驗證器 App 上的 6 位數代碼。"
    : phase === "signed-in"
      ? null
      : "使用你在 Orbit App 的帳號。只有擁有者和管理員可以登入。";

  return (
    <section className="auth-card" aria-labelledby="admin-login-title">
      <header className="auth-card-header">
        <img src="/orbit.png" alt="" aria-hidden="true" />
        {phase === "mfa" && <span className="step">第 2 步，共 2 步</span>}
        <h1 id="admin-login-title">管理登入</h1>
        {subtitle && <p className="muted">{subtitle}</p>}
      </header>
      {phase === "checking" && <div className="state"><span className="spinner" aria-hidden="true" /><p role="status" aria-live="polite">檢查登入狀態…</p></div>}
      {phase === "password" && (
          <form onSubmit={submitPassword}>
            <div className="field">
              <label htmlFor="admin-username">帳號名稱</label>
              <input
                id="admin-username"
                name="username"
                type="text"
                autoComplete="username"
                autoCapitalize="none"
                spellCheck={false}
                value={username}
                onChange={(event) => setUsername(event.currentTarget.value)}
                required
                maxLength={254}
              />
            </div>
            <div className="field">
              <label htmlFor="admin-password">密碼</label>
              <input
                id="admin-password"
                name="password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(event) => setPassword(event.currentTarget.value)}
                required
                maxLength={128}
              />
            </div>
            <button className="btn-block" type="submit" disabled={busy}>
              {busy ? "驗證中…" : "繼續"}
            </button>
          </form>
        )}
        {phase === "mfa" && (
          <form onSubmit={submitMFA}>
            <div className="field">
              <label htmlFor="admin-mfa-code">一次性驗證碼</label>
              <input
                id="admin-mfa-code"
                name="code"
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                pattern="[0-9]{6}"
                minLength={6}
                maxLength={6}
                value={code}
                onChange={(event) => setCode(event.currentTarget.value.replace(/\D/g, "").slice(0, 6))}
                autoFocus
                required
              />
            </div>
            <button className="btn-block" type="submit" disabled={busy || code.length !== 6}>{busy ? "驗證中…" : "驗證並登入"}</button>
            <button className="btn-text" type="button" disabled={busy} onClick={() => { setCode(""); setMessage(""); setPhase("password"); }}>
              改用其他帳號
            </button>
          </form>
        )}
        {phase === "signed-in" && access && (
          <div className="state">
            <MaterialIcon className="state-icon" name="verified-user" />
            <p>已登入為 <strong>{roleLabel(access.role)}</strong></p>
            <div className="auth-links">
              {access.capabilities.includes("admin.overview.read") && <Link className="btn" to="/overview">前往總覽</Link>}
              <button className="btn-tonal" type="button" onClick={logout} disabled={busy}>
                <MaterialIcon name="logout" />{busy ? "登出中…" : "登出"}
              </button>
            </div>
          </div>
        )}
        {message && <div className={`notice ${/無效|無法|過期/.test(message) ? "notice-error" : ""}`} role="status" aria-live="polite">{message}</div>}
    </section>
  );
}
