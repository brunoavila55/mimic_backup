import { ChevronDown, CircleUser, LogOut, Moon, Search, Sun, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { useSession } from '../lib/session'
import { MAX_FILES, useUploads } from '../lib/uploads'
import { SearchPalette } from './search'
import { useToast } from './ui'
import { label as labelOf } from '../../lib/labels'
import { version } from '../../../package.json'

function UploadProgress() {
  const { items } = useUploads()
  const active = items.filter((i) => i.state === 'esperando' || i.state === 'enviando').length
  const { pathname } = useLocation()
  if (!active || pathname === '/network/enviar') return null
  return (
    <Link to="/network/enviar" className="hidden text-sm font-medium text-action underline-offset-4 hover:underline sm:block">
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
      navigate('/network/enviar')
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

const applyTheme = (theme) => {
  if (theme === 'light') document.documentElement.dataset.theme = 'light'
  else delete document.documentElement.dataset.theme
  try {
    localStorage.setItem('mimic-theme', theme)
  } catch {
    /* Storage may be blocked. The choice lasts until the page is closed. */
  }
}

const menuItem = 'flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm -outline-offset-2 hover:bg-surface-2'

function UserMenu({ user, onLogout }) {
  const [open, setOpen] = useState(false)
  const [light, setLight] = useState(() => document.documentElement.dataset.theme === 'light')
  const box = useRef(null)
  useEffect(() => {
    if (!open) return
    const away = (e) => !box.current?.contains(e.target) && setOpen(false)
    const esc = (e) => {
      if (e.key !== 'Escape') return
      setOpen(false)
      box.current?.querySelector('button')?.focus()
    }
    document.addEventListener('pointerdown', away)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('pointerdown', away)
      document.removeEventListener('keydown', esc)
    }
  }, [open])
  const toggle = () => {
    applyTheme(light ? 'dark' : 'light')
    setLight(!light)
  }
  return (
    <div ref={box} className="relative">
      <button type="button" aria-expanded={open} aria-controls="menu-da-pessoa" onClick={() => setOpen(!open)} className="flex h-11 items-center gap-2 rounded-control px-2 text-sm text-ink-2 hover:bg-surface-2 hover:text-ink">
        <span className="max-w-60 truncate max-md:sr-only">{user.username} · {labelOf(user.role)}</span>
        <CircleUser size={22} className="md:hidden" aria-hidden />
        <ChevronDown size={16} aria-hidden />
      </button>
      {open && (
        <div id="menu-da-pessoa" className="anim-fade absolute top-full right-0 z-40 mt-1 w-60 overflow-hidden rounded-panel border border-line bg-surface py-1 shadow-pop">
          <p className="truncate px-4 pt-2 pb-1 text-xs text-ink-3 md:hidden">{user.username} · {labelOf(user.role)}</p>
          <Link to="/settings/profile" className={menuItem} onClick={() => setOpen(false)}><CircleUser size={17} className="text-ink-3" aria-hidden />Meu perfil</Link>
          <button type="button" className={menuItem} onClick={toggle}>{light ? <Moon size={17} className="text-ink-3" aria-hidden /> : <Sun size={17} className="text-ink-3" aria-hidden />}{light ? 'Usar a versão escura' : 'Usar a versão clara'}</button>
          <button type="button" className={menuItem} onClick={onLogout}><LogOut size={17} className="text-ink-3" aria-hidden />Sair</button>
          <p className="border-t border-line px-4 pt-2 pb-1 text-xs text-ink-3">Mimic v{version}</p>
        </div>
      )}
    </div>
  )
}

/** Search and the person, shown in the header of every screen. */
export function HeaderTools({ user, onLogout }) {
  const { user: session } = useSession()
  const [search, setSearch] = useState(false)
  useEffect(() => {
    const onKey = (e) => {
      if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== 'k') return
      e.preventDefault()
      setSearch(true)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  return (
    <div className="net flex min-w-0 flex-1 items-center gap-3">
      <button
        type="button"
        onClick={() => setSearch(true)}
        className="flex h-11 min-w-0 max-w-[35rem] flex-1 items-center gap-2.5 rounded-control border border-line-strong px-3.5 text-sm text-ink-3 hover:bg-surface-2"
      >
        <Search size={16} aria-hidden className="shrink-0" />
        <span className="min-w-0 flex-1 truncate text-left">Buscar nome, IP ou texto da configuração</span>
        <kbd className="font-mono text-xs max-lg:hidden">Ctrl K</kbd>
      </button>
      <div className="ml-auto flex items-center gap-3">
        <UploadProgress />
        <UserMenu user={user} onLogout={onLogout} />
      </div>
      {session.can_write && <DropZone />}
      {search && <SearchPalette onClose={() => setSearch(false)} />}
    </div>
  )
}
