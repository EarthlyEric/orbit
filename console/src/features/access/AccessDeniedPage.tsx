import { Link } from "react-router-dom";
import { MaterialIcon } from "../../design-system/MaterialIcon";

export function AccessDeniedPage() {
  return (
    <section className="page" aria-labelledby="access-denied-title">
      <div className="state">
        <MaterialIcon className="state-icon" name="lock" />
        <h1 id="access-denied-title">沒有權限</h1>
        <p role="status" aria-live="polite">這個帳號不能使用此頁面。</p>
        <nav className="auth-links" aria-label="沒有權限後續操作">
          <Link className="btn btn-tonal" to="/overview">回到總覽</Link>
          <Link className="btn btn-text" to="/login">切換帳號</Link>
        </nav>
      </div>
    </section>
  );
}
