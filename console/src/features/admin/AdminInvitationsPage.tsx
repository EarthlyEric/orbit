import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { MaterialIcon } from "../../design-system/MaterialIcon";
import { Badge, EmptyState, IconButton, Notice, Page, PageStatus, RefreshButton, formatDateTime, type Tone } from "../../design-system/Page";
import { QrCode } from "../../design-system/QrCode";
import { orbitInviteLink, orbitServerBaseUrl } from "./invitationLink";
import { RegistrationPolicySection, parseRegistrationPolicy, type RegistrationPolicy } from "./RegistrationPolicySection";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};

type Invitation = {
  id: string;
  creator_id: string;
  created_at: string;
  expires_at: string;
  max_uses: 1;
  use_count: 0 | 1;
  revoked_at: string | null;
  consumed_at: string | null;
};

type CreatedInvitation = Invitation & { code: string };

type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; invitations: Invitation[]; policy: RegistrationPolicy };

const INVITATION_CODE_PATTERN = /^[A-Za-z0-9_-]{22}$/;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

function apiV1(path: string): URL {
  return new URL(`../api/v1/${path}`, new URL(".", window.location.href));
}

function csrfToken(): string | null {
  const prefix = "__Host-orbit-admin-csrf=";
  const entry = document.cookie.split(";").map((cookie) => cookie.trim()).find((cookie) => cookie.startsWith(prefix));
  return entry ? decodeURIComponent(entry.slice(prefix.length)) : null;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function isTimestamp(value: unknown): value is string {
  return typeof value === "string" && Number.isFinite(Date.parse(value));
}

function parseAccess(value: unknown): AdminAccess | null {
  const body = asRecord(value);
  if (
    !body ||
    typeof body.instance_id !== "string" ||
    body.instance_id.length === 0 ||
    (body.role !== "owner" && body.role !== "admin") ||
    !Array.isArray(body.capabilities) ||
    body.capabilities.some((capability) => typeof capability !== "string")
  ) {
    return null;
  }
  return {
    instance_id: body.instance_id,
    role: body.role,
    capabilities: body.capabilities,
  };
}

function parseInvitation(value: unknown): Invitation | null {
  const body = asRecord(value);
  if (
    !body ||
    typeof body.id !== "string" ||
    !UUID_PATTERN.test(body.id) ||
    typeof body.creator_id !== "string" ||
    !UUID_PATTERN.test(body.creator_id) ||
    !isTimestamp(body.created_at) ||
    !isTimestamp(body.expires_at) ||
    body.max_uses !== 1 ||
    (body.use_count !== 0 && body.use_count !== 1) ||
    !(body.revoked_at === null || isTimestamp(body.revoked_at)) ||
    !(body.consumed_at === null || isTimestamp(body.consumed_at))
  ) {
    return null;
  }
  return {
    id: body.id,
    creator_id: body.creator_id,
    created_at: body.created_at,
    expires_at: body.expires_at,
    max_uses: 1,
    use_count: body.use_count,
    revoked_at: body.revoked_at,
    consumed_at: body.consumed_at,
  };
}

function parseInvitationPage(value: unknown): Invitation[] | null {
  const body = asRecord(value);
  if (!body || !Array.isArray(body.items)) return null;
  const invitations: Invitation[] = [];
  for (const item of body.items) {
    const invitation = parseInvitation(item);
    if (!invitation) return null;
    invitations.push(invitation);
  }
  return invitations;
}

function parseCreatedInvitation(value: unknown): CreatedInvitation | null {
  const body = asRecord(value);
  const invitation = parseInvitation(value);
  if (!body || !invitation || typeof body.code !== "string" || !INVITATION_CODE_PATTERN.test(body.code)) {
    return null;
  }
  return { ...invitation, code: body.code };
}

function invitationStatus(invitation: Invitation): { label: string; tone: Tone; active: boolean } {
  if (invitation.revoked_at) return { label: "已撤銷", tone: "neutral", active: false };
  if (invitation.consumed_at || invitation.use_count >= invitation.max_uses) {
    return { label: "已使用", tone: "info", active: false };
  }
  if (Date.parse(invitation.expires_at) <= Date.now()) {
    return { label: "已過期", tone: "neutral", active: false };
  }
  return { label: "有效", tone: "success", active: true };
}

export function AdminInvitationsPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [retry, setRetry] = useState(0);
  const [refresh, setRefresh] = useState(0);
  const [expiresInSeconds, setExpiresInSeconds] = useState("604800");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [created, setCreated] = useState<{ code: string; link: string } | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setPage({ status: "loading" });

    async function load() {
      try {
        const accessResponse = await fetch(apiV1("admin/access/me"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (accessResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (accessResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!accessResponse.ok) {
          setPage({ status: "error" });
          return;
        }
        const access = parseAccess(await accessResponse.json());
        if (!active) return;
        if (!access || !access.capabilities.includes("admin.invitations.manage")) {
          setPage({ status: "forbidden" });
          return;
        }

        const response = await fetch(apiV1("registration-invitations?limit=50"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (response.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (response.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!response.ok) {
          setPage({ status: "error" });
          return;
        }
        const invitations = parseInvitationPage(await response.json());
        if (!active) return;
        if (!invitations) {
          setPage({ status: "error" });
          return;
        }

        const policyResponse = await fetch(apiV1("admin/registration-policy"), {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (policyResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (policyResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        const policy = policyResponse.ok ? parseRegistrationPolicy(await policyResponse.json()) : null;
        if (!active) return;
        setPage(policy ? { status: "ready", access, invitations, policy } : { status: "error" });
      } catch {
        if (active) setPage({ status: navigator.onLine ? "error" : "offline" });
      } finally {
        window.clearTimeout(timeout);
      }
    }

    void load();
    return () => {
      active = false;
      controller.abort();
      window.clearTimeout(timeout);
    };
  }, [refresh, retry]);

  async function createInvitation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const lifetime = Number(expiresInSeconds);
    if (!Number.isInteger(lifetime) || lifetime < 3600 || lifetime > 2592000) {
      setMessage("邀請有效期必須介於 1 小時與 30 天。");
      return;
    }
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setBusy(true);
    setMessage("");
    setCreated(null);
    setCopied(false);
    try {
      const headers: Record<string, string> = {
        Accept: "application/json",
        "Content-Type": "application/json",
      };
      const token = csrfToken();
      if (token) headers["X-CSRF-Token"] = token;
      const response = await fetch(apiV1("registration-invitations"), {
        method: "POST",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers,
        body: JSON.stringify({ expires_in_seconds: lifetime }),
      });
      if (response.status === 401) {
        setPage({ status: "unauthenticated" });
      } else if (response.status === 403) {
        setMessage("建立遭拒：這個帳號沒有邀請權限。");
      } else if (response.status === 409) {
        setMessage("伺服器目前不是私人邀請模式，不需要邀請。");
        setRefresh((value) => value + 1);
      } else if (!response.ok) {
        setMessage("無法建立邀請，請稍後重試。");
      } else {
        const invitation = parseCreatedInvitation(await response.json());
        if (!invitation || page.status !== "ready") {
          setMessage("伺服器回傳的邀請資料無效。");
        } else {
          setCreated({
            code: invitation.code,
            link: orbitInviteLink(orbitServerBaseUrl(), page.access.instance_id, invitation.code),
          });
          setRefresh((value) => value + 1);
        }
      }
    } catch {
      setMessage(navigator.onLine ? "無法建立邀請，請稍後重試。" : "目前離線，無法建立邀請。");
    } finally {
      window.clearTimeout(timeout);
      setBusy(false);
    }
  }

  async function revokeInvitation(invitation: Invitation) {
    if (busy || !invitationStatus(invitation).active) return;
    setBusy(true);
    setMessage("");
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    try {
      const headers: Record<string, string> = { Accept: "application/json" };
      const token = csrfToken();
      if (token) headers["X-CSRF-Token"] = token;
      const response = await fetch(apiV1(`registration-invitations/${encodeURIComponent(invitation.id)}`), {
        method: "DELETE",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers,
      });
      if (response.status === 204) {
        setMessage("邀請已撤銷。");
        setRefresh((value) => value + 1);
      } else if (response.status === 401) {
        setPage({ status: "unauthenticated" });
      } else if (response.status === 403) {
        setMessage("撤銷遭拒：這個帳號沒有邀請權限。");
      } else if (response.status === 404 || response.status === 409) {
        setMessage("這個邀請已經用掉或撤銷，清單已重新整理。");
        setRefresh((value) => value + 1);
      } else {
        setMessage("無法撤銷邀請，請稍後重試。");
      }
    } catch {
      setMessage(navigator.onLine ? "無法撤銷邀請，請稍後重試。" : "目前離線，無法撤銷邀請。");
    } finally {
      window.clearTimeout(timeout);
      setBusy(false);
    }
  }

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-invitations-title" title="邀請" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  async function copyLink() {
    if (!created || !navigator.clipboard) return;
    await navigator.clipboard.writeText(created.link);
    setCopied(true);
  }

  async function savePolicy(next: RegistrationPolicy, reason: string): Promise<string | null> {
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    try {
      const headers: Record<string, string> = { Accept: "application/json", "Content-Type": "application/json" };
      const token = csrfToken();
      if (token) headers["X-CSRF-Token"] = token;
      const response = await fetch(apiV1("admin/registration-policy"), {
        method: "PUT",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers,
        body: JSON.stringify({ ...next, reason }),
      });
      if (response.status === 401) {
        setPage({ status: "unauthenticated" });
        return null;
      }
      if (response.status === 403) return "變更遭拒：權限已變更，或距上次 MFA 驗證已超過 5 分鐘。請重新登入後再試。";
      if (response.status === 400) return "設定或理由無效。";
      const saved = response.ok ? parseRegistrationPolicy(await response.json()) : null;
      if (!saved) return "無法儲存，請稍後重試。";
      setPage((current) => (current.status === "ready" ? { ...current, policy: saved } : current));
      setCreated(null);
      setMessage("已更新註冊與邀請設定。");
      return null;
    } catch {
      return navigator.onLine ? "無法儲存，請稍後重試。" : "目前離線，無法儲存。";
    } finally {
      window.clearTimeout(timeout);
    }
  }

  const inviteOnly = page.policy.registration_mode === "invite_only";

  return (
    <Page titleId="admin-invitations-title" title="邀請" actions={refreshButton} meta="每個邀請只能用一次，註冊後成為一般使用者。">
      <RegistrationPolicySection
        key={`${page.policy.registration_mode}:${page.policy.invitation_creators}`}
        policy={page.policy}
        canChangeMode={page.access.capabilities.includes("admin.settings.write")}
        save={savePolicy}
      />
      {!inviteOnly ? (
        <Notice tone="info">
          {page.policy.registration_mode === "open" ? "目前開放註冊，不需要邀請。" : "目前停止註冊，無法發出邀請。"}
        </Notice>
      ) : created ? (
        <aside className="secret" aria-labelledby="created-invitation-title">
          <h2 id="created-invitation-title">邀請已建立，只會顯示這一次</h2>
          <div className="invite-share">
            <QrCode value={created.link} label="邀請 QR code" />
            <div className="invite-share-body">
              <p>請對方用 Orbit App 在「伺服器」頁掃描，或把連結私下傳給對方。</p>
              <div className="secret-value">
                <code className="invite-link">{created.link}</code>
                <IconButton icon="content-copy" label={copied ? "已複製" : "複製邀請連結"} onClick={() => void copyLink()} />
              </div>
              <p className="muted small">連結內含一次性邀請碼，拿到的人就能註冊。</p>
            </div>
          </div>
          <div className="secret-actions">
            <button type="button" className="btn-tonal" onClick={() => { setCreated(null); setCopied(false); }}>完成</button>
          </div>
        </aside>
      ) : (
        <form className="card card-inline" onSubmit={(event) => void createInvitation(event)}>
          <div className="field">
            <label htmlFor="invitation-lifetime">有效期</label>
            <select
              id="invitation-lifetime"
              value={expiresInSeconds}
              onChange={(event) => setExpiresInSeconds(event.currentTarget.value)}
              disabled={busy}
            >
              <option value="3600">1 小時</option>
              <option value="86400">1 天</option>
              <option value="604800">7 天</option>
              <option value="2592000">30 天</option>
            </select>
          </div>
          <button type="submit" disabled={busy}>
            <MaterialIcon name="add" />
            {busy ? "建立中…" : "建立邀請"}
          </button>
        </form>
      )}
      {message && <Notice tone={/無法|遭拒|無效|離線/.test(message) ? "error" : "success"}>{message}</Notice>}
      <div className="card card-flush">
        {page.invitations.length === 0 ? (
          <EmptyState icon="mail">目前沒有註冊邀請。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">邀請清單</caption>
              <thead>
                <tr>
                  <th scope="col">建立時間</th>
                  <th scope="col">到期時間</th>
                  <th scope="col">狀態</th>
                  <th scope="col" className="actions"><span className="sr-only">操作</span></th>
                </tr>
              </thead>
              <tbody>
                {page.invitations.map((invitation) => {
                  const status = invitationStatus(invitation);
                  return (
                    <tr key={invitation.id}>
                      <td><time dateTime={invitation.created_at}>{formatDateTime(invitation.created_at)}</time></td>
                      <td className="muted"><time dateTime={invitation.expires_at}>{formatDateTime(invitation.expires_at)}</time></td>
                      <td><Badge tone={status.tone}>{status.label}</Badge></td>
                      <td className="actions">
                        {status.active && (
                          <button
                            type="button"
                            className="btn-text"
                            disabled={busy}
                            onClick={() => void revokeInvitation(invitation)}
                            aria-label={`撤銷 ${formatDateTime(invitation.created_at)} 的邀請`}
                          >
                            撤銷
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Page>
  );
}
