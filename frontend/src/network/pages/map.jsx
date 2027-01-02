import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, ChevronRight, List, Network, Pencil, Plus, Route, Sparkles, Trash2, Undo2, X } from 'lucide-react'
import { Fragment, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { DataTable } from '../components/data-table'
import { DeviceDialog } from '../components/device-form'
import { DevicePicker } from '../components/device-picker'
import { LinkDialog, linkRefresh } from '../components/link-form'
import { MapCanvas } from '../components/map-canvas'
import { QuickLink } from '../components/quick-link'
import { Button, buttonClass, Coverage, cx, Dialog, EmptyState, Field, IconButton, Input, Notice, PageHeader, QueryState, Section, Segmented, SeverityIcon, useAction, useToast } from '../components/ui'
import { api } from '../lib/api'
import { fmtCapacity, fold, plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { linkKindLabel, linkRoleLabel, roleLabel } from '../lib/labels'
import { useSession } from '../lib/session'

const pathRefresh = ['map', 'paths', 'overview', 'queue', 'device', 'devices', 'links']

/* ---------- list mode ---------- */

const side = (get) => {
  const Side = (l) => {
    const [d, i] = get(l)
    return (
      <span>
        <Link to={`/network/equipamentos/${d.id}`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{d.name}</Link>
        {i && <span className="block font-mono text-xs wrap-anywhere text-ink-2">{i}</span>}
      </span>
    )
  }
  return Side
}

function ListMode({ data }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [editing, setEditing] = useState(null)
  const [sort, setSort] = useState('a')
  const [q, setQ] = useState('')
  const suggestions = data.links.filter((l) => l.status === 'sugerida')
  const words = fold(q).split(/\s+/).filter(Boolean)
  const links = data.links.filter((l) => l.status === 'confirmada' && words.every((w) => fold([l.device_a.name, l.interface_a, l.device_b.name, l.interface_b, l.note].join(' ')).includes(w)))
  const unlinked = data.devices.filter((d) => data.unlinked_ids.includes(d.id))
  const decide = (l, what) => run(() => api(`/links/${l.id}/${what}`, { method: 'POST' }), { refresh: linkRefresh, success: what === 'confirm' ? 'Ligação confirmada.' : 'Certo, não vou sugerir de novo.' })
  const suggest = async () => {
    const r = await run(() => api('/links/suggest', { method: 'POST' }), { refresh: linkRefresh })
    if (r) toast(r.created ? plural(r.created, 'sugestão nova.', 'sugestões novas.') : 'Nenhuma sugestão nova nos backups.')
  }
  const toast = useToast()
  const editable = user.can_write
  const columns = [
    { key: 'a', label: 'Equipamento', value: (l) => l.device_a.name, cell: side((l) => [l.device_a, l.interface_a]) },
    { key: 'b', label: 'Ligado em', value: (l) => l.device_b.name, cell: side((l) => [l.device_b, l.interface_b]) },
    { key: 'kind', label: 'Tipo', value: (l) => linkKindLabel[l.kind], cell: (l) => (l.kind === 'outro' ? <span className="text-ink-3">Não informado</span> : linkKindLabel[l.kind]), hide: 'max-lg:hidden' },
    { key: 'role', label: 'Papel', value: (l) => linkRoleLabel[l.role], cell: (l) => linkRoleLabel[l.role], hide: 'max-lg:hidden' },
    { key: 'cap', label: 'Capacidade', value: (l) => l.capacity_mbps, cell: (l) => fmtCapacity(l.capacity_mbps), hide: 'max-md:hidden' },
    editable && { key: 'edit', label: '', value: () => 0, width: 80, cell: (l) => <Button size="sm" look="quiet" aria-label={`Editar ligação entre ${l.device_a.name} e ${l.device_b.name}`} onClick={() => setEditing(l)}>Editar</Button> },
  ].filter(Boolean)
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 px-4 pb-8 lg:px-8 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <div className="space-y-4">
        {editable && <Section title="Nova ligação"><QuickLink /></Section>}
        <Section title={`Ligações (${data.links.filter((l) => l.status === 'confirmada').length})`} flush action={<div className="w-44 sm:w-60"><Input type="search" aria-label="Buscar ligação" placeholder="Buscar" className="h-8" value={q} onChange={(e) => setQ(e.target.value)} /></div>}>
          {links.length === 0 ? (
            <p className="px-4 py-5 text-sm text-ink-2">{q ? 'Nenhuma ligação com esse texto.' : editable ? 'Nenhuma ligação cadastrada. Comece pela linha acima: escolha os dois equipamentos e aperte Enter.' : 'Nenhuma ligação cadastrada.'}</p>
          ) : (
            <div className="flex max-h-[70dvh] flex-col overflow-hidden rounded-b-panel"><DataTable label="Ligações" columns={columns} rows={links} sort={sort} onSort={setSort} rowHeight={52} /></div>
          )}
        </Section>
      </div>
      <div className="space-y-4">
        <Section title={`Sugestões (${suggestions.length})`} flush action={editable && <Button size="sm" icon={Sparkles} busy={busy} onClick={suggest}>Procurar</Button>}>
          {suggestions.length === 0 ? (
            <p className="px-4 py-4 text-sm text-ink-2">O app compara IPs, peers BGP e descrições do inventário para sugerir ligações.</p>
          ) : (
            <ul>
              {suggestions.map((l) => (
                <li key={l.id} className="border-b border-line px-4 py-3 last:border-0">
                  <p className="font-mono text-sm font-medium wrap-anywhere">{l.device_a.name} e {l.device_b.name}</p>
                  {(l.interface_a || l.interface_b) && <p className="font-mono text-xs wrap-anywhere text-ink-2">{l.interface_a || '?'} → {l.interface_b || '?'}</p>}
                  <p className="mt-1 text-sm text-ink-2">{l.reason}</p>
                  {editable && <div className="mt-2 flex gap-2">
                    <Button size="sm" look="primary" disabled={busy} onClick={() => decide(l, 'confirm')}>Confirmar</Button>
                    <Button size="sm" disabled={busy} onClick={() => decide(l, 'reject')}>Não é isso</Button>
                  </div>}
                </li>
              ))}
            </ul>
          )}
        </Section>
        {unlinked.length > 0 && (
          <Section title={`Sem nenhuma ligação (${unlinked.length})`}>
            <ul className="flex max-h-64 flex-wrap gap-x-4 gap-y-1.5 overflow-y-auto text-sm">
              {unlinked.map((d) => <li key={d.id}><Link to={`/network/equipamentos/${d.id}`} className="font-mono text-action hover:underline">{d.name}</Link></li>)}
            </ul>
          </Section>
        )}
      </div>
      {editing && <LinkDialog link={editing} onClose={() => setEditing(null)} />}
    </div>
  )
}

/* ---------- paths ---------- */

function PathEditor({ data, draft, setDraft, onClose }) {
  const { run, busy } = useAction()
  const [create, setCreate] = useState(true)
  const names = new Map(data.devices.map((d) => [d.id, d.name]))
  const linked = new Set(data.links.filter((l) => l.status === 'confirmada').flatMap((l) => [`${l.device_a.id}-${l.device_b.id}`, `${l.device_b.id}-${l.device_a.id}`]))
  const missing = draft.ids.flatMap((id, i) => (i && !linked.has(`${draft.ids[i - 1]}-${id}`) ? [`${names.get(draft.ids[i - 1])} e ${names.get(id)}`] : []))
  const save = async (e) => {
    e.preventDefault()
    const body = { name: draft.name.trim(), kind: draft.kind, device_ids: draft.ids, create_missing_links: create && missing.length > 0 }
    if (await run(() => api(draft.id ? `/paths/${draft.id}` : '/paths', { method: draft.id ? 'PATCH' : 'POST', body }), { refresh: pathRefresh, success: 'Caminho salvo.' })) onClose()
  }
  return (
    <form onSubmit={save} aria-label="Caminho" className="space-y-3 p-4">
      <h2 className="text-base font-semibold">{draft.id ? 'Editar caminho' : 'Novo caminho'}</h2>
      <p className="text-sm text-ink-2">Clique nos equipamentos do mapa na ordem do tráfego, ou busque pelo nome.</p>
      <Field label="Nome">{(p) => <Input {...p} placeholder="Ex.: Saída principal" value={draft.name} maxLength={80} onChange={(e) => setDraft({ ...draft, name: e.target.value })} required />}</Field>
      <Segmented label="Tipo" value={draft.kind} onChange={(kind) => setDraft({ ...draft, kind })} options={[{ value: 'principal', label: 'Principal' }, { value: 'reserva', label: 'Reserva' }]} />
      {draft.ids.length > 0 && (
        <ol className="space-y-1">
          {draft.ids.map((id, i) => (
            <li key={i} className="flex items-center gap-2 text-sm">
              <span className="tnum grid size-5 shrink-0 place-items-center rounded-full bg-action text-xs font-semibold text-on-action">{i + 1}</span>
              <span className="min-w-0 flex-1 truncate font-mono">{names.get(id)}</span>
              <IconButton icon={X} size={15} className="size-7" label={`Tirar ${names.get(id)}`} onClick={() => setDraft({ ...draft, ids: draft.ids.filter((_, n) => n !== i) })} />
            </li>
          ))}
        </ol>
      )}
      <DevicePicker key={draft.ids.length} aria-label="Adicionar equipamento ao caminho" placeholder="Adicionar equipamento" value={null} exclude={draft.ids.at(-1)} onChange={(id) => id && setDraft({ ...draft, ids: [...draft.ids, id] })} />
      {missing.length > 0 && (
        <div className="flex items-start gap-2 rounded-control bg-warn-bg px-3 py-2.5 text-sm">
          <input id="create-missing" type="checkbox" className="mt-1 accent-(--action)" aria-describedby="create-missing-list" checked={create} onChange={(e) => setCreate(e.target.checked)} />
          <div>
            <label htmlFor="create-missing" className="font-medium">{missing.length === 1 ? 'Criar a ligação que falta' : `Criar as ${missing.length} ligações que faltam`}</label>
            <p id="create-missing-list">{missing.join('; ')}</p>
          </div>
        </div>
      )}
      <div className="flex flex-wrap gap-2 pt-1">
        <Button type="submit" look="primary" busy={busy} disabled={draft.ids.length < 2 || !draft.name.trim()}>Salvar caminho</Button>
        <Button icon={Undo2} disabled={!draft.ids.length} onClick={() => setDraft({ ...draft, ids: draft.ids.slice(0, -1) })}>Voltar um</Button>
        <Button look="quiet" onClick={onClose}>Cancelar</Button>
      </div>
    </form>
  )
}

function PathList({ data, selected, onSelect, onEdit, onNew }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [removing, setRemoving] = useState(null)
  const move = (p, dir) => {
    const same = data.paths.filter((x) => x.kind === p.kind)
    const i = same.indexOf(p)
    ;[same[i], same[i + dir]] = [same[i + dir], same[i]]
    const ids = [...(p.kind === 'principal' ? same : data.paths.filter((x) => x.kind === 'principal')), ...(p.kind === 'reserva' ? same : data.paths.filter((x) => x.kind === 'reserva'))].map((x) => x.id)
    run(() => api('/paths/order', { method: 'POST', body: { ids } }), { refresh: pathRefresh })
  }
  const remove = async () => {
    if (await run(() => api(`/paths/${removing.id}`, { method: 'DELETE' }), { refresh: pathRefresh, success: 'Caminho apagado.' })) {
      setRemoving(null)
      onSelect(null)
    }
  }
  return (
    <div>
      <div className="flex items-center justify-between gap-2 px-4 pt-3 pb-1">
        <h2 className="text-base font-semibold">Caminhos</h2>
        {user.can_write && <Button size="sm" look={data.paths.length ? 'secondary' : 'primary'} icon={Plus} onClick={onNew}>Novo caminho</Button>}
      </div>
      {data.paths.length === 0 && <p className="px-4 py-2 text-sm text-ink-2">{user.can_write ? 'Desenhe por onde passa o tráfego mais importante. A IA começa a leitura por ele.' : 'Nenhum caminho cadastrado.'}</p>}
      {['principal', 'reserva'].map((kind) => {
        const list = data.paths.filter((p) => p.kind === kind)
        if (!list.length) return null
        return (
          <div key={kind} className="mt-2">
            <h3 className="flex items-center gap-2 px-4 pb-1 text-xs font-medium text-ink-2">
              <span aria-hidden className={cx('w-6 border-ink-2', kind === 'principal' ? 'border-t-[3px]' : 'border-t-2 border-dashed')} />
              {kind === 'principal' ? 'Principais, por importância' : 'Reserva'}
            </h3>
            <ol>
              {list.map((p, i) => {
                const on = selected === p.id
                return (
                  <li key={p.id} className={on ? 'bg-selected' : undefined}>
                    <button type="button" aria-pressed={on} onClick={() => onSelect(on ? null : p.id)} className="w-full px-4 py-2 text-left -outline-offset-2 hover:bg-surface-3">
                      <span className="block text-sm font-medium">{p.name}</span>
                      <span className="block font-mono text-xs text-ink-2">{p.hops.map((h, i) => <Fragment key={i}>{i > 0 && ' → '}<span className="inline-block max-w-full wrap-anywhere">{h.device.name}</span></Fragment>)}</span>
                      {p.hops.some((h) => h.missing_link) && <span className="block text-xs text-warn">Falta informar ligação entre passos</span>}
                    </button>
                    {on && user.can_write && (
                      <div className="flex gap-1 px-3 pb-2">
                        <Button size="sm" look="quiet" icon={Pencil} onClick={() => onEdit(p)}>Editar</Button>
                        <Button size="sm" look="quiet" icon={Trash2} onClick={() => setRemoving(p)}>Apagar</Button>
                        <IconButton icon={ArrowUp} size={16} className="ml-auto size-8" label="Mais importante" disabled={busy || i === 0} onClick={() => move(p, -1)} />
                        <IconButton icon={ArrowDown} size={16} className="size-8" label="Menos importante" disabled={busy || i === list.length - 1} onClick={() => move(p, 1)} />
                      </div>
                    )}
                  </li>
                )
              })}
            </ol>
          </div>
        )
      })}
      {removing && (
        <Dialog title={`Apagar “${removing.name}”?`} onClose={() => setRemoving(null)} footer={<><Button onClick={() => setRemoving(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar caminho</Button></>}>
          <p>Os equipamentos e as ligações continuam. Só a ordem de importância deixa de contar.</p>
        </Dialog>
      )}
    </div>
  )
}

function DeviceSummary({ device: d, links, placed, onAuto, onClose }) {
  const mine = links.filter((l) => l.status === 'confirmada' && (l.device_a.id === d.id || l.device_b.id === d.id))
  return (
    <div className="border-b border-line p-4">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h2 className="font-mono text-base font-medium wrap-anywhere">{d.name}</h2>
          <p className="text-sm text-ink-2">{[roleLabel[d.role], d.site_name].filter(Boolean).join(' · ')}</p>
        </div>
        <IconButton icon={X} size={16} className="size-7" label="Fechar" onClick={onClose} />
      </div>
      <p className="mt-2"><Coverage value={d.coverage} reading={d.reading} /></p>
      {d.open_findings > 0 && <Link to={`/network/ia/achados?equipamento=${d.id}`} className="mt-2 inline-flex items-center gap-1.5 text-sm font-medium text-action hover:underline"><SeverityIcon severity={d.worst_severity} size={16} />{plural(d.open_findings, 'achado', 'achados')}</Link>}
      <p className="mt-2 text-sm text-ink-2">{mine.length ? <>Ligado em <span className="font-mono text-ink">{mine.slice(0, 6).map((l) => (l.device_a.id === d.id ? l.device_b.name : l.device_a.name)).join(', ')}</span>{mine.length > 6 && ` e mais ${mine.length - 6}`}</> : 'Nenhuma ligação informada.'}</p>
      <div className="mt-3 flex flex-wrap gap-2">
        <Link to={`/network/equipamentos/${d.id}`} className={buttonClass('secondary', 'sm')}>Abrir equipamento <ChevronRight size={15} aria-hidden /></Link>
        {placed && <Button size="sm" look="quiet" icon={Undo2} onClick={onAuto}>Voltar à posição automática</Button>}
      </div>
    </div>
  )
}

/** Saves where each device was dropped. The map changes at once and the server is told after a short pause. */
function usePositions() {
  const { run } = useAction()
  const client = useQueryClient()
  const pending = useRef(new Map()) // device id → {timer, save}
  useEffect(() => {
    const waiting = pending.current
    return () => waiting.forEach((p) => (clearTimeout(p.timer), p.save())) // leaving the page must not lose a move
  }, [])
  const patch = (change) => {
    client.cancelQueries({ queryKey: ['map'] }) // an older answer must not undo the move
    client.setQueryData(['map'], (m) => m && { ...m, positions: change(m.positions ?? []) })
  }
  const send = async (path, options) => {
    if (!(await run(() => api(path, options)))) client.invalidateQueries({ queryKey: ['map'] })
  }
  const drop = (id) => {
    clearTimeout(pending.current.get(id)?.timer)
    pending.current.delete(id)
  }
  return {
    move(id, at) {
      patch((l) => [...l.filter((p) => p.device_id !== id), { device_id: id, ...at }])
      drop(id)
      const save = () => {
        pending.current.delete(id)
        send(`/map/positions/${id}`, { method: 'PUT', body: at })
      }
      pending.current.set(id, { save, timer: setTimeout(save, 400) })
    },
    clear(id) {
      drop(id)
      patch((l) => l.filter((p) => p.device_id !== id))
      send(`/map/positions/${id}`, { method: 'DELETE' })
    },
    clearAll() {
      for (const id of [...pending.current.keys()]) drop(id)
      patch(() => [])
      send('/map/positions', { method: 'DELETE' })
    },
  }
}

/* ---------- page ---------- */

function MapMode({ data, filters }) {
  const { user } = useSession()
  const { run } = useAction()
  const selectedPath = Number(filters.get('caminho')) || null
  const [selected, setSelected] = useState(null)
  const [draft, setDraft] = useState(user.can_write && filters.get('novo') === 'caminho' ? { name: '', kind: 'principal', ids: [] } : null)
  const [editing, setEditing] = useState(null) // links of the clicked line
  const device = data.devices.find((d) => d.id === selected)
  const positions = usePositions()
  const [resetting, setResetting] = useState(false)
  const placed = data.positions ?? []
  const homeless = data.devices.filter((d) => !d.site_id).length

  const select = (id) => {
    if (!draft) return setSelected(id === selected ? null : id)
    if (draft.ids.at(-1) !== id) setDraft({ ...draft, ids: [...draft.ids, id] })
  }
  const link = (a, b) => {
    const name = (id) => data.devices.find((d) => d.id === id).name
    run(() => api('/links', { method: 'POST', body: { device_a_id: a, device_b_id: b } }), { refresh: linkRefresh, success: `Ligação salva: ${name(a)} e ${name(b)}.` })
  }
  const start = (p) => {
    setSelected(null)
    filters.set({ caminho: null })
    setDraft(p ? { id: p.id, name: p.name, kind: p.kind, ids: p.hops.map((h) => h.device.id) } : { name: '', kind: data.paths.some((x) => x.kind === 'principal') ? 'reserva' : 'principal', ids: [] })
  }
  const stop = () => {
    setDraft(null)
    filters.set({ novo: null })
  }
  return (
    <div className="flex min-h-0 flex-1 border-t border-line max-lg:flex-col">
      <div className="relative min-h-0 min-w-0 flex-1">
        <MapCanvas data={data} selected={selected} selectedPath={draft ? null : selectedPath} picking={draft?.ids} onSelect={select} onMove={positions.move} readOnly={!user.can_write} onReset={user.can_write && placed.length && !draft ? () => setResetting(true) : null} onLink={link} onEdge={setEditing} />
        {user.can_write && !draft && <p className="pointer-events-none absolute top-3 left-3 rounded-control bg-surface/90 px-2.5 py-1 text-xs text-ink-2 max-lg:hidden">Arraste um equipamento para mudar de lugar. Para ligar, puxe o ponto da borda até outro.</p>}
      </div>
      <aside aria-label="Caminhos" className="shrink-0 overflow-y-auto border-line bg-surface pb-4 max-lg:max-h-[45%] max-lg:border-t lg:w-80 lg:border-l">
        {draft ? (
          <PathEditor data={data} draft={draft} setDraft={setDraft} onClose={stop} />
        ) : (
          <>
            {device && <DeviceSummary device={device} links={data.links} placed={user.can_write && placed.some((p) => p.device_id === device.id)} onAuto={() => positions.clear(device.id)} onClose={() => setSelected(null)} />}
            {user.can_write && homeless > 0 && (
              <div className="px-4 pt-4">
                <Notice title={plural(homeless, 'equipamento sem local', 'equipamentos sem local')} action={<Link to="/network/equipamentos?local=-" className={buttonClass('secondary', 'sm')}>Definir locais</Link>}>
                  Diga a cidade ou o POP de cada um. Até lá, quem não está em um caminho nem foi posicionado fica junto na caixa “Sem local”. Clique nela para abrir.
                </Notice>
              </div>
            )}
            <PathList data={data} selected={selectedPath} onSelect={(id) => filters.set({ caminho: id })} onEdit={start} onNew={() => start(null)} />
          </>
        )}
      </aside>
      {resetting && (
        <Dialog
          title="Organizar automaticamente?"
          onClose={() => setResetting(false)}
          footer={<><Button onClick={() => setResetting(false)}>Cancelar</Button><Button look="danger" onClick={() => { positions.clearAll(); setResetting(false) }}>Organizar</Button></>}
        >
          <p>{plural(placed.length, 'equipamento posicionado à mão volta', 'equipamentos posicionados à mão voltam')} à posição automática, para toda a equipe. Isso não pode ser desfeito. Ligações e caminhos continuam.</p>
        </Dialog>
      )}
      {user.can_write && editing?.length === 1 && editing[0].status === 'confirmada' && <LinkDialog link={editing[0]} onClose={() => setEditing(null)} />}
      {editing && !(user.can_write && editing.length === 1 && editing[0].status === 'confirmada') && (
        <Dialog title="Ligações entre os dois" onClose={() => setEditing(null)}>
          <ul className="space-y-2">
            {editing.map((l) => (
              <li key={l.id} className="flex items-center justify-between gap-3 text-sm">
                <span className="font-mono wrap-anywhere">{l.device_a.name} {l.interface_a} → {l.device_b.name} {l.interface_b}</span>
                {l.status === 'sugerida' ? <Link to="/network/mapa?modo=lista" className={buttonClass('secondary', 'sm')}>Conferir sugestão</Link> : user.can_write && <Button size="sm" onClick={() => setEditing([l])}>Editar</Button>}
              </li>
            ))}
          </ul>
        </Dialog>
      )}
    </div>
  )
}

export default function MapPage() {
  const { user } = useSession()
  useTitle('Mapa da rede')
  const filters = useFilters()
  const list = filters.get('modo') === 'lista'
  const [creating, setCreating] = useState(false)
  const q = useQuery({ queryKey: ['map'], queryFn: ({ signal }) => api('/map', { signal }) })
  return (
    <div className="flex h-full flex-col">
      <PageHeader title="Mapa da rede">
        <Segmented label="Modo" value={list ? 'lista' : ''} onChange={(v) => filters.set({ modo: v })} options={[{ value: '', label: 'Mapa', icon: Network }, { value: 'lista', label: 'Lista', icon: List }]} />
        {user.can_write && <Button icon={Plus} onClick={() => setCreating(true)}><span>Equipamento<span className="max-sm:hidden"> sem backup</span></span></Button>}
      </PageHeader>
      <QueryState query={q}>
        {(data) =>
          data.devices.length === 0 ? (
            <EmptyState icon={Route} title="Ainda não há equipamentos" action={user.can_write && <><Link to="/network/enviar" className={buttonClass('primary')}>Enviar backups</Link><Button onClick={() => setCreating(true)}>Criar sem backup</Button></>}>
              Envie os .txt ou crie os equipamentos pelo nome. Depois diga quem está ligado em quem.
            </EmptyState>
          ) : list ? (
            <div className="min-h-0 flex-1 overflow-y-auto"><ListMode data={data} /></div>
          ) : (
            <MapMode data={data} filters={filters} />
          )
        }
      </QueryState>
      {creating && <DeviceDialog onClose={() => setCreating(false)} />}
    </div>
  )
}
