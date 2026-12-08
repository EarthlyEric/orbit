import { FormEvent, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { AccessDeniedPage } from "../access/AccessDeniedPage";
import { Badge, Dialog, EmptyState, IconButton, Notice, Page, PageStatus, Pager, RefreshButton, formatDateTime } from "../../design-system/Page";
import { QrCode } from "../../design-system/QrCode";
import { orbitResetLink, orbitServerBaseUrl } from "./invitationLink";

type AdminAccess = {
  instance_id: string;
  role: "owner" | "admin";
  capabilities: string[];
};
type AdminUser = {
  id: string;
  display_name: string;
  status: "active" | "suspended";
  can_invite_users: boolean;
  created_at: string;
};
type AdminUserPage = {
  items: AdminUser[];
  next_cursor: string | null;
};
type PageState =
  | { status: "loading" }
  | { status: "unauthenticated" }
  | { status: "forbidden" }
  | { status: "error" }
  | { status: "offline" }
  | { status: "ready"; access: AdminAccess; users: AdminUser[]; nextCursor: string | null };
type UserAction = {
  userId: string;
  action: "suspend" | "reactivate" | "grant-invites" | "revoke-invites" | "reset-password";
  displayName: string;
};
/** One-time view of an issued reset code; kept only in React memory. */
type IssuedReset = {
  userId: string;
  displayName: string;
  code: string;
  expiresAt: string;
  link: string;
};

const PAGE_SIZE = 50;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const RESET_CODE_PATTERN = /^[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){3}$/;

function parseResetCode(value: unknown): { code: string; expires_at: string } | null {
  const body = asRecord(value);
  if (
    !body ||
    typeof body.code !== "string" ||
    !RESET_CODE_PATTERN.test(body.code) ||
    typeof body.expires_at !== "string" ||
    !Number.isFinite(Date.parse(body.expires_at))
  ) {
    return null;
  }
  return { code: body.code, expires_at: body.expires_at };
}

function formatRemaining(seconds: number): string {
  const minutes = Math.floor(seconds / 60);
  return `${minutes}:${String(seconds % 60).padStart(2, "0")}`;
}

function adminAPI(path: string): URL {
  return new URL(`../api/v1/admin/${path}`, new URL(".", window.location.href));
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? value as Record<string, unknown>
    : null;
}

function parseAdminAccess(value: unknown): AdminAccess | null {
  const body = asRecord(value);
  if (
    !body ||
    typeof body.instance_id !== "string" ||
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

function parseAdminUserPage(value: unknown): AdminUserPage | null {
  const body = asRecord(value);
  if (
    !body ||
    !Array.isArray(body.items) ||
    !(body.next_cursor === null || (typeof body.next_cursor === "string" && UUID_PATTERN.test(body.next_cursor)))
  ) {
    return null;
  }
  const users: AdminUser[] = [];
  for (const value of body.items) {
    const item = asRecord(value);
    if (
      !item ||
      typeof item.id !== "string" ||
      !UUID_PATTERN.test(item.id) ||
      typeof item.display_name !== "string" ||
       item.display_name.length === 0 ||
       (item.status !== "active" && item.status !== "suspended") ||
       typeof item.can_invite_users !== "boolean" ||
       typeof item.created_at !== "string" ||
      !Number.isFinite(Date.parse(item.created_at))
    ) {
      return null;
    }
    // Deliberately copy only the public admin-list contract fields.
    users.push({
      id: item.id,
      display_name: item.display_name,
      status: item.status,
      can_invite_users: item.can_invite_users,
      created_at: item.created_at,
    });
  }
  return { items: users, next_cursor: body.next_cursor };
}

function csrfToken(): string | null {
  const prefix = "__Host-orbit-admin-csrf=";
  const cookie = document.cookie.split(";").map((part) => part.trim()).find((part) => part.startsWith(prefix));
  if (!cookie) return null;
  try {
    const value = decodeURIComponent(cookie.slice(prefix.length));
    return value.length > 0 ? value : null;
  } catch {
    return null;
  }
}

export function AdminUsersPage() {
  const [page, setPage] = useState<PageState>({ status: "loading" });
  const [cursor, setCursor] = useState<string | null>(null);
  const [previousCursors, setPreviousCursors] = useState<Array<string | null>>([]);
  const [retry, setRetry] = useState(0);
  const [refresh, setRefresh] = useState(0);
  const [action, setAction] = useState<UserAction | null>(null);
  const [reason, setReason] = useState("");
  const [mutationBusy, setMutationBusy] = useState(false);
  const [mutationMessage, setMutationMessage] = useState("");
  const [mutationRequiresReauth, setMutationRequiresReauth] = useState(false);
  const mutationController = useRef<AbortController | null>(null);
  const [issuedReset, setIssuedReset] = useState<IssuedReset | null>(null);
  const [resetCopied, setResetCopied] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => () => mutationController.current?.abort(), []);

  // Countdown for the one-time reset code; the code is dropped once expired.
  useEffect(() => {
    if (!issuedReset) return;
    const interval = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(interval);
  }, [issuedReset]);

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setPage({ status: "loading" });

    async function load() {
      try {
        const accessResponse = await fetch(adminAPI("access/me"), {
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

        const access = parseAdminAccess(await accessResponse.json());
        if (!active) return;
        if (!access) {
          setPage({ status: "error" });
          return;
        }
        if (!access.capabilities.includes("admin.users.status")) {
          setPage({ status: "forbidden" });
          return;
        }

        const listURL = adminAPI("users");
        listURL.searchParams.set("limit", String(PAGE_SIZE));
        if (cursor) listURL.searchParams.set("cursor", cursor);
        const usersResponse = await fetch(listURL, {
          signal: controller.signal,
          credentials: "include",
          redirect: "error",
          cache: "no-store",
          headers: { Accept: "application/json" },
        });
        if (!active) return;
        if (usersResponse.status === 401) {
          setPage({ status: "unauthenticated" });
          return;
        }
        if (usersResponse.status === 403) {
          setPage({ status: "forbidden" });
          return;
        }
        if (!usersResponse.ok) {
          setPage({ status: "error" });
          return;
        }

        const users = parseAdminUserPage(await usersResponse.json());
        if (!active) return;
        setPage(users
          ? { status: "ready", access, users: users.items, nextCursor: users.next_cursor }
          : { status: "error" });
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
  }, [cursor, refresh, retry]);

  async function submitUserMutation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!action || reason.trim().length < 5 || reason.trim().length > 250 || mutationBusy) return;
    const token = csrfToken();
    if (!token) {
      setMutationMessage("登入資訊不完整，請登出後重新登入。");
      return;
    }

    const controller = new AbortController();
    mutationController.current = controller;
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setMutationBusy(true);
    setMutationMessage("");
    setMutationRequiresReauth(false);
    try {
      if (action.action === "reset-password") {
        await issueResetCode(action, token, controller.signal);
        return;
      }
      const invitationPermission = action.action === "grant-invites" || action.action === "revoke-invites";
      const endpoint = invitationPermission
        ? `users/${encodeURIComponent(action.userId)}/invitation-permission`
        : `users/${encodeURIComponent(action.userId)}/${action.action}`;
      const response = await fetch(adminAPI(endpoint), {
        method: invitationPermission ? "PUT" : "POST",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
          "X-CSRF-Token": token,
        },
        body: JSON.stringify(invitationPermission
          ? {
              can_invite_users: action.action === "grant-invites",
              reason: reason.trim(),
            }
          : { reason: reason.trim() }),
      });
      if (response.status === 204) {
        const message = action.action === "suspend"
          ? `已停權：${action.displayName}`
          : action.action === "reactivate"
            ? `已恢復：${action.displayName}`
            : action.action === "grant-invites"
              ? `已授予邀請權限：${action.displayName}`
              : `已撤銷邀請權限：${action.displayName}`;
        setMutationMessage(message);
        setAction(null);
        setReason("");
        setRefresh((value) => value + 1);
      } else if (response.status === 401) {
        setPage({ status: "unauthenticated" });
      } else if (response.status === 403) {
        setMutationMessage("操作遭拒：權限已變更，或距上次 MFA 驗證已超過 5 分鐘。");
        setMutationRequiresReauth(true);
      } else if (response.status === 404 || response.status === 409) {
        setMutationMessage("這位使用者的狀態已經改變，清單已重新整理。");
        setAction(null);
        setReason("");
        setRefresh((value) => value + 1);
      } else {
        setMutationMessage("無法完成操作，請稍後重試。");
      }
    } catch {
      setMutationMessage(navigator.onLine
        ? "無法完成操作，請稍後重試。"
        : "目前離線，無法完成操作。");
    } finally {
      window.clearTimeout(timeout);
      if (mutationController.current === controller) mutationController.current = null;
      setMutationBusy(false);
    }
  }

  async function issueResetCode(target: UserAction, token: string, signal: AbortSignal) {
    const response = await fetch(adminAPI(`users/${encodeURIComponent(target.userId)}/password-reset-codes`), {
      method: "POST",
      signal,
      credentials: "include",
      redirect: "error",
      cache: "no-store",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-CSRF-Token": token,
      },
      body: JSON.stringify({ reason: reason.trim() }),
    });
    if (response.status === 201) {
      const issued = parseResetCode(await response.json());
      if (!issued || page.status !== "ready") {
        setMutationMessage("無法完成操作，請稍後重試。");
        return;
      }
      setIssuedReset({
        userId: target.userId,
        displayName: target.displayName,
        code: issued.code,
        expiresAt: issued.expires_at,
        link: orbitResetLink(orbitServerBaseUrl(), page.access.instance_id, issued.code),
      });
      setResetCopied(false);
      setNow(Date.now());
      setAction(null);
      setReason("");
    } else if (response.status === 401) {
      setPage({ status: "unauthenticated" });
    } else if (response.status === 403) {
      setMutationMessage("操作遭拒：權限已變更，或距上次 MFA 驗證已超過 5 分鐘。");
      setMutationRequiresReauth(true);
    } else if (response.status === 404 || response.status === 409) {
      setMutationMessage("這位使用者的狀態已經改變，清單已重新整理。");
      setAction(null);
      setReason("");
      setRefresh((value) => value + 1);
    } else {
      setMutationMessage("無法完成操作，請稍後重試。");
    }
  }

  async function revokeResetCode() {
    if (!issuedReset || mutationBusy) return;
    const token = csrfToken();
    if (!token) {
      setMutationMessage("登入資訊不完整，請登出後重新登入。");
      return;
    }
    const controller = new AbortController();
    mutationController.current = controller;
    const timeout = window.setTimeout(() => controller.abort(), 8000);
    setMutationBusy(true);
    setMutationMessage("");
    setMutationRequiresReauth(false);
    try {
      const response = await fetch(adminAPI(`users/${encodeURIComponent(issuedReset.userId)}/password-reset-codes`), {
        method: "DELETE",
        signal: controller.signal,
        credentials: "include",
        redirect: "error",
        cache: "no-store",
        headers: { Accept: "application/json", "X-CSRF-Token": token },
      });
      if (response.status === 204 || response.status === 404) {
        setMutationMessage(response.status === 204
          ? `已撤銷重設碼：${issuedReset.displayName}`
          : `重設碼已失效（已使用、過期或被取代）：${issuedReset.displayName}`);
        setIssuedReset(null);
      } else if (response.status === 401) {
        setPage({ status: "unauthenticated" });
      } else if (response.status === 403) {
        setMutationMessage("操作遭拒：權限已變更，或距上次 MFA 驗證已超過 5 分鐘。");
        setMutationRequiresReauth(true);
      } else {
        setMutationMessage("無法撤銷重設碼，請稍後重試。");
      }
    } catch {
      setMutationMessage(navigator.onLine ? "無法撤銷重設碼，請稍後重試。" : "目前離線，無法撤銷重設碼。");
    } finally {
      window.clearTimeout(timeout);
      if (mutationController.current === controller) mutationController.current = null;
      setMutationBusy(false);
    }
  }

  async function copyResetCode() {
    if (!issuedReset || !navigator.clipboard) return;
    await navigator.clipboard.writeText(issuedReset.code);
    setResetCopied(true);
  }

  if (page.status === "forbidden") return <AccessDeniedPage />;

  const refreshButton = <RefreshButton onClick={() => setRefresh((value) => value + 1)} />;
  if (page.status !== "ready") {
    return (
      <Page titleId="admin-users-title" title="使用者" actions={page.status !== "loading" && refreshButton}>
        <PageStatus status={page.status} onRetry={() => setRetry((value) => value + 1)} />
      </Page>
    );
  }

  const canManageInvitations = page.access.capabilities.includes("admin.invitations.manage");
  const canResetPasswords = page.access.capabilities.includes("admin.users.password_reset");
  const resetSecondsLeft = issuedReset
    ? Math.max(0, Math.floor((Date.parse(issuedReset.expiresAt) - now) / 1000))
    : 0;
  const previousCursor = previousCursors.length > 0
    ? previousCursors[previousCursors.length - 1]
    : null;

  function openAction(user: AdminUser, kind: UserAction["action"]) {
    setMutationMessage("");
    setMutationRequiresReauth(false);
    setAction({ userId: user.id, action: kind, displayName: user.display_name });
    setReason("");
  }

  function closeAction() {
    if (mutationBusy) return;
    setAction(null);
    setReason("");
  }

  const dialogCopy = action ? ACTION_COPY[action.action] : null;

  return (
    <Page titleId="admin-users-title" title="使用者" actions={refreshButton}>
      {mutationMessage && !action && (
        <Notice tone={mutationRequiresReauth ? "error" : "success"}>
          {mutationMessage}
          {mutationRequiresReauth && <Link to="/login">安全登出後重新登入</Link>}
        </Notice>
      )}
      {issuedReset && (
        <aside className="secret" aria-labelledby="issued-reset-title">
          <h2 id="issued-reset-title">{issuedReset.displayName} 的密碼重設碼，只會顯示這一次</h2>
          {resetSecondsLeft > 0 ? (
            <div className="invite-share">
              <QrCode value={issuedReset.link} label="密碼重設 QR code" />
              <div className="invite-share-body">
                <p>請對方在 Orbit App 登入頁選「忘記密碼？」→「管理員給的重設碼」，掃描 QR 或輸入下面的碼，再設定新密碼。</p>
                <div className="secret-value">
                  <code>{issuedReset.code}</code>
                  <IconButton icon="content-copy" label={resetCopied ? "已複製" : "複製重設碼"} onClick={() => void copyResetCode()} />
                </div>
                <p className="muted small" role="timer" aria-live="off">
                  剩下 <time>{formatRemaining(resetSecondsLeft)}</time> 失效，只能用一次。請當面或用私人管道交給本人。
                </p>
                <p className="muted small">重設後，對方所有登入會失效；別人分享給對方的位置會先暫停，直到分享者重新開啟。</p>
              </div>
            </div>
          ) : (
            <Notice tone="error">重設碼已過期。需要的話請重新發出。</Notice>
          )}
          <div className="secret-actions">
            {resetSecondsLeft > 0 && (
              <button type="button" className="btn-text" disabled={mutationBusy} onClick={() => void revokeResetCode()}>
                {mutationBusy ? "處理中…" : "撤銷重設碼"}
              </button>
            )}
            <button type="button" className="btn-tonal" disabled={mutationBusy} onClick={() => { setIssuedReset(null); setResetCopied(false); }}>完成</button>
          </div>
        </aside>
      )}
      <div className="card card-flush">
        {page.users.length === 0 ? (
          <EmptyState icon="group">目前沒有一般 User。</EmptyState>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <caption className="sr-only">使用者清單</caption>
              <thead>
                <tr>
                  <th scope="col">名稱</th>
                  <th scope="col">狀態</th>
                  {canManageInvitations && <th scope="col">可邀請他人</th>}
                  <th scope="col">加入時間</th>
                  <th scope="col" className="actions"><span className="sr-only">操作</span></th>
                </tr>
              </thead>
              <tbody>
                {page.users.map((user) => (
                  <tr key={user.id}>
                    <th scope="row">{user.display_name}</th>
                    <td>
                      {user.status === "active"
                        ? <Badge tone="success">正常</Badge>
                        : <Badge tone="error">已停權</Badge>}
                    </td>
                    {canManageInvitations && <td>{user.can_invite_users ? "可以" : <span className="muted">不行</span>}</td>}
                    <td className="muted"><time dateTime={user.created_at}>{formatDateTime(user.created_at)}</time></td>
                    <td className="actions">
                      {canManageInvitations && (
                        <button
                          type="button"
                          className="btn-text"
                          aria-label={`${user.can_invite_users ? "撤銷" : "授予"}邀請權限 ${user.display_name}`}
                          onClick={() => openAction(user, user.can_invite_users ? "revoke-invites" : "grant-invites")}
                        >
                          {user.can_invite_users ? "取消邀請權限" : "允許邀請"}
                        </button>
                      )}
                      {canResetPasswords && user.status === "active" && (
                        <button
                          type="button"
                          className="btn-text"
                          aria-label={`發出密碼重設碼給 ${user.display_name}`}
                          onClick={() => openAction(user, "reset-password")}
                        >
                          重設密碼
                        </button>
                      )}
                      {user.status === "active" ? (
                        <button
                          type="button"
                          className="btn-text"
                          aria-label={`停權 ${user.display_name}`}
                          onClick={() => openAction(user, "suspend")}
                        >
                          停權
                        </button>
                      ) : (
                        <button
                          type="button"
                          className="btn-text"
                          aria-label={`恢復 ${user.display_name}`}
                          onClick={() => openAction(user, "reactivate")}
                        >
                          恢復
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pager
          label="使用者清單分頁"
          summary={`本頁 ${page.users.length} 位`}
          hasPrevious={previousCursors.length > 0}
          hasNext={Boolean(page.nextCursor)}
          onPrevious={() => {
            setPreviousCursors((values) => values.slice(0, -1));
            setCursor(previousCursor);
            setAction(null);
          }}
          onNext={() => {
            if (!page.nextCursor) return;
            setPreviousCursors((values) => [...values, cursor]);
            setCursor(page.nextCursor);
            setAction(null);
          }}
        />
      </div>
      {action && dialogCopy && (
        <Dialog titleId="user-action-title" title={dialogCopy.title(action.displayName)} onClose={closeAction}>
          <p className="muted">{dialogCopy.body}</p>
          <form className="field" onSubmit={(event) => void submitUserMutation(event)}>
            <label htmlFor={`reason-${action.userId}`}>操作理由（5–250 字）</label>
            <textarea
              id={`reason-${action.userId}`}
              minLength={5}
              maxLength={250}
              required
              value={reason}
              onChange={(event) => setReason(event.target.value)}
            />
            <span className="field-help">會寫入操作紀錄。</span>
            {mutationMessage && (
              <Notice tone="error">
                {mutationMessage}
                {mutationRequiresReauth && <Link to="/login">安全登出後重新登入</Link>}
              </Notice>
            )}
            <div className="dialog-actions">
              <button type="button" className="btn-text" disabled={mutationBusy} onClick={closeAction}>取消</button>
              <button
                type="submit"
                className={action.action === "suspend" ? "btn-danger" : undefined}
                disabled={mutationBusy || reason.trim().length < 5}
              >
                {mutationBusy ? "處理中…" : dialogCopy.confirm}
              </button>
            </div>
          </form>
        </Dialog>
      )}
    </Page>
  );
}

const ACTION_COPY: Record<UserAction["action"], { title: (name: string) => string; body: string; confirm: string }> = {
  suspend: {
    title: (name) => `停權 ${name}？`,
    body: "對方目前的登入會失效，也無法再登入。之後可以恢復。",
    confirm: "確認停權",
  },
  reactivate: {
    title: (name) => `恢復 ${name}？`,
    body: "對方可以重新登入。好友與分享設定不會改變。",
    confirm: "確認恢復",
  },
  "grant-invites": {
    title: (name) => `允許 ${name} 邀請他人？`,
    body: "對方可以建立一次性邀請碼，讓新使用者註冊。",
    confirm: "確認授予邀請權限",
  },
  "revoke-invites": {
    title: (name) => `取消 ${name} 的邀請權限？`,
    body: "對方將不能再建立新的邀請碼。",
    confirm: "確認撤銷邀請權限",
  },
  "reset-password": {
    title: (name) => `發出 ${name} 的密碼重設碼？`,
    body: "只在對方忘記密碼、也沒有復原碼時使用。你會拿到一組 30 分鐘內有效的一次性重設碼，你看不到也設定不了對方的新密碼。重設後對方所有登入會失效；別人分享給對方的位置會先暫停，直到分享者重新開啟。",
    confirm: "發出重設碼",
  },
};
