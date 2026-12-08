import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { MaterialIcon } from "../../design-system/MaterialIcon";
import { IconButton } from "../../design-system/Page";

type SetupState = "checking" | "setup_required" | "enrolling" | "complete" | "error";

type BootstrapChallenge = {
  challenge_token: string;
  provisioning_uri: string;
  expires_at: string;
};

function apiUrl(path: string) {
  return new URL(`../api/v1/${path.replace(/^\/+/, "")}`, new URL(".", window.location.href)).toString();
}

async function readError(response: Response, fallback: string) {
  try {
    const body = await response.json() as { error?: { message?: string } };
    return body.error?.message || fallback;
  } catch {
    return fallback;
  }
}

function isChallenge(value: unknown): value is BootstrapChallenge {
  if (!value || typeof value !== "object") return false;
  const candidate = value as Partial<BootstrapChallenge>;
  return typeof candidate.challenge_token === "string"
    && candidate.challenge_token.length >= 32
    && typeof candidate.provisioning_uri === "string"
    && candidate.provisioning_uri.startsWith("otpauth://totp/")
    && typeof candidate.expires_at === "string"
    && Number.isFinite(Date.parse(candidate.expires_at))
    && Date.parse(candidate.expires_at) > Date.now();
}

function totpSecretFrom(uri: string): string | null {
  try {
    const secret = new URL(uri).searchParams.get("secret");
    return secret && /^[A-Z2-7]+=*$/i.test(secret) ? secret.toUpperCase() : null;
  } catch {
    return null;
  }
}

function formatSecret(secret: string): string {
  return secret.replace(/=+$/, "").match(/.{1,4}/g)?.join(" ") ?? secret;
}

