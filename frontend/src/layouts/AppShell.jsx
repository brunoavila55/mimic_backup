import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { useAuth } from '../hooks/useAuth'
import { Icon } from '../components/Icons'
import { HeaderTools } from '../network/components/tools'
import { useToast } from '../network/components/ui'

export function AppShell() {
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const { user, logout } = useAuth()
  const toast = useToast()
  const navigate = useNavigate()
  const location = useLocation()
  const sidebarRef = useRef(null)
  const menuRef = useRef(null)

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
    try { await logout(); navigate('/login', { replace: true }) } catch (error) { toast(error.message || 'Não foi possível sair. Tente de novo.', { tone: 'danger' }) }
  }
  const nav = (to, label, icon, end = false) => <NavLink end={end} to={to} className={({ isActive }) => `sidebar-link ${isActive ? 'active' : ''}`} onClick={() => setSidebarOpen(false)}><Icon name={icon}/><span>{label}</span></NavLink>

  return <div className={`layout react-layout ${sidebarOpen ? 'sidebar-open' : ''}`}>
    <a className="skip-link" href="#workspace-content">Pular para o conteúdo</a>
    <aside className="sidebar" id="workspace-navigation" ref={sidebarRef} aria-label="Menu do Mimic">
      <NavLink to="/" className="sidebar-logo" onClick={() => setSidebarOpen(false)}><img src="/static/img/logo.svg" alt=""/><span className="sidebar-logo-text">mimic</span></NavLink>
      <nav className="sidebar-nav" aria-label="Menu principal">
        {nav('/', 'Visão geral', 'dashboard', true)}
        {nav('/network/ia', 'IA', 'ai')}
        {nav('/network/equipamentos', 'Equipamentos', 'nodes')}
        {nav('/network/mapa', 'Mapa da rede', 'network')}
        {nav('/network/ips', 'Endereços IP', 'ips')}
        {nav('/settings', 'Configurações', 'settings')}
      </nav>
    </aside>
    <button type="button" className="sidebar-overlay" aria-label="Fechar menu" tabIndex={sidebarOpen ? 0 : -1} onClick={() => setSidebarOpen(false)}/>
    <main className="main is-app" inert={sidebarOpen ? true : undefined}>
      <header className="header">
                  <button ref={menuRef} type="button" className="mobile-menu-btn" aria-label="Abrir menu" aria-expanded={sidebarOpen} aria-controls="workspace-navigation" onClick={() => setSidebarOpen(true)}><Icon name="menu"/></button>
        <HeaderTools user={user} onLogout={handleLogout}/>
      </header>
      <div className="net app-content" id="workspace-content" tabIndex={-1} key={location.pathname}><Outlet /></div>
    </main>
  </div>
}
