import { useState } from "react";
import type { FormEvent } from "react";
import { Notice } from "../../design-system/Page";

export type RegistrationMode = "invite_only" | "open" | "disabled";
export type InvitationCreators = "allowlist" | "all_users";
export type RegistrationPolicy = {
  registration_mode: RegistrationMode;
  invitation_creators: InvitationCreators;
};

const MODES: Array<{ value: RegistrationMode; title: string; hint: string }> = [
  { value: "invite_only", title: "私人邀請", hint: "必須用邀請連結或 QR 才能註冊。" },
  { value: "open", title: "開放註冊", hint: "知道伺服器網址的人都能註冊。" },
  { value: "disabled", title: "停止註冊", hint: "不接受新帳號。" },
];

const CREATORS: Array<{ value: InvitationCreators; title: string; hint: string }> = [
  { value: "allowlist", title: "白名單", hint: "只有在「使用者」頁開啟「可邀請」的人。" },
  { value: "all_users", title: "所有使用者", hint: "每位正常使用中的使用者都能邀請。" },
];

export function parseRegistrationPolicy(value: unknown): RegistrationPolicy | null {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return null;
  const body = value as Record<string, unknown>;
  const keys = Object.keys(body).sort().join(",");
  if (keys !== "invitation_creators,registration_mode") return null;
  if (!MODES.some((mode) => mode.value === body.registration_mode)) return null;
  if (!CREATORS.some((creator) => creator.value === body.invitation_creators)) return null;
  return {
    registration_mode: body.registration_mode as RegistrationMode,
    invitation_creators: body.invitation_creators as InvitationCreators,
  };
}

export function RegistrationPolicySection({
  policy,
  canChangeMode,
  save,
}: {
  policy: RegistrationPolicy;
  canChangeMode: boolean;
  save: (next: RegistrationPolicy, reason: string) => Promise<string | null>;
}) {
  const [mode, setMode] = useState(policy.registration_mode);
  const [creators, setCreators] = useState(policy.invitation_creators);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const changed = mode !== policy.registration_mode || creators !== policy.invitation_creators;
  const reasonLength = reason.trim().length;
  const reasonValid = reasonLength >= 5 && reasonLength <= 250;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!changed || !reasonValid || busy) return;
    setBusy(true);
    setError("");
    const failure = await save({ registration_mode: mode, invitation_creators: creators }, reason.trim());
    setBusy(false);
    if (failure) setError(failure);
    else setReason("");
  }

  return (
    <form className="card" aria-labelledby="registration-policy-title" onSubmit={(event) => void submit(event)}>
      <h2 id="registration-policy-title">註冊與邀請</h2>
      <div className="policy-grid">
        <fieldset className="choice-group" disabled={busy}>
          <legend>誰可以註冊</legend>
          {MODES.map((option) => (
            <label className="choice" key={option.value}>
              <input
                type="radio"
                name="registration-mode"
                value={option.value}
                checked={mode === option.value}
                disabled={!canChangeMode}
                onChange={() => setMode(option.value)}
              />
              <span className="choice-title">{option.title}</span>
              <span className="choice-hint">{option.hint}</span>
            </label>
          ))}
          {!canChangeMode && <p className="muted small">只有擁有者可以變更註冊方式。</p>}
        </fieldset>
        {mode === "invite_only" && (
          <fieldset className="choice-group" disabled={busy}>
            <legend>誰可以產生邀請</legend>
            {CREATORS.map((option) => (
              <label className="choice" key={option.value}>
                <input
                  type="radio"
                  name="invitation-creators"
                  value={option.value}
                  checked={creators === option.value}
                  onChange={() => setCreators(option.value)}
                />
                <span className="choice-title">{option.title}</span>
                <span className="choice-hint">{option.hint}</span>
              </label>
            ))}
            <p className="muted small">擁有者與管理員一律可以產生邀請。</p>
          </fieldset>
        )}
      </div>
      {changed && (
        <>
          <div className="field">
            <label htmlFor="registration-policy-reason">變更理由</label>
            <textarea
              id="registration-policy-reason"
              value={reason}
              maxLength={250}
              rows={2}
              onChange={(event) => setReason(event.currentTarget.value)}
              aria-describedby="registration-policy-reason-hint"
              disabled={busy}
            />
            <p id="registration-policy-reason-hint" className="muted small">5–250 字，會寫入操作紀錄。已發出的邀請不受影響。</p>
          </div>
          <div className="secret-actions">
            <button
              type="button"
              className="btn-text"
              disabled={busy}
              onClick={() => {
                setMode(policy.registration_mode);
                setCreators(policy.invitation_creators);
                setReason("");
                setError("");
              }}
            >
              取消
            </button>
            <button type="submit" disabled={busy || !reasonValid}>{busy ? "儲存中…" : "儲存"}</button>
          </div>
        </>
      )}
      {error && <Notice tone="error">{error}</Notice>}
    </form>
  );
}
