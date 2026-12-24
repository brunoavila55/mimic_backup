import { Search, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { useSession } from '../lib/session'
import { MAX_FILES, useUploads } from '../lib/uploads'
import { SearchPalette } from './search'
import { buttonClass, useToast } from './ui'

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

/** Files dropped anywhere in the network screens go to the upload screen. */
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

/** Search and upload, shown in Mimic's header while a network screen is open. */
export function NetworkTools() {
  const { user } = useSession()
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
    <div className="net flex items-center gap-3">
      <UploadProgress />
      <button
        type="button"
        aria-label="Buscar equipamento, IP ou achado"
        onClick={() => setSearch(true)}
        className="flex h-9 items-center gap-2 rounded-control border border-line-strong px-3 text-sm text-ink-3 hover:bg-surface-2"
      >
        <Search size={16} aria-hidden className="shrink-0" />
        <span className="max-lg:hidden">Buscar equipamento, IP ou achado</span>
        <kbd className="rounded border border-line px-1.5 text-xs max-lg:hidden">Ctrl K</kbd>
      </button>
      {user.can_write && (
        <Link to="/network/enviar" className={buttonClass('primary')}>
          <Upload size={16} aria-hidden />
          <span>
            Enviar<span className="max-sm:hidden"> backups</span>
          </span>
        </Link>
      )}
      {user.can_write && <DropZone />}
      {search && <SearchPalette onClose={() => setSearch(false)} />}
    </div>
  )
}
