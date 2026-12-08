import { useState } from "react";
import { Link, Navigate, NavLink, Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { AccessDeniedPage } from "./features/access/AccessDeniedPage";
import { AdminAuditPage } from "./features/admin/AdminAuditPage";
import { AdminBackupsPage } from "./features/admin/AdminBackupsPage";
import { AdminDevicesPage } from "./features/admin/AdminDevicesPage";
import { AdminInvitationsPage } from "./features/admin/AdminInvitationsPage";
import { AdminLogsPage } from "./features/admin/AdminLogsPage";
import { AdminMapPage } from "./features/admin/AdminMapPage";
import { AdminNotificationsPage } from "./features/admin/AdminNotificationsPage";
import { AdminOverviewPage } from "./features/admin/AdminOverviewPage";
import { AdminServicesPage } from "./features/admin/AdminServicesPage";
import { AdminSettingsPage } from "./features/admin/AdminSettingsPage";
import { AdminUsersPage } from "./features/admin/AdminUsersPage";
import { AdminLoginPage, postAdminLogout } from "./features/auth/AdminLoginPage";
import { HealthPage } from "./features/health/HealthPage";
import { SetupPage } from "./features/setup/SetupPage";
import { BuildVersion } from "./build/BuildGate";
import { MaterialIcon, type MaterialIconName } from "./design-system/MaterialIcon";
import { EmptyState } from "./design-system/Page";

type NavigationItem = { to: string; label: string; icon: MaterialIconName };

const navigation: Array<{ label?: string; items: NavigationItem[] }> = [
  { items: [{ to: "/overview", label: "總覽", icon: "dashboard" }] },
  {
    label: "運作",
    items: [
      { to: "/services", label: "服務", icon: "dns" },
      { to: "/devices", label: "裝置", icon: "smartphone" },
      { to: "/logs", label: "系統日誌", icon: "list" },
      { to: "/audit", label: "操作紀錄", icon: "history" },
    ],
  },
  {
    label: "成員",
    items: [
      { to: "/users", label: "使用者", icon: "group" },
      { to: "/invitations", label: "邀請", icon: "mail" },
    ],
  },
  {
    label: "伺服器",
    items: [
      { to: "/settings", label: "設定", icon: "settings" },
      { to: "/backups", label: "備份", icon: "backup" },
      { to: "/notifications", label: "推播", icon: "notifications" },
      { to: "/map", label: "地圖", icon: "map" },
    ],
  },
];

function SkipLink() {
  return (
    <a className="skip-link" href="#main" onClick={(event) => {
      event.preventDefault();
      document.getElementById("main")?.focus();
    }}>
      跳至主要內容
    </a>
  );
}

function Brand() {
  return (
    <>
      <img src="/orbit.png" alt="" aria-hidden="true" />
      <span>Orbit Console</span>
    </>
  );
}

function PublicFrame({ children }: { children: React.ReactNode }) {
  return (
    <div className="public-shell">
      <SkipLink />
      <header className="public-header">
        <Link className="brand" to="/login" aria-label="Orbit Console 登入"><Brand /></Link>
        <nav aria-label="公開頁面">
          <Link className="btn btn-text" to="/health">服務狀態</Link>
        </nav>
      </header>
      <main id="main" className="public-main" tabIndex={-1}>{children}</main>
      <footer className="public-footer"><BuildVersion /></footer>
    </div>
  );
}

function SidebarLogout() {
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  async function logout() {
    setBusy(true);
    setFailed(false);
    try {
      if (await postAdminLogout()) navigate("/login");
      else setFailed(true);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <button className="sidebar-link" type="button" onClick={logout} disabled={busy} aria-label="登出" title="登出">
        <MaterialIcon name="logout" />
        <span>{busy ? "登出中…" : "登出"}</span>
      </button>
      {failed && <p className="sidebar-error" role="alert">登出失敗，請重新整理後再試。</p>}
    </>
  );
}

function WorkspaceFrame({ children }: { children: React.ReactNode }) {
  return (
    <div className="app-shell">
      <SkipLink />
      <aside className="sidebar">
        <Link className="brand" to="/overview" aria-label="Orbit Console 總覽"><Brand /></Link>
        <nav className="nav" aria-label="管理工作區">
          {navigation.map((group, index) => (
            <div className="nav-group" key={group.label ?? index}>
              {group.label && <p className="nav-group-label" aria-hidden="true">{group.label}</p>}
              {group.items.map((item) => (
                <NavLink
                  aria-label={item.label}
                  className={({ isActive }) => (isActive ? "nav-link active" : "nav-link")}
                  key={item.to}
                  title={item.label}
                  to={item.to}
                >
                  <MaterialIcon name={item.icon} />
                  <span>{item.label}</span>
                </NavLink>
              ))}
            </div>
          ))}
        </nav>
        <div className="sidebar-footer">
          <SidebarLogout />
          <BuildVersion />
        </div>
      </aside>
      <main id="main" className="main" tabIndex={-1}>{children}</main>
    </div>
  );
}

function NotFound() {
  return (
    <section className="page" aria-labelledby="not-found-title">
      <h1 id="not-found-title">找不到頁面</h1>
      <EmptyState icon="error" action={<Link className="btn btn-tonal" to="/overview">回到總覽</Link>}>
        這個網址不存在。
      </EmptyState>
    </section>
  );
}

function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={<Navigate to="/login" replace />} />
      <Route path="/overview" element={<AdminOverviewPage />} />
      <Route path="/users" element={<AdminUsersPage />} />
      <Route path="/invitations" element={<AdminInvitationsPage />} />
      <Route path="/devices" element={<AdminDevicesPage />} />
      <Route path="/services" element={<AdminServicesPage />} />
      <Route path="/logs" element={<AdminLogsPage />} />
      <Route path="/audit" element={<AdminAuditPage />} />
      <Route path="/settings" element={<AdminSettingsPage />} />
      <Route path="/backups" element={<AdminBackupsPage />} />
      <Route path="/notifications" element={<AdminNotificationsPage />} />
      <Route path="/map" element={<AdminMapPage />} />
      <Route path="/health" element={<HealthPage />} />
      <Route path="/setup" element={<SetupPage />} />
      <Route path="/login" element={<AdminLoginPage />} />
      <Route path="/403" element={<AccessDeniedPage />} />
      <Route path="*" element={<NotFound />} />
    </Routes>
  );
}

const PUBLIC_ROUTES = new Set(["/login", "/health", "/setup", "/403"]);

export function App() {
  const location = useLocation();
  return PUBLIC_ROUTES.has(location.pathname)
    ? <PublicFrame><AppRoutes /></PublicFrame>
    : <WorkspaceFrame><AppRoutes /></WorkspaceFrame>;
}
