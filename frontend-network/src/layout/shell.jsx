import { useQuery } from '@tanstack/react-query'
import { DatabaseBackup, Gauge, LayoutDashboard, LogOut, Menu, Monitor, Moon, Network, Search, Server, Settings, Sun, TriangleAlert, Upload, X } from 'lucide-react'
import { Suspense, useEffect, useRef, useState } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { Logo } from '../components/logo'
import { buttonClass, cx, IconButton, SkeletonRows, useToast } from '../components/ui'
import { api } from '../lib/api'
import { useSession } from '../lib/session'
import { setTheme, useThemeChoice } from '../lib/theme'
import { MAX_FILES, useUploads } from '../lib/uploads'
import { SearchPalette } from './search'

const NAV = [
  { to: '/', label: 'Visão geral', icon: Gauge, end: true },
  { to: '/achados', label: 'Achados', icon: TriangleAlert },
  { to: '/equipamentos', label: 'Equipamentos', icon: Server },
  { to: '/mapa', label: 'Mapa da rede', icon: Network },
  { to: '/configuracoes', label: 'Conexões de IA e ajustes', icon: Settings },
]
const navItem = 'flex h-10 items-center gap-3 rounded-control px-3 text-sm font-medium transition-colors duration-100'

export const overviewQuery = { queryKey: ['overview'], queryFn: ({ signal }) => api('/overview', { signal }), refetchInterval: 60_000 }

function Nav({ onNavigate }) {
  const { data } = useQuery(overviewQuery)
  const open = data ? Object.values(data.counts).reduce((a, n) => a + n, 0) : 0
  return (
    <nav aria-label="Principal" className="flex-1 space-y-0.5 overflow-y-auto px-2.5 py-3">
      {NAV.map(({ to, label, icon: Icon, end }) => (
        <NavLink
          key={to}
          to={to}
          end={end}
          onClick={onNavigate}
          className={({ isActive }) =>
            cx(
              navItem,
              isActive ? 'bg-selected text-ink' : 'text-ink-2 hover:bg-surface-3 hover:text-ink',
            )
          }
        >
          {({ isActive }) => (
            <>
              <Icon size={18} aria-hidden className={isActive ? 'text-action' : ''} />
              <span className="flex-1">{label}</span>
              {to === '/achados' && open > 0 && (
                <span className="tnum text-xs font-semibold text-ink-2" title="Achados em aberto">
                  {open}
                </span>
              )}
            </>
          )}
        </NavLink>
      ))}
      <div className="mt-3 space-y-0.5 border-t border-line pt-3">
        {/* Mimic's own screens are another page of the same server. */}
        <a href="/" className={cx(navItem, 'text-ink-2 hover:bg-surface-3 hover:text-ink')}><LayoutDashboard size={18} aria-hidden />Painel do Mimic</a>
        <a href="/nodes" className={cx(navItem, 'text-ink-2 hover:bg-surface-3 hover:text-ink')}><DatabaseBackup size={18} aria-hidden />Nodes e backups</a>
      </div>
    </nav>
  )
}

const THEMES = [
  { value: 'sistema', label: 'Tema do sistema', icon: Monitor },
  { value: 'light', label: 'Tema claro', icon: Sun },
  { value: 'dark', label: 'Tema escuro', icon: Moon },
]

function SidebarFoot() {
  const { user, logout } = useSession()
  const theme = useThemeChoice()
  return (
    <div className="border-t border-line p-2.5">
      <div role="group" aria-label="Tema" className="mb-1.5 flex gap-0.5 px-1">
        {THEMES.map((t) => (
          <IconButton key={t.value} icon={t.icon} size={16} label={t.label} aria-pressed={theme === t.value} onClick={() => setTheme(t.value)} className={cx('size-8', theme === t.value && 'bg-selected text-ink')} />
        ))}
      </div>
      <div className="flex items-center gap-2 pl-3">
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{user.name}</span>
        <IconButton icon={LogOut} size={16} label="Sair" onClick={logout} />
      </div>
    </div>
  )
}

function Brand() {
  return (
    <Link to="/" className="flex h-14 items-center gap-2.5 rounded-control px-4">
      <Logo size={36} />
      <span className="text-base font-semibold tracking-tight">Mimic</span>
    </Link>
  )
}

function UploadProgress() {
  const { items } = useUploads()
  const active = items.filter((i) => i.state === 'esperando' || i.state === 'enviando').length
  const { pathname } = useLocation()
  if (!active || pathname === '/enviar') return null
  return (
    <Link to="/enviar" className="hidden text-sm font-medium text-action underline-offset-4 hover:underline sm:block">
      Enviando, faltam {active}
    </Link>
  )
}

