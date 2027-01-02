import { useQuery } from '@tanstack/react-query'
import { Download, MapPin, Play, Plus, Search, Server, SlidersHorizontal } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { action } from '../../api/client'
import { DataTable } from '../components/data-table'
import { SiteDialog } from '../components/device-form'
import { devicesQuery } from '../components/device-picker'
import { Button, buttonClass, checkboxClass, CollectionBadge, Delta, EmptyState, Input, PageTitle, QueryState, Select, Tabs, useAction } from '../components/ui'
import { downloadLatest } from '../lib/files'
import { fmtAgo, fold, plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'
import { collectionLabel, readingLabel, ROLES, roleLabel, vendorLabel } from '../lib/labels'

const DAY = 86_400_000
const NO_SITE = '-' // value of the filter for devices without a site
const collection = (d) => d.collection?.status ?? 'manual'
const PROBLEMS = ['falhou', 'atrasado', 'sem_backup']
const VIEWS = {
  '': { label: 'Todos', test: () => true },
  falha: { label: 'Com falha', test: (d) => PROBLEMS.includes(collection(d)) },
  mudou: { label: 'Mudaram em 24 horas', test: (d, now) => d.collection?.changed_at && now - new Date(d.collection.changed_at) < DAY },
}
const brand = (d) => [d.vendor && vendorLabel(d.vendor), d.model].filter(Boolean).join(' ')

const COLUMNS = [
  {
    key: 'name',
    label: 'Equipamento',
    cell: (d) => (
      <Link to={`/network/equipamentos/${d.id}`} className="block min-w-0 rounded-control">
        <span className="block font-mono wrap-anywhere text-action hover:underline">{d.name}</span>
        <span className="block font-mono text-xs text-ink-3">{d.collection?.ip}</span>
        <span className="block text-xs text-ink-2 md:hidden">{[d.site_name, brand(d)].filter(Boolean).join(' · ')}</span>
      </Link>
    ),
  },
  { key: 'site_name', label: 'Local', cell: (d) => d.site_name ?? <span className="text-ink-3">Sem local</span>, hide: 'max-md:hidden' },
  { key: 'vendor', label: 'Marca e modelo', value: brand, cell: (d) => brand(d) || <span className="text-ink-3">Não informada</span>, hide: 'max-lg:hidden' },
  {
    key: 'backup',
    label: 'Último backup',
    value: (d) => d.last_backup_at,
    cell: (d) => <><CollectionBadge status={collection(d)} /><span className="block text-xs whitespace-nowrap text-ink-3">{d.last_backup_at ? fmtAgo(d.last_backup_at) : 'nunca'}</span></>,
  },
  {
    key: 'mudanca',
    label: 'Última mudança',
    value: (d) => d.collection?.changed_at,
    cell: (d) => (d.collection?.changed_at ? <><Delta add={d.collection.additions} del={d.collection.deletions} /><span className="block text-xs whitespace-nowrap text-ink-3">{fmtAgo(d.collection.changed_at)}</span></> : <span className="text-ink-3">sem mudança</span>),
    hide: 'max-md:hidden',
  },
]

function Bulk({ chosen, onClear, onPlace }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const collected = chosen.filter((d) => d.collection)
  const withBackup = chosen.filter((d) => d.collection && d.last_backup_at)
  // One at a time: the first refusal stops the rest and says which device it was.
  const each = (list, work, success) => run(async () => {
    for (const d of list) {
      try {
        await work(d)
      } catch (e) {
        throw new Error(`${d.name}: ${e.message}`, { cause: e })
      }
    }
    return true
  }, { refresh: ['devices', 'dashboard'], success })
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-panel bg-surface-2 py-2 pr-2 pl-4 text-sm">
      <strong className="mr-2 font-semibold">{chosen.length ? plural(chosen.length, 'marcado', 'marcados') : 'Marque os equipamentos que ficam no mesmo lugar'}</strong>
      {user.can_run && collected.length > 0 && <Button icon={Play} disabled={busy} onClick={() => each(collected, (d) => action(`/nodes/${d.collection.node_id}/trigger`), `Backup pedido para ${plural(collected.length, 'equipamento', 'equipamentos')}.`)}>Fazer backup</Button>}
      {withBackup.length > 0 && <Button icon={Download} disabled={busy} onClick={() => each(withBackup, (d) => downloadLatest(d.name, d.collection.node_id, user), `${plural(withBackup.length, 'arquivo baixado', 'arquivos baixados')}${user.can_see_secrets ? ', com as senhas' : ', sem as senhas'}.`)}>Baixar último backup</Button>}
      {user.can_write && <Button icon={MapPin} disabled={busy || !chosen.length} onClick={onPlace}>Definir local</Button>}
      {chosen.length > 0 && <Button look="quiet" onClick={onClear}>Desmarcar</Button>}
    </div>
  )
}

