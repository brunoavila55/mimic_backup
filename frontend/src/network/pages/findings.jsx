import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Search, ShieldAlert, SlidersHorizontal, Upload, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { AiHeader } from '../components/ai-header'
import { FindingDetail } from '../components/finding-detail'
import {
  Button, buttonClass, cx, EmptyState, ErrorState, IconButton, Input, Select, SeverityBadge, SeverityIcon, SkeletonRows, StatusBadge,
} from '../components/ui'
import { api, query } from '../lib/api'
import { fmtAgo, fmtNumber, plural } from '../lib/format'
import { useDebounced, useFilters, useMedia, useTitle } from '../lib/hooks'
import { SEVERITIES, severityLabel } from '../lib/labels'
import { useSession } from '../lib/session'

const STATUS_VIEWS = {
  '': { label: 'Em aberto', status: 'aberto,confirmado' },
  encerrados: { label: 'Encerrados', status: 'risco_aceito,falso_positivo,resolvido' },
  todos: { label: 'Todos', status: '' },
}

function SeverityFilter({ counts, selected, onChange }) {
  const toggle = (s) => onChange(selected.includes(s) ? selected.filter((x) => x !== s) : SEVERITIES.filter((x) => x === s || selected.includes(x)))
  return (
    <div role="group" aria-label="Severidade" className="flex gap-1.5 overflow-x-auto px-4 pb-3 lg:px-8">
      {SEVERITIES.map((s) => {
        const on = selected.includes(s)
        return (
          <button
            key={s}
            type="button"
            aria-pressed={on}
            onClick={() => toggle(s)}
            className={cx(
              'flex h-9 shrink-0 items-center gap-2 rounded-control border px-3 text-sm max-md:h-10',
              on ? 'border-action bg-selected' : 'border-line bg-surface hover:border-line-strong',
            )}
          >
            <SeverityIcon severity={s} size={16} />
            <span className="font-medium">{severityLabel[s]}</span>
            <span className="tnum text-ink-2">{counts ? fmtNumber(counts[s]) : '–'}</span>
          </button>
        )
      })}
    </div>
  )
}

function Row({ finding: f, selected, onOpen }) {
  const names = f.devices.map((d) => d.name)
  return (
    <li>
      <button
        type="button"
        data-finding={f.id}
        aria-current={selected || undefined}
        onClick={() => onOpen(f.id)}
        className={cx(
          'flex w-full items-start gap-3 border-b border-line px-4 py-3 text-left -outline-offset-2 lg:px-8',
          selected ? 'bg-selected' : 'hover:bg-surface-2',
        )}
      >
        <SeverityBadge severity={f.severity} className="mt-px w-20" />
        <span className="min-w-0 flex-1">
          <span className="block font-medium text-pretty">{f.title}</span>
          <span className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-sm text-ink-2">
            <span className="font-mono text-xs wrap-anywhere">{names.slice(0, 3).join(', ')}{names.length > 3 && ` e mais ${names.length - 3}`}</span>
            {f.site_names.length > 0 && <span className="text-xs">{f.site_names.join(', ')}</span>}
          </span>
        </span>
        <span className="flex shrink-0 flex-col items-end gap-1 text-xs text-ink-3">
          {f.status !== 'aberto' && <StatusBadge status={f.status} />}
          <span className="max-sm:hidden">{fmtAgo(f.created_at)}</span>
        </span>
      </button>
    </li>
  )
}

