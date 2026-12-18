import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '../auth';

export default function AppShell({ children }: { children: ReactNode }) {
  const { username, logout } = useAuth();
  return (
    <div className="app-shell">
      <header className="topbar">
        <Link className="brand-lockup brand-lockup--compact" to="/" aria-label="pi-cam 首页">
          <span className="brand-mark" aria-hidden="true">
            <span className="brand-lens" />
          </span>
          <span className="brand-name">pi-cam</span>
        </Link>
        <nav className="topnav" aria-label="主导航">
          <Link className="topnav-item is-active" to="/">
            实时监控
          </Link>
        </nav>
        <div className="topbar-right">
          <span className="user-chip" title={username ?? ''}>
            {username ?? '—'}
          </span>
          <button
            className="button button-ghost"
            type="button"
            onClick={() => {
              void logout();
            }}
          >
            退出
          </button>
        </div>
      </header>
      <main className="page">{children}</main>
      <footer className="footer">pi-cam · 本地视频监控</footer>
    </div>
  );
}