export default function DevicesPage() {
  const { user } = useSession()
  useTitle('Equipamentos')
  const f = useFilters()
  const [marked, setMarked] = useState(() => new Set())
  const [placing, setPlacing] = useState(false)
  const q = useQuery({ ...devicesQuery, refetchInterval: 60_000 })
  const view = VIEWS[f.get('ver')] ? f.get('ver') : ''
  const [text, site, vendor, role, wanted, reading] = ['q', 'local', 'marca', 'funcao', 'coleta', 'leitura'].map(f.get)
  const [more, setMore] = useState(Boolean(role || wanted || reading))
  const all = q.data?.items
  const now = q.dataUpdatedAt
  const rows = useMemo(() => {
    const words = fold(text).split(/\s+/).filter(Boolean)
    return (all ?? []).filter(
      (d) =>
        VIEWS[view].test(d, now) && (!role || d.role === role) && (!site || (site === NO_SITE ? !d.site_id : d.site_name === site)) && (!vendor || d.vendor === vendor) && (!reading || d.reading === reading) && (!wanted || collection(d) === wanted) &&
        words.every((w) => fold([d.name, d.hostname, d.model, d.serial, vendorLabel(d.vendor), d.site_name, d.collection?.ip, d.collection?.tags].join(' ')).includes(w)),
    )
  }, [all, now, text, view, role, site, vendor, reading, wanted])
  const sites = [...new Set((all ?? []).map((d) => d.site_name).filter(Boolean))].sort((a, b) => a.localeCompare(b, 'pt-BR'))
  const vendors = [...new Set((all ?? []).map((d) => d.vendor).filter(Boolean))].sort()
  const filtered = Boolean(text || site || vendor || role || wanted || reading)
  // Only what is on the list counts, so a filter never hides a marked device that would also change.
  const chosen = useMemo(() => rows.filter((d) => marked.has(d.id)), [rows, marked])
  const columns = useMemo(() => {
    const every = rows.length > 0 && chosen.length === rows.length
    const toggle = (id) => setMarked((m) => {
      const next = new Set(m)
      if (!next.delete(id)) next.add(id)
      return next
    })
    return [
      {
        key: 'marcar',
        width: 48,
        value: (d) => marked.has(d.id),
        head: <label className="grid size-10 cursor-pointer place-items-center"><input type="checkbox" className={checkboxClass} aria-label="Marcar todos da lista" checked={every} ref={(el) => el && (el.indeterminate = chosen.length > 0 && !every)} onChange={() => setMarked(every ? new Set() : new Set(rows.map((d) => d.id)))} /></label>,
        cell: (d) => <label className="-ml-3 grid size-10 cursor-pointer place-items-center"><input type="checkbox" className={checkboxClass} aria-label={`Marcar ${d.name}`} checked={marked.has(d.id)} onChange={() => toggle(d.id)} /></label>,
      },
      ...COLUMNS,
    ]
  }, [rows, chosen, marked])
  const clear = () => f.set({ q: '', local: '', marca: '', funcao: '', coleta: '', leitura: '' })
  const filter = (key, label, options, value) => (
    <Select aria-label={label} className="min-w-0 flex-[1_1_9rem]" value={value} onChange={(e) => f.set({ [key]: e.target.value })}>
      {options.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
    </Select>
  )
  return (
    <div className="flex min-h-full max-w-[80rem] flex-col gap-4 px-4 pt-6 pb-4 md:h-full lg:px-8">
      <PageTitle title="Equipamentos">
        {user.can_write && <a href="/nodes/export" download className={buttonClass()} title="Baixa os equipamentos com SSH, sem as senhas"><Download size={16} aria-hidden />Exportar lista</a>}
        {user.can_write && <Link to="/network/equipamentos/novo" className={buttonClass('primary')}><Plus size={16} aria-hidden />Novo equipamento</Link>}
      </PageTitle>
      <QueryState query={q}>
        {(d) =>
          d.items.length === 0 ? (
            <EmptyState icon={Server} title="Nenhum equipamento ainda" action={user.can_write && <Link to="/network/equipamentos/novo" className={buttonClass('primary')}><Plus size={16} aria-hidden />Novo equipamento</Link>}>
              O Mimic coleta por SSH ou recebe os arquivos que você enviar.
            </EmptyState>
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <Tabs label="Mostrar" items={Object.entries(VIEWS).map(([k, v]) => ({ label: v.label, count: d.items.filter((x) => v.test(x, now)).length, on: view === k, onClick: () => f.set({ ver: k }) }))} />
                <div className="flex min-w-0 flex-[0_1_40rem] flex-wrap gap-2 max-md:flex-[1_1_100%]">
                  <Input type="search" aria-label="Filtrar a lista" placeholder="Filtrar por nome ou IP" className="min-w-0 flex-[2_1_12rem]" value={text} onChange={(e) => f.set({ q: e.target.value })} />
                  {filter('local', 'Local', [['', 'Todos os locais'], [NO_SITE, 'Sem local'], ...sites.map((s) => [s, s])], site)}
                  {filter('marca', 'Marca', [['', 'Todas as marcas'], ...vendors.map((v) => [v, vendorLabel(v)])], vendor)}
                  <Button icon={SlidersHorizontal} aria-expanded={more} aria-label="Mais filtros" title="Mais filtros" className="px-3" onClick={() => setMore(!more)} />
                </div>
              </div>
              {more && (
                <div className="flex flex-wrap gap-2">
                  {filter('funcao', 'Função', [['', 'Todas as funções'], ...ROLES.map((r) => [r, roleLabel[r]])], role)}
                  {filter('coleta', 'Backup', [['', 'Qualquer situação de backup'], ...Object.entries(collectionLabel)], wanted)}
                  {filter('leitura', 'Leitura pela IA', [['', 'Qualquer leitura pela IA'], ...Object.entries(readingLabel)], reading)}
                </div>
              )}
              {(chosen.length > 0 || (site === NO_SITE && user.can_write)) && <Bulk chosen={chosen} onClear={() => setMarked(new Set())} onPlace={() => setPlacing(true)} />}
              {rows.length === 0 ? <EmptyState icon={Search} title={filtered ? 'Nenhum equipamento com esses filtros' : 'Nenhum equipamento aqui'} action={filtered && <Button onClick={clear}>Limpar filtros</Button>}>{!filtered && (view === 'falha' ? 'Todos os backups estão em dia.' : 'Nada mudou nas últimas 24 horas.')}</EmptyState> : (
                <DataTable label="Equipamentos" columns={columns} rows={rows} sort={f.get('ordem') || 'name'} onSort={(v) => f.set({ ordem: v })} rowHeight={64} marked={(x) => marked.has(x.id)} />
              )}
              <p role="status" className="flex flex-wrap items-center gap-x-4 text-sm text-ink-3">Mostrando {rows.length} de {d.items.length}{filtered && rows.length > 0 && <button type="button" className="text-action hover:underline" onClick={clear}>Limpar filtros</button>}</p>
            </>
          )
        }
      </QueryState>
      {placing && <SiteDialog ids={chosen.map((d) => d.id)} onClose={() => setPlacing(false)} onSaved={() => setMarked(new Set())} />}
    </div>
  )
}
