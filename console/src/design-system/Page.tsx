import { useEffect, useRef } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { MaterialIcon, type MaterialIconName } from "./MaterialIcon";

export type LoadStatus = "loading" | "unauthenticated" | "error" | "offline";
export type Tone = "success" | "warning" | "error" | "info" | "neutral";

export function formatDateTime(value: string): string {
  return new Intl.DateTimeFormat("zh-TW", {
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  }).format(new Date(value));
}

export function roleLabel(role: "owner" | "admin"): string {
  return role === "owner" ? "擁有者" : "管理員";
}

export function Page({
  titleId,
  title,
  actions,
  meta,
  className,
  children,
}: {
  titleId: string;
  title: string;
  actions?: ReactNode;
  meta?: ReactNode;
  className?: string;
  children?: ReactNode;
}) {
  return (
    <section className={className ? `page ${className}` : "page"} aria-labelledby={titleId}>
      <header className="page-header">
        <div className="page-heading">
          <h1 id={titleId}>{title}</h1>
          {meta && <div className="page-meta">{meta}</div>}
        </div>
        {actions && <div className="page-actions">{actions}</div>}
      </header>
      {children}
    </section>
  );
}

const STATUS_COPY: Record<LoadStatus, { icon: MaterialIconName | null; text: string }> = {
  loading: { icon: null, text: "載入中…" },
  unauthenticated: { icon: "lock", text: "登入已過期，請重新登入。" },
  error: { icon: "error", text: "無法載入，請重試。" },
  offline: { icon: "cloud-off", text: "目前離線，連線後再重試。" },
};

/** Full-area loading, signed-out, error and offline state for a page. */
export function PageStatus({ status, onRetry }: { status: LoadStatus; onRetry: () => void }) {
  const copy = STATUS_COPY[status];
  return (
    <div className={`state state-${status}`}>
      {copy.icon
        ? <MaterialIcon className="state-icon" name={copy.icon} />
        : <span className="spinner" aria-hidden="true" />}
      <p role="status" aria-live="polite">{copy.text}</p>
      {status === "unauthenticated" && <Link className="btn" to="/login">重新登入</Link>}
      {(status === "error" || status === "offline") && (
        <button type="button" className="btn btn-tonal" onClick={onRetry}>重試</button>
      )}
    </div>
  );
}

/** Empty or informational state inside a card. */
export function EmptyState({ icon, children, action }: { icon: MaterialIconName; children: ReactNode; action?: ReactNode }) {
  return (
    <div className="state state-empty">
      <MaterialIcon className="state-icon" name={icon} />
      <p role="status">{children}</p>
      {action}
    </div>
  );
}

export function Badge({ tone, children }: { tone: Tone; children: ReactNode }) {
  return (
    <span className={`badge badge-${tone}`}>
      <span className="badge-dot" aria-hidden="true" />
      {children}
    </span>
  );
}

export function IconButton({
  icon,
  label,
  onClick,
  disabled,
}: {
  icon: MaterialIconName;
  label: string;
  onClick: () => void;
  disabled?: boolean;
}) {
  return (
    <button type="button" className="icon-btn" aria-label={label} title={label} onClick={onClick} disabled={disabled}>
      <MaterialIcon name={icon} />
    </button>
  );
}

export function RefreshButton({ onClick }: { onClick: () => void }) {
  return <IconButton icon="refresh" label="重新整理" onClick={onClick} />;
}

export function Notice({ tone = "info", children }: { tone?: Tone; children: ReactNode }) {
  return <div className={`notice notice-${tone}`} role="status" aria-live="polite">{children}</div>;
}

export function Pager({
  label,
  summary,
  hasPrevious,
  hasNext,
  onPrevious,
  onNext,
}: {
  label: string;
  summary: string;
  hasPrevious: boolean;
  hasNext: boolean;
  onPrevious: () => void;
  onNext: () => void;
}) {
  if (!hasPrevious && !hasNext) return null;
  return (
    <nav className="pager" aria-label={label}>
      <span aria-live="polite">{summary}</span>
      <IconButton icon="chevron-left" label="上一頁" onClick={onPrevious} disabled={!hasPrevious} />
      <IconButton icon="chevron-right" label="下一頁" onClick={onNext} disabled={!hasNext} />
    </nav>
  );
}

/** Modal confirmation surface. Escape and the close button both cancel. */
export function Dialog({
  titleId,
  title,
  onClose,
  children,
}: {
  titleId: string;
  title: string;
  onClose: () => void;
  children: ReactNode;
}) {
  const panel = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const first = panel.current?.querySelector<HTMLElement>("textarea, input, select, button");
    first?.focus();
    function onKey(event: KeyboardEvent) {
      if (event.key === "Escape") close.current();
    }
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      previous?.focus?.();
    };
  }, []);
  return (
    <div className="dialog-scrim" onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }}>
      <div className="dialog" role="dialog" aria-modal="true" aria-labelledby={titleId} ref={panel}>
        <h2 id={titleId}>{title}</h2>
        {children}
      </div>
    </div>
  );
}
