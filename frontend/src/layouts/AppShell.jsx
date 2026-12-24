import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { useAuth } from '../hooks/useAuth'
import { Icon } from '../components/Icons'
import { useToast } from '../components/Toast'
import { NetworkTools } from '../network/components/tools'

export function AppShell() {
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const { user, logout } = useAuth()
  const { notify } = useToast()
  const navigate = useNavigate()
  const location = useLocation()
  const sidebarRef = useRef(null)
  const menuRef = useRef(null)
  const network = /^\/network(\/|$)/.test(location.pathname)
  const title = network ? 'Network' : location.pathname.startsWith('/nodes/') ? 'Node details' : location.pathname.startsWith('/nodes') ? 'Nodes' : location.pathname.startsWith('/settings') ? 'Settings' : 'Overview'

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
        {nav('/network', 'Analysis', 'activity', true)}
        {nav('/network/mapa', 'Network map', 'network')}
        {nav('/network/achados', 'Findings', 'alert')}
        {nav('/network/equipamentos', 'Devices', 'nodes')}
        {nav('/network/configuracoes', 'AI connections', 'plug')}
        <div className="sidebar-section">Administration</div>
        {nav('/settings', 'Settings', 'settings')}
      </nav>
      <div className="sidebar-user"><div className="sidebar-user-inner"><div className="user-avatar">{user.avatar ? <img src={user.avatar} alt=""/> : user.username.slice(0, 2).toUpperCase()}</div><div className="user-info"><div className="user-name">{user.username}</div><div className="user-role">{user.role}</div></div></div><button type="button" className="sidebar-logout" onClick={handleLogout}><Icon name="logout" size={16}/><span>Log out</span></button></div>
    </aside>
    <button type="button" className="sidebar-overlay" aria-label="Close menu" tabIndex={sidebarOpen ? 0 : -1} onClick={() => setSidebarOpen(false)}/>
    <main className={`main ${network ? 'is-network' : ''}`} inert={sidebarOpen ? true : undefined}>
      <header className="header"><div className="header-left"><button ref={menuRef} type="button" className="mobile-menu-btn" aria-label="Open navigation" aria-expanded={sidebarOpen} aria-controls="workspace-navigation" onClick={() => setSidebarOpen(true)}><Icon name="menu"/></button><div className="breadcrumb"><span className="breadcrumb-root">Workspace</span><Icon name="arrow" size={13}/><span className="breadcrumb-current">{title}</span></div></div><div className="header-right">{network && <NetworkTools/>}<span className="react-live"><Icon name="shield" size={15}/>Authenticated session</span><span className="header-divider"/><span className="header-avatar" aria-hidden="true">{user.username.slice(0, 2).toUpperCase()}</span></div></header>
      {network
        ? <div className="net network-content" id="workspace-content" tabIndex={-1} key={location.pathname}><Outlet /></div>
        : <div className="content page-enter" id="workspace-content" tabIndex={-1}><Outlet /></div>}
      {!network && <footer className="app-footer"><span>Mimic Backup Systems</span><span>Configuration clarity. Recovery confidence. <span className="footer-version">v0.9.0</span></span></footer>}
    </main>
  </div>
}