export function SetupPage() {
  const navigate = useNavigate();
  const [state, setState] = useState<SetupState>("checking");
  const [error, setError] = useState("");
  const [bootstrapToken, setBootstrapToken] = useState("");
  const [challenge, setChallenge] = useState<BootstrapChallenge | null>(null);
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [passwordConfirmation, setPasswordConfirmation] = useState("");
  const [code, setCode] = useState("");
  const [copied, setCopied] = useState<"key" | "uri" | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    void fetch(apiUrl("admin/bootstrap/status"), {
      signal: controller.signal,
      credentials: "omit",
      redirect: "error",
      cache: "no-store",
      headers: { Accept: "application/json" },
    }).then(async (response) => {
      if (response.status === 404) {
        navigate("/login", { replace: true });
        return;
      }
      if (!response.ok) throw new Error(await readError(response, "無法讀取初始化狀態。"));
      const body = await response.json() as { state?: unknown };
      if (body.state === "initialized") {
        navigate("/login", { replace: true });
      } else if (body.state === "setup_required") {
        setState("setup_required");
      } else {
        throw new Error("初始化狀態格式不正確。");
      }
    }).catch((reason: unknown) => {
      if ((reason as { name?: string }).name !== "AbortError") {
        setError(reason instanceof Error ? reason.message : "無法讀取初始化狀態。");
        setState("error");
      }
    });
    return () => controller.abort();
  }, [navigate]);

  async function requestChallenge(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    if (!bootstrapToken || !username || !displayName || !password || password !== passwordConfirmation) {
      setError(password !== passwordConfirmation ? "兩次輸入的密碼不一致。" : "請填寫所有欄位。");
      return;
    }
    const normalizedUsername = username.trim().toLowerCase();
    if (!validUsername(normalizedUsername)) {
      setError("帳號名稱需為 3–32 個英文小寫字母、數字或 . _ -，頭尾須為字母或數字，且符號不可連續。");
      return;
    }
    setBusy(true);
    setState("enrolling");
    try {
      const response = await fetch(apiUrl("admin/bootstrap/challenge"), {
        method: "POST",
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "X-Orbit-Bootstrap-Token": bootstrapToken,
        },
        body: JSON.stringify({
          username: normalizedUsername,
          display_name: displayName,
          password,
          password_confirmation: passwordConfirmation,
        }),
      });
      if (!response.ok) throw new Error(await readError(response, "無法建立初始化挑戰。"));
      const body: unknown = await response.json();
      if (!isChallenge(body)) throw new Error("初始化挑戰格式不正確。");
      setChallenge(body);
      setPassword("");
      setPasswordConfirmation("");
      setState("enrolling");
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : "無法建立初始化挑戰。");
      setState("setup_required");
    } finally {
      setBusy(false);
    }
  }

  async function completeSetup(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!challenge || !/^\d{6}$/.test(code)) {
      setError("請輸入驗證器上的 6 位數代碼。");
      return;
    }
    setError("");
    setBusy(true);
    setState("enrolling");
    try {
      const response = await fetch(apiUrl("admin/bootstrap/complete"), {
        method: "POST",
        credentials: "omit",
        redirect: "error",
        cache: "no-store",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "X-Orbit-Bootstrap-Token": bootstrapToken,
        },
        body: JSON.stringify({ challenge_token: challenge.challenge_token, code }),
      });
      if (!response.ok) throw new Error(await readError(response, "驗證失敗或初始化挑戰已過期。"));
      setBootstrapToken("");
      setChallenge(null);
      setCode("");
      setState("complete");
    } catch (reason: unknown) {
      setError(reason instanceof Error ? reason.message : "驗證失敗或初始化挑戰已過期。");
      setState("enrolling");
    } finally {
      setBusy(false);
    }
  }

  async function copyText(value: string | null, label: "key" | "uri") {
    if (!value || !navigator.clipboard) return;
    await navigator.clipboard.writeText(value);
    setCopied(label);
  }

  const totpSecret = challenge ? totpSecretFrom(challenge.provisioning_uri) : null;

  if (state === "checking") {
    return (
      <section className="auth-card" aria-busy="true">
        <div className="state"><span className="spinner" aria-hidden="true" /><h1>檢查安裝狀態…</h1></div>
      </section>
    );
  }
  if (state === "error") {
    return (
      <section className="auth-card" role="alert">
        <header className="auth-card-header">
          <MaterialIcon className="state-icon" name="error" />
          <h1>無法進行首次設定</h1>
          <p className="muted">{error}</p>
        </header>
        <p className="muted small">請確認 <code>.env</code> 已設定 <code>ORBIT_BOOTSTRAP_TOKEN</code> 與 <code>ORBIT_MFA_ENCRYPTION_KEY</code>，且 <code>server_settings.console_origin</code> 是目前的網址。也可以在伺服器執行 <code>orbitctl owner init</code>。</p>
        <Link className="btn btn-tonal" to="/login">回到登入</Link>
      </section>
    );
  }
  if (state === "complete") {
    return (
      <section className="auth-card" role="status">
        <header className="auth-card-header">
          <MaterialIcon className="state-icon" name="check-circle" />
          <h1>Owner 已建立</h1>
          <p className="muted">請從 <code>.env</code> 移除 <code>ORBIT_BOOTSTRAP_TOKEN</code>，然後用剛建立的帳號登入。</p>
        </header>
        <Link className="btn" to="/login">前往登入</Link>
      </section>
    );
  }
  return (
    <section className="auth-card auth-card-wide">
      <header className="auth-card-header">
        <img src="/orbit.png" alt="" aria-hidden="true" />
        <span className="step">{challenge ? "第 2 步，共 2 步：綁定驗證器" : "第 1 步，共 2 步：建立帳號"}</span>
        <h1>建立 Orbit Owner</h1>
        <p className="muted">首次安裝時建立第一個管理帳號，之後這個頁面就會關閉。</p>
      </header>
      {error && <div className="notice notice-error" role="alert">{error}</div>}
      {!challenge ? (
        <form onSubmit={requestChallenge}>
          <div className="field">
            <label htmlFor="bootstrap-token">Bootstrap Token</label>
            <input id="bootstrap-token" type="password" autoComplete="off" value={bootstrapToken} onChange={(event) => setBootstrapToken(event.target.value)} />
            <span className="field-help"><code>.env</code> 裡的 <code>ORBIT_BOOTSTRAP_TOKEN</code>。</span>
          </div>
          <div className="form-row">
            <div className="field"><label htmlFor="owner-username">Owner 帳號名稱</label><input id="owner-username" type="text" autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={32} aria-describedby="owner-username-help" value={username} onChange={(event) => setUsername(event.target.value)} /><span id="owner-username-help" className="field-help">3–32 個英文小寫字母、數字或 . _ -；App 與 Console 都用這個名稱登入。</span></div>
            <div className="field"><label htmlFor="owner-name">顯示名稱</label><input id="owner-name" autoComplete="name" value={displayName} onChange={(event) => setDisplayName(event.target.value)} /></div>
          </div>
          <div className="form-row">
            <div className="field"><label htmlFor="owner-password">密碼</label><input id="owner-password" type="password" autoComplete="new-password" value={password} onChange={(event) => setPassword(event.target.value)} /></div>
            <div className="field"><label htmlFor="owner-password-confirmation">確認密碼</label><input id="owner-password-confirmation" type="password" autoComplete="new-password" value={passwordConfirmation} onChange={(event) => setPasswordConfirmation(event.target.value)} /></div>
          </div>
          <button className="btn-block" type="submit" disabled={busy}>{busy ? "處理中…" : "下一步"}</button>
        </form>
      ) : (
        <form onSubmit={completeSetup}>
          <div className="secret">
            <h2>把這個帳號加入驗證器 App</h2>
            <p className="muted small">在驗證器 App（如 Aegis、2FAS、Google Authenticator）選「手動輸入金鑰」，貼上下方金鑰，類型選「時間型」。</p>
            <div className="secret-value">
              <code>{totpSecret ? formatSecret(totpSecret) : challenge.provisioning_uri}</code>
              <IconButton
                icon="content-copy"
                label={copied === "key" ? "已複製金鑰" : "複製金鑰"}
                onClick={() => void copyText(totpSecret ?? challenge.provisioning_uri, "key")}
              />
            </div>
            <div className="secret-actions">
              <button className="btn-text" type="button" onClick={() => void copyText(challenge.provisioning_uri, "uri")}>
                {copied === "uri" ? "已複製 otpauth 連結" : "改為複製 otpauth 連結"}
              </button>
            </div>
          </div>
          <div className="field"><label htmlFor="owner-totp">一次性驗證碼</label><input id="owner-totp" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, "").slice(0, 6))} /><span className="field-help">請在 {new Date(challenge.expires_at).toLocaleTimeString("zh-TW", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })} 前完成。</span></div>
          <button className="btn-block" type="submit" disabled={busy || code.length !== 6}>{busy ? "驗證中…" : "完成 Owner 初始化"}</button>
        </form>
      )}
    </section>
  );
}

// Mirrors the server's ADR 0030 username format; the server stays authoritative
// (reserved names are only rejected there).
function validUsername(value: string): boolean {
  return /^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$/.test(value) && !/[._-]{2}/.test(value);
}
