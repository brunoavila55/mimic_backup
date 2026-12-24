import { useQuery } from '@tanstack/react-query'
import { ArrowUpToLine, MapPin, Plus, Search, Server, Upload, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { DataTable } from '../components/data-table'
import { DeviceDialog, SiteDialog } from '../components/device-form'
import { devicesQuery } from '../components/device-picker'
import { Button, buttonClass, Coverage, EmptyState, Input, PageHeader, QueryState, Segmented, Select, SeverityIcon, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtAgo, fold, plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'
import { readingLabel, ROLES, roleLabel, vendorLabel } from '../lib/labels'

const NO_SITE = '-' // value of the filter for devices without a site

const COLUMNS = [
  {
    key: 'name',
    label: 'Equipamento',
    cell: (d) => (
      <Link to={`/network/equipamentos/${d.id}`} className="block max-w-[46vw] min-w-0 rounded-control sm:max-w-none">
        <span className="block font-mono font-medium wrap-anywhere text-action hover:underline">{d.name}</span>
        <span className="block text-xs text-ink-2 md:hidden">{[roleLabel[d.role], d.site_name].filter(Boolean).join(' · ')}</span>
      </Link>
    ),
  },
  { key: 'role', label: 'Função', value: (d) => ROLES.indexOf(d.role), cell: (d) => roleLabel[d.role], hide: 'max-md:hidden' },
  { key: 'site_name', label: 'Local', cell: (d) => d.site_name ?? <span className="text-ink-3">Sem local</span>, hide: 'max-md:hidden' },
  { key: 'vendor', label: 'Marca e modelo', value: (d) => d.vendor + d.model, cell: (d) => (d.vendor ? <span>{vendorLabel(d.vendor)} <span className="text-ink-2">{d.model}</span></span> : <span className="text-ink-3">Não informada</span>), hide: 'max-xl:hidden' },
  {
    key: 'open_findings',
    label: 'Achados',
    value: (d) => ({ critica: 5e6, alta: 4e6, media: 3e6, baixa: 2e6, info: 1e6 })[d.worst_severity] + d.open_findings || 0,
    cell: (d) => (d.open_findings ? <Link to={`/network/achados?equipamento=${d.id}`} className="inline-flex items-center gap-1.5 font-medium hover:underline"><SeverityIcon severity={d.worst_severity} size={16} /><span className="tnum">{d.open_findings}</span></Link> : <span className="text-ink-3">0</span>),
  },
  { key: 'coverage', label: 'Leitura', value: (d) => ['sem_backup', 'aguardando_liberacao', 'pendente', 'lendo', 'parcial', 'lido'].indexOf(d.reading) * 1000 + d.coverage, cell: (d) => <Coverage value={d.coverage} reading={d.reading} /> },
  { key: 'backup', label: 'Backup', value: (d) => d.last_backup_at, cell: (d) => <span className="whitespace-nowrap text-ink-2">{fmtAgo(d.last_backup_at)}</span>, hide: 'max-lg:hidden' },
]

function Queue() {
  const q = useQuery({ queryKey: ['queue'], queryFn: () => api('/queue'), refetchInterval: 15_000 })
  const { run, busy } = useAction()
  return (
    <QueryState query={q}>
      {(d) => {
        const items = d.items.filter((i) => i.status !== 'lido')
        if (!items.length) {
          return <EmptyState icon={Server} title={d.counts.lido ? 'Tudo lido' : 'A fila está vazia'}>{d.counts.lido ? 'Novas versões entram aqui quando você envia.' : 'Os arquivos entram na fila depois de liberados.'}</EmptyState>
        }
        return (
          <div className="min-h-0 flex-1 overflow-y-auto bg-surface">
            <ol>
              {items.map((i, n) => (
                <li key={i.id} className="flex items-center gap-3 border-b border-line px-4 py-2.5 text-sm lg:px-6">
                  <span className="tnum w-7 text-right text-ink-3">{n + 1}</span>
                  <span className="min-w-0 flex-1">
                    <Link to={`/network/equipamentos/${i.device.id}`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{i.device.name}</Link>
                    <span className="block text-xs text-ink-2">{i.boosted ? 'Passado para a frente' : (i.path_name ?? roleLabel[i.device.role])}</span>
                  </span>
                  <Coverage value={i.coverage} reading={i.status} />
                  {n > 0 && i.status !== 'lendo' && (
                    <Button size="sm" look="quiet" icon={ArrowUpToLine} disabled={busy} aria-label={`Ler ${i.device.name} primeiro`} onClick={() => run(() => api(`/queue/${i.id}/boost`, { method: 'POST' }), { refresh: ['queue'], success: `${i.device.name} vai ser o próximo.` })}>
                      <span className="max-sm:hidden">Ler primeiro</span>
                    </Button>
                  )}
                </li>
              ))}
            </ol>
          </div>
        )
      }}
    </QueryState>
  )
}

export default function DevicesPage() {
  const { user } = useSession()
  useTitle('Equipamentos')
  const f = useFilters()
  const [creating, setCreating] = useState(false)
  const [marked, setMarked] = useState(() => new Set())
  const [placing, setPlacing] = useState(false)
  const q = useQuery(devicesQuery)
  const reading = f.get('leitura')
  const queueView = reading === 'fila'
  const text = f.get('q')
  const role = f.get('funcao')
  const site = f.get('local')
  const all = q.data?.items
  const rows = useMemo(() => {
    const words = fold(text).split(/\s+/).filter(Boolean)
    return (all ?? []).filter(
      (d) =>
        (!role || d.role === role) && (!site || (site === NO_SITE ? !d.site_id : d.site_name === site)) && (!reading || queueView || d.reading === reading) &&
        words.every((w) => fold([d.name, d.hostname, d.model, d.serial, vendorLabel(d.vendor), d.site_name].join(' ')).includes(w)),
    )
  }, [all, text, role, site, reading, queueView])
  const sites = useMemo(() => [...new Set((all ?? []).map((d) => d.site_name).filter(Boolean))].sort(), [all])
  const filtered = text || role || site || (reading && !queueView)
  const sort = f.get('ordem') || 'name'
  // Only what is on the list counts: a filter must not hide something about to change.
  const chosen = useMemo(() => rows.filter((d) => marked.has(d.id)), [rows, marked])
  const columns = useMemo(() => {
    const toggle = (id) =>
      setMarked((s) => {
        const n = new Set(s)
        if (!n.delete(id)) n.add(id)
        return n
      })
    const every = rows.length > 0 && chosen.length === rows.length
    const box = 'size-4 cursor-pointer accent-(--action)'
    return [
      {
        key: 'mark', width: 44, value: () => 0,
        head: <label className="grid size-9 cursor-pointer place-items-center"><input type="checkbox" className={box} aria-label="Marcar todos da lista" checked={every} ref={(el) => el && (el.indeterminate = chosen.length > 0 && !every)} onChange={() => setMarked(every ? new Set() : new Set(rows.map((d) => d.id)))} /></label>,
        cell: (d) => <label className="-ml-2 grid size-9 cursor-pointer place-items-center"><input type="checkbox" className={box} aria-label={`Marcar ${d.name}`} checked={marked.has(d.id)} onChange={() => toggle(d.id)} /></label>,
      },
      ...COLUMNS,
    ]
  }, [rows, chosen, marked])
  return (
    <div className="flex h-full flex-col">
      <PageHeader title="Equipamentos">
        <Segmented label="Mostrar" value={queueView ? 'fila' : ''} onChange={(v) => f.set({ leitura: v })} options={[{ value: '', label: 'Todos' }, { value: 'fila', label: 'Fila de leitura' }]} />
        {user.can_write && <a href="/nodes/new" className={buttonClass()}><Plus size={16} aria-hidden /><span>Com SSH</span></a>}
        {user.can_write && <Button icon={Plus} onClick={() => setCreating(true)}><span>Manual</span></Button>}
      </PageHeader>
      {queueView ? (
        <Queue />
      ) : (
        <>
          <div className="flex flex-wrap gap-2 border-b border-line px-4 pb-3 lg:px-6">
            <div className="relative min-w-0 flex-[2] basis-56">
              <Search size={16} className="absolute top-1/2 left-3 -translate-y-1/2 text-ink-3" aria-hidden />
              <Input type="search" aria-label="Buscar equipamento" placeholder="Nome, modelo, série ou marca" className="pl-9" value={text} onChange={(e) => f.set({ q: e.target.value })} />
            </div>
            <div className="flex flex-[2] basis-80 gap-2">
              <Select aria-label="Função" value={role} onChange={(e) => f.set({ funcao: e.target.value })}>
                <option value="">Função</option>
                {ROLES.map((r) => <option key={r} value={r}>{roleLabel[r]}</option>)}
              </Select>
              <Select aria-label="Local" value={site} onChange={(e) => f.set({ local: e.target.value })}>
                <option value="">Local</option>
                <option value={NO_SITE}>Sem local</option>
                {sites.map((s) => <option key={s}>{s}</option>)}
              </Select>
              <Select aria-label="Leitura" value={reading} onChange={(e) => f.set({ leitura: e.target.value })}>
                <option value="">Leitura</option>
                {Object.entries(readingLabel).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </Select>
            </div>
            {filtered && <Button look="quiet" icon={X} onClick={() => f.set({ q: '', funcao: '', local: '', leitura: '' })}>Limpar</Button>}
          </div>
          <QueryState query={q}>
            {(d) =>
              d.items.length === 0 ? (
                <EmptyState icon={Server} title="Nenhum equipamento ainda" action={<Link to="/network/enviar" className={buttonClass('primary')}><Upload size={16} aria-hidden />Enviar backups</Link>}>
                  Envie os .txt e os equipamentos aparecem sozinhos.
                </EmptyState>
              ) : rows.length === 0 ? (
                <EmptyState icon={Search} title="Nenhum equipamento com esses filtros" />
              ) : (
                <>
                  <DataTable label="Equipamentos" columns={columns} rows={rows} sort={sort} onSort={(v) => f.set({ ordem: v })} rowHeight={48} />
                  {(chosen.length > 0 || site === NO_SITE) && (
                    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-line bg-surface-2 px-4 py-2 text-sm lg:px-6">
                      <span className="font-medium">{chosen.length ? plural(chosen.length, 'marcado', 'marcados') : 'Marque os equipamentos que ficam no mesmo lugar.'}</span>
                      <Button size="sm" look="primary" icon={MapPin} disabled={!chosen.length} onClick={() => setPlacing(true)}>Definir local</Button>
                      {chosen.length > 0 && <Button size="sm" look="quiet" onClick={() => setMarked(new Set())}>Desmarcar</Button>}
                    </div>
                  )}
                  <p role="status" className="border-t border-line bg-surface px-4 py-2 text-xs text-ink-2 lg:px-6">{filtered ? `${rows.length} de ` : ''}{plural(d.items.length, 'equipamento', 'equipamentos')}</p>
                </>
              )
            }
          </QueryState>
        </>
      )}
      {placing && <SiteDialog ids={chosen.map((d) => d.id)} onClose={() => setPlacing(false)} onSaved={() => setMarked(new Set())} />}
      {creating && <DeviceDialog onClose={() => setCreating(false)} />}
    </div>
  )
}