/** Files dropped anywhere go to the upload screen. */
function DropZone() {
  const [over, setOver] = useState(false)
  const depth = useRef(0)
  const { add } = useUploads()
  const navigate = useNavigate()
  const toast = useToast()
  useEffect(() => {
    const hasFiles = (e) => e.dataTransfer?.types?.includes('Files')
    const enter = (e) => {
      if (!hasFiles(e)) return
      depth.current++
      setOver(true)
    }
    const leave = (e) => {
      if (!hasFiles(e)) return
      if (--depth.current <= 0) setOver(false)
    }
    const move = (e) => hasFiles(e) && e.preventDefault()
    const drop = (e) => {
      if (!hasFiles(e)) return
      e.preventDefault()
      depth.current = 0
      setOver(false)
      const { skipped } = add(e.dataTransfer.files)
      if (skipped) toast(`São até ${MAX_FILES} arquivos por vez. ${skipped} ficaram de fora.`, { tone: 'danger' })
      navigate('/enviar')
    }
    const on = { dragenter: enter, dragleave: leave, dragover: move, drop }
    Object.entries(on).forEach(([k, f]) => window.addEventListener(k, f))
    return () => Object.entries(on).forEach(([k, f]) => window.removeEventListener(k, f))
  }, [add, navigate, toast])
  if (!over) return null
  return (
    <div className="anim-fade pointer-events-none fixed inset-0 z-50 grid place-items-center bg-scrim p-6">
      <div className="rounded-panel border-2 border-dashed border-action bg-surface px-10 py-8 text-center shadow-pop">
        <Upload size={28} className="mx-auto mb-2 text-action" aria-hidden />
        <p className="text-lg font-semibold">Solte para enviar</p>
        <p className="text-sm text-ink-2">Um .txt por equipamento, até {MAX_FILES} de uma vez</p>
      </div>
    </div>
  )
}

export function Shell() {
  const { user } = useSession()
  const [menu, setMenu] = useState(false)
  const [search, setSearch] = useState(false)
  const { pathname } = useLocation()
  const main = useRef(null)

  useEffect(() => {
    const onKey = (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setSearch(true)
      }
      if (e.key === 'Escape') setMenu(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  useEffect(() => {
    main.current?.scrollTo?.(0, 0)
  }, [pathname])

  return (
    <div className="flex h-full">
      <a href="#conteudo" className="sr-only z-50 rounded-control bg-surface px-3 py-2 focus:not-sr-only focus:fixed focus:top-2 focus:left-2">
        Pular para o conteúdo
      </a>
      <aside className="hidden w-(--sidebar) shrink-0 flex-col border-r border-line bg-surface lg:flex">
        <Brand />
        <Nav />
        <SidebarFoot />
      </aside>

      {menu && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <button type="button" aria-label="Fechar menu" className="anim-fade absolute inset-0 bg-scrim" onClick={() => setMenu(false)} />
          <aside className="anim-fade absolute inset-y-0 left-0 flex w-64 flex-col bg-surface shadow-pop">
            <div className="flex items-center justify-between pr-2">
              <Brand />
              <IconButton icon={X} label="Fechar menu" onClick={() => setMenu(false)} />
            </div>
            <Nav onNavigate={() => setMenu(false)} />
            <SidebarFoot />
          </aside>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-(--topbar) shrink-0 items-center gap-2 border-b border-line bg-surface px-3 lg:px-6">
          <IconButton icon={Menu} label="Abrir menu" className="lg:hidden" onClick={() => setMenu(true)} />
          <button
            type="button"
            onClick={() => setSearch(true)}
            className="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-control border border-line-strong px-3 text-sm text-ink-3 hover:bg-surface-2 sm:max-w-md"
          >
            <Search size={16} aria-hidden className="shrink-0" />
            <span className="truncate">
              Buscar<span className="max-sm:hidden"> equipamento, IP ou achado</span>
            </span>
            <kbd className="ml-auto rounded border border-line px-1.5 font-sans text-xs max-md:hidden">Ctrl K</kbd>
          </button>
          <div className="ml-auto flex items-center gap-3">
            <UploadProgress />
            {!user.can_write && <span className="text-sm text-ink-2 max-sm:hidden">Seu usuário só consulta</span>}
            {user.can_write && <Link to="/enviar" className={buttonClass('primary')}>
              <Upload size={16} aria-hidden />
              <span>
                Enviar<span className="max-sm:hidden"> backups</span>
              </span>
            </Link>}
          </div>
        </header>
        <main ref={main} id="conteudo" tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto outline-none">
          <Suspense fallback={<SkeletonRows />}>
            <Outlet />
          </Suspense>
        </main>
      </div>
      {user.can_write && <DropZone />}
      {search && <SearchPalette onClose={() => setSearch(false)} />}
    </div>
  )
}