export default function FindingsPage() {
  const { user } = useSession()
  useTitle('Achados')
  const filters = useFilters()
  const severity = filters.list('severidade')
  const view = STATUS_VIEWS[filters.get('status')] ? filters.get('status') : ''
  const site = filters.get('local')
  const device = filters.get('equipamento')
  const [text, setText] = useState(filters.get('q'))
  const q = useDebounced(text.trim())
  const { set } = filters
  useEffect(() => set({ q }), [q, set])
  const openId = Number(filters.get('achado')) || null
  const split = useMedia('(min-width: 1100px)')
  const [more, setMore] = useState(Boolean(site || device))

  const params = { severity: severity.join(','), status: STATUS_VIEWS[view].status, site_id: site, device_id: device, q }
  const list = useInfiniteQuery({
    queryKey: ['findings', params],
    queryFn: ({ pageParam, signal }) => api('/findings' + query({ ...params, cursor: pageParam }), { signal }),
    initialPageParam: null,
    getNextPageParam: (p) => p.next_cursor,
    placeholderData: (prev) => prev,
  })
  const sites = useQuery({ queryKey: ['sites'], queryFn: () => api('/sites') })
  const devices = useQuery({ queryKey: ['devices'], queryFn: () => api('/devices') })

  const items = list.data?.pages.flatMap((p) => p.items) ?? []
  const first = list.data?.pages[0]
  const filtered = severity.length > 0 || site || device || q
  const open = (id) => set({ achado: id }, { replace: Boolean(openId) })
  const close = () => {
    set({ achado: null })
    requestAnimationFrame(() => document.querySelector(`[data-finding="${openId}"]`)?.focus())
  }
  const clear = () => {
    setText('')
    set({ severidade: null, local: null, equipamento: null, q: null })
  }

  const sentinel = useRef(null)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = list
  useEffect(() => {
    if (!hasNextPage || !sentinel.current) return
    const o = new IntersectionObserver(([e]) => e.isIntersecting && !isFetchingNextPage && fetchNextPage(), { rootMargin: '300px' })
    o.observe(sentinel.current)
    return () => o.disconnect()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])

  return (
    <div className="flex h-full">
      <div className={cx('flex min-w-0 flex-1 flex-col', openId && !split && 'hidden')}>
        <AiHeader on="achados" className="px-4 pt-6 pb-3 lg:px-8" />
        <div className="px-4 pb-3 lg:px-8">
          <div role="group" aria-label="Situação" className="flex gap-4 text-sm">
            {Object.entries(STATUS_VIEWS).map(([k, v]) => (
              <button
                key={k}
                type="button"
                aria-pressed={view === k}
                onClick={() => set({ status: k })}
                className={cx('border-b-2 pb-0.5 font-medium max-md:py-2', view === k ? 'border-action text-ink' : 'border-transparent text-ink-2 hover:text-ink')}
              >
                {v.label}
              </button>
            ))}
          </div>
        </div>
        <SeverityFilter counts={first?.counts} selected={severity} onChange={(v) => set({ severidade: v })} />
        <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 pb-3 lg:px-8">
          <div className="relative min-w-0 flex-1 basis-60">
            <Search size={16} className="absolute top-1/2 left-3 -translate-y-1/2 text-ink-3" aria-hidden />
            <Input type="search" aria-label="Buscar nos achados" placeholder="Buscar no título" className="pl-9" value={text} onChange={(e) => setText(e.target.value)} />
          </div>
          <Button icon={SlidersHorizontal} aria-expanded={more} onClick={() => setMore(!more)} className="sm:hidden">
            Filtros
          </Button>
          <div className={cx('flex flex-1 basis-96 gap-2 sm:flex', !more && 'max-sm:hidden')}>
            <Select aria-label="Local" value={site} onChange={(e) => set({ local: e.target.value })}>
              <option value="">Todos os locais</option>
              {sites.data?.items.map((s) => (
                <option key={s.id} value={s.id}>{s.name}</option>
              ))}
            </Select>
            <Select aria-label="Equipamento" value={device} onChange={(e) => set({ equipamento: e.target.value })}>
              <option value="">Todos os equipamentos</option>
              {devices.data?.items.map((d) => (
                <option key={d.id} value={d.id}>{d.name}</option>
              ))}
            </Select>
          </div>
          {filtered && (
            <Button look="quiet" icon={X} onClick={clear}>
              Limpar
            </Button>
          )}
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto bg-surface">
          {list.isPending ? (
            <SkeletonRows className="h-14" />
          ) : list.isError && !list.data ? (
            <ErrorState error={list.error} onRetry={list.refetch} />
          ) : items.length === 0 ? (
            filtered ? (
              <EmptyState icon={Search} title="Nenhum achado com esses filtros" action={<Button onClick={clear}>Limpar filtros</Button>} />
            ) : view === '' ? (
              <EmptyState
                icon={ShieldAlert}
                title="Nenhum achado em aberto"
                action={
                  <>
                    <Link to="/network/ia/conectar" className={buttonClass('primary')}>Conectar sua IA</Link>
                    {user.can_write && <Link to="/network/enviar" className={buttonClass()}><Upload size={16} aria-hidden />Enviar backups</Link>}
                  </>
                }
              >
                Os achados aparecem quando a IA lê os backups e analisa a rede.
              </EmptyState>
            ) : (
              <EmptyState icon={ShieldAlert} title="Nada por aqui ainda">Achados marcados como resolvidos, risco aceito ou falso positivo ficam nesta lista.</EmptyState>
            )
          ) : (
            <>
              <p className="sr-only" role="status">{plural(first.total, 'achado', 'achados')}</p>
              <ul>
                {items.map((f) => (
                  <Row key={f.id} finding={f} selected={f.id === openId} onOpen={open} />
                ))}
              </ul>
              <div ref={sentinel} />
              {isFetchingNextPage && <SkeletonRows rows={2} className="h-14" />}
              {!hasNextPage && <p className="px-6 py-4 text-center text-xs text-ink-3">{plural(first.total, 'achado', 'achados')}</p>}
            </>
          )}
        </div>
      </div>
      {openId && (
        <aside aria-label="Detalhe do achado" className={cx('anim-panel flex min-w-0 flex-col bg-surface', split ? 'w-[min(52%,760px)] border-l border-line' : 'w-full')}>
          <FindingDetail key={openId} id={openId} closeButton={<IconButton icon={X} label="Fechar detalhe" onClick={close} />} onClose={close} />
        </aside>
      )}
    </div>
  )
}
