import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../hooks/useAuth'
import { Icon } from '../components/Icons'
import { useToast } from '../components/Toast'

export function AppShell() {
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const { user, logout } = useAuth()
  const { notify } = useToast()
  const navigate = useNavigate()
  const location = useLocation()
  const sidebarRef = useRef(null)
  const menuRef = useRef(null)
  const title = location.pathname.startsWith('/nodes/') ? 'Node details' : location.pathname.startsWith('/nodes') ? 'Nodes' : location.pathname.startsWith('/settings') ? 'Settings' : 'Overview'

  useEffect(() => {
    if (!sidebarOpen) return
    const previousOverflow = document.body.style.overflow
    const menuButton = menuRef.current
    document.body.style.overflow = 'hidden'
    sidebarRef.current?.querySelector('a, button')?.focus()
    const onKey = (event) => {
      if (event.key === 'Escape') setSidebarOpen(false)
      if (event.key === 'Tab') {
        const items = [...sidebarRef.current.querySelectorAll('a, button')].filter((item) => item.getClientRects().length)
        const first = items[0], last = items.at(-1)
        if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus() }
        if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus() }
      }
    }
    document.addEventListener('keydown', onKey)
    return () => { document.body.style.overflow = previousOverflow; document.removeEventListener('keydown', onKey); menuButton?.focus() }
  }, [sidebarOpen])

  const handleLogout = async () => {
    try { await logout(); navigate('/login', { replace: true }) } catch (error) { notify(error.message || 'Could not sign out. Please try again.', 'error') }
  }
  // The network screens are a separate page of the same server.
  const external = (href, label, icon) => <a href={href} className="sidebar-link"><Icon name={icon}/><span>{label}</span><Icon name="arrow" size={14} className="nav-chevron"/></a>
  const nav = (to, label, icon, end = false) => <NavLink end={end} to={to} className={({ isActive }) => `sidebar-link ${isActive ? 'active' : ''}`} onClick={() => setSidebarOpen(false)}><Icon name={icon}/><span>{label}</span><Icon name="arrow" size={14} className="nav-chevron"/></NavLink>

  return <div className={`layout react-layout ${sidebarOpen ? 'sidebar-open' : ''}`}>
    <a className="skip-link" href="#workspace-content">Skip to content</a>
    <aside className="sidebar" id="workspace-navigation" ref={sidebarRef} aria-label="Workspace navigation">
      <NavLink to="/" className="sidebar-logo" onClick={() => setSidebarOpen(false)}><img src="/static/img/logo.svg" alt=""/><span className="sidebar-logo-text">mimic<span>BACKUP SYSTEMS</span></span></NavLink>
      <div className="workspace-label"><span className="workspace-monogram">M</span><div><strong>Network workspace</strong><small>Configuration management</small></div></div>
      <nav className="sidebar-nav" aria-label="Primary navigation">
        <div className="sidebar-section">Workspace</div>
        {nav('/', 'Overview', 'dashboard', true)}
        {nav('/nodes', 'Nodes', 'nodes')}
        <div className="sidebar-section">Network</div>
        {external('/network/mapa', 'Network map', 'network')}
        {external('/network/achados', 'Findings', 'alert')}
        {external('/network/conectar', 'Connect your AI', 'plug')}
        <div className="sidebar-section">Administration</div>
        {nav('/settings', 'Settings', 'settings')}
      </nav>
      <div className="sidebar-note"><Icon name="shield" size={20}/><strong>Your recovery starts here.</strong><p>Keep every configuration accounted for.</p></div>
      <div className="sidebar-user"><div className="sidebar-user-inner"><div className="user-avatar">{user.avatar ? <img src={user.avatar} alt=""/> : user.username.slice(0, 2).toUpperCase()}</div><div className="user-info"><div className="user-name">{user.username}</div><div className="user-role">{user.role}</div></div></div><button type="button" className="sidebar-logout" onClick={handleLogout}><Icon name="logout" size={16}/><span>Log out</span></button></div>
    </aside>
    <button type="button" className="sidebar-overlay" aria-label="Close menu" tabIndex={sidebarOpen ? 0 : -1} onClick={() => setSidebarOpen(false)}/>
    <main className="main" inert={sidebarOpen ? true : undefined}>
      <header className="header"><div className="header-left"><button ref={menuRef} type="button" className="mobile-menu-btn" aria-label="Open navigation" aria-expanded={sidebarOpen} aria-controls="workspace-navigation" onClick={() => setSidebarOpen(true)}><Icon name="menu"/></button><div className="breadcrumb"><span className="breadcrumb-root">Workspace</span><Icon name="arrow" size={13}/><span className="breadcrumb-current">{title}</span></div></div><div className="header-right"><span className="react-live"><Icon name="shield" size={15}/>Authenticated session</span><span className="header-divider"/><span className="header-avatar" aria-hidden="true">{user.username.slice(0, 2).toUpperCase()}</span></div></header>
      <div className="content page-enter" id="workspace-content" tabIndex={-1}><Outlet /></div>
      <footer className="app-footer"><span>Mimic Backup Systems</span><span>Configuration clarity. Recovery confidence. <span className="footer-version">v0.9.0</span></span></footer>
    </main>
  </div>
}
