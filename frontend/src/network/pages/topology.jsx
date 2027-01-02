import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AlignVerticalJustifyCenter, Cable, Maximize, Minus, Plus, Tv, Waypoints, X } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { DeviceDialog } from '../components/device-form'
import { DevicePicker, devicesQuery } from '../components/device-picker'
import { emptyLink, linkBody, LinkFields, linkRefresh } from '../components/link-form'
import { MapModes } from '../components/map-modes'
import { TopologyPanel } from '../components/topology-panel'
import { TopologyView } from '../components/topology-view'
import { TVDialog } from '../components/tv-dialog'
import { Button, checkboxClass, cx, Dialog, EmptyState, Field, IconButton, Input, PageHeader, QueryState, Select, Tabs, useAction, useToast } from '../components/ui'
import { api } from '../lib/api'
import { plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'
import { fits, freeSpot, GRID, organize } from '../lib/topology'

const mapQuery = (id) => ({ queryKey: ['drawn-map', id], queryFn: ({ signal }) => api(`/maps/${id}`, { signal }), refetchInterval: 10_000 })
const limit = (n, min) => Math.max(min, Math.min(400, n))

function NameDialog({ title, name = '', action, onSave, onClose }) {
  const { run, busy } = useAction()
  const [value, setValue] = useState(name)
  const save = async (e) => {
    e.preventDefault()
    if (await run(() => onSave(value.trim()), { refresh: ['drawn-maps', 'drawn-map'] })) onClose()
  }
  return (
    <Dialog title={title} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="nome-mapa" busy={busy} disabled={!value.trim()}>{action}</Button></>}>
      <form id="nome-mapa" onSubmit={save}><Field label="Nome do mapa">{(p) => <Input {...p} maxLength={60} placeholder="Ex.: Rede principal" value={value} onChange={(e) => setValue(e.target.value)} />}</Field></form>
    </Dialog>
  )
}

/** Adds one device after another, each one in a free place. */
function AddDialog({ map, onPlace, onClose }) {
  const { run, busy } = useAction()
  const devices = useQuery(devicesQuery)
  const [id, setId] = useState(null)
  const [ping, setPing] = useState(true)
  const [creating, setCreating] = useState(null)
  const there = map.nodes.some((n) => n.device_id === id)
  const add = async () => {
    if (!id || there || busy) return
    if (!(await onPlace([{ device_id: id, ...freeSpot(map.nodes) }]))) return
    if (ping) await run(() => api(`/devices/${id}/ping`, { method: 'PUT', body: { enabled: true } }), { refresh: ['ping', 'drawn-map'] })
    setId(null)
  }
  const missing = (devices.data?.items ?? []).filter((d) => !map.nodes.some((n) => n.device_id === d.id))
  const all = async () => {
    const nodes = [...map.nodes]
    for (const d of missing) nodes.push({ device_id: d.id, shape: 'retangulo', ...freeSpot(nodes) })
    if (await onPlace(nodes.slice(map.nodes.length).map(({ device_id, x, y }) => ({ device_id, x, y })))) onClose()
  }
  return (
    <Dialog title="Pôr equipamento no mapa" onClose={onClose} footer={<><Button className="mr-auto" onClick={onClose}>Pronto</Button><Button look="primary" busy={busy} disabled={!id || there} onClick={add}>Adicionar</Button></>}>
      <div className="min-h-64 space-y-4">
        <Field label="Equipamento" hint="O que não tem backup, como uma operadora, também entra: digite o nome e escolha Criar." error={there ? 'Este já está no mapa.' : undefined}>
          {(p) => <DevicePicker {...p} value={id} onChange={setId} onCreate={setCreating} onSubmit={add} />}
        </Field>
        <label className="flex items-center gap-2.5 text-sm"><input type="checkbox" className={checkboxClass} checked={ping} onChange={(e) => setPing(e.target.checked)} />Pingar sempre e mostrar se caiu</label>
        {missing.length > 1 && <p className="border-t border-line pt-3 text-sm text-ink-2">Faltam {missing.length} equipamentos neste mapa. <button type="button" disabled={busy} onClick={all} className="font-medium text-action hover:underline">Pôr todos de uma vez</button>, sem ligar o ping.</p>}
      </div>
      {creating !== null && <DeviceDialog name={creating} onClose={() => setCreating(null)} onSaved={(d) => setId(d.id)} />}
    </Dialog>
  )
}

/** Connects two devices of the map. A link that Mimic already knows is only drawn. */
function ConnectDialog({ map, from, to, onClose, onDone }) {
  const { run, busy } = useAction()
  const sorted = [...map.nodes].sort((p, q) => p.name.localeCompare(q.name))
  const [a, setA] = useState(from ?? '')
  const [b, setB] = useState(to ?? '')
  const [form, setForm] = useState(emptyLink)
  const find = (id) => { const n = map.nodes.find((x) => x.device_id === Number(id)); return n && { id: n.device_id, name: n.name } }
  const known = map.undrawn.filter((l) => [l.a, l.b].includes(Number(a)) && [l.a, l.b].includes(Number(b)) && a !== b)
  const draw = async (id) => {
    if (await run(() => api(`/maps/${map.id}/lines/${id}`, { method: 'PUT' }), { refresh: ['drawn-map'] })) onDone(`l${id}`)
  }
  const save = async (e) => {
    e.preventDefault()
    const r = await run(async () => {
      const l = await api('/links', { method: 'POST', body: { device_a_id: Number(a), device_b_id: Number(b), ...linkBody(form) } })
      await api(`/maps/${map.id}/lines/${l.id}`, { method: 'PUT' })
      return l
    }, { refresh: ['drawn-map', ...linkRefresh], success: 'Ligação salva.' })
    if (r) onDone(`l${r.id}`)
  }
  const pick = (label, value, set, other) => (
    <Field label={label}>{(p) => <Select {...p} value={value} onChange={(e) => set(e.target.value)}><option value="">Escolha</option>{sorted.filter((n) => n.device_id !== Number(other)).map((n) => <option key={n.device_id} value={n.device_id}>{n.name}</option>)}</Select>}</Field>
  )
  return (
    <Dialog wide title="Nova ligação" onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="nova-ligacao" busy={busy} disabled={!a || !b}>Salvar ligação</Button></>}>
      <form id="nova-ligacao" onSubmit={save} className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-2">{pick('De', a, setA, b)}{pick('Até', b, setB, a)}</div>
        {known.length > 0 && (
          <div className="rounded-control bg-info-bg p-3.5 text-sm">
            <p className="font-medium">O Mimic já conhece {known.length === 1 ? 'esta ligação' : 'estas ligações'}</p>
            {known.map((l) => <p key={l.link_id} className="mt-2 flex flex-wrap items-center justify-between gap-2"><span className="font-mono wrap-anywhere">{l.interface_a || '?'} e {l.interface_b || '?'}</span><Button size="sm" disabled={busy} onClick={() => draw(l.link_id)}>Desenhar esta</Button></p>)}
          </div>
        )}
        <LinkFields a={find(a)} b={find(b)} form={form} onChange={setForm} />
      </form>
    </Dialog>
  )
}

function Board({ map, selected, linking, onSelect, onPlace, readOnly, arranged }) {
  const box = useRef(null)
  const sheet = useRef(null)
  const [drag, setDrag] = useState(null) // {id, x, y, moved}
  const [zoom, setZoom] = useState(1)
  const [room, setRoom] = useState([0, 0])
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setRoom([e.contentRect.width, e.contentRect.height]))
    o.observe(box.current)
    return () => o.disconnect()
  }, [])
  const nodes = drag ? map.nodes.map((n) => (n.device_id === drag.id ? { ...n, x: drag.x, y: drag.y } : n)) : map.nodes
  const right = Math.max(0, ...map.nodes.map((n) => n.x))
  const low = Math.max(0, ...map.nodes.map((n) => n.y))
  // There is always room to go further.
  const width = Math.max(Math.ceil(room[0] / zoom), (right + 8) * GRID)
  const height = Math.max(Math.ceil(room[1] / zoom), (low + 5) * GRID)
  const fit = () => setZoom(Math.max(0.3, Math.min(1, room[0] / ((right + 3) * GRID), room[1] / ((low + 2) * GRID))))
  const opened = useRef(null)
  useEffect(() => {
    const key = `${map.id} ${arranged}`
    if (room[0] && opened.current !== key) {
      opened.current = key
      fit()
    }
  })

  const nodeProps = (n) => ({
    'aria-label': `${n.name}${readOnly ? '' : ', mova com as setas'}`,
    className: cx('absolute block p-0 select-none', readOnly || linking ? 'cursor-pointer' : 'cursor-grab touch-none active:cursor-grabbing'),
    onClick: () => !drag?.moved && onSelect(`n${n.device_id}`),
    ...(!readOnly && !linking && {
      onPointerDown: (e) => {
        if (e.button !== 0) return
        e.currentTarget.setPointerCapture(e.pointerId)
        const r = sheet.current.getBoundingClientRect()
        setDrag({ id: n.device_id, x: n.x, y: n.y, dx: (e.clientX - r.left) / zoom - n.x * GRID, dy: (e.clientY - r.top) / zoom - n.y * GRID, moved: false })
      },
      onPointerMove: (e) => {
        if (drag?.id !== n.device_id) return
        const r = sheet.current.getBoundingClientRect()
        const x = limit(Math.round(((e.clientX - r.left) / zoom - drag.dx) / GRID), 2)
        const y = limit(Math.round(((e.clientY - r.top) / zoom - drag.dy) / GRID), 1)
        if ((x !== drag.x || y !== drag.y) && fits(map.nodes, n.device_id, n.shape, x, y)) setDrag({ ...drag, x, y, moved: true })
      },
      onPointerUp: () => {
        if (drag?.moved && (drag.x !== n.x || drag.y !== n.y)) onPlace([{ device_id: n.device_id, x: drag.x, y: drag.y }])
        // The click comes right after, and still has to know that it was a drag.
        setTimeout(() => setDrag(null))
      },
      onPointerCancel: () => setDrag(null),
      onKeyDown: (e) => {
        const step = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key]
        if (!step) return
        e.preventDefault()
        const [x, y] = [limit(n.x + step[0], 2), limit(n.y + step[1], 1)]
        if (fits(map.nodes, n.device_id, n.shape, x, y)) onPlace([{ device_id: n.device_id, x, y }])
      },
    }),
  })
  return (
    <div className="relative min-h-0 min-w-0 flex-1">
      <div ref={box} className="size-full overflow-auto" style={{ background: 'var(--map-bg)' }}>
        <div style={{ width: width * zoom, height: height * zoom }}>
          {/* A click outside of everything only closes the options. The panel has a button for the keyboard. */}
          {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions */}
          <div ref={sheet} className={cx('relative origin-top-left', !readOnly && 'touch-manipulation')} style={{ width, height, transform: `scale(${zoom})` }} onClick={(e) => e.target.tagName !== 'path' && !e.target.closest('button') && onSelect(null)}>
            <div aria-hidden className="absolute inset-0 transition-opacity duration-150" style={{ opacity: drag?.moved ? 0.8 : 0, backgroundImage: 'radial-gradient(circle, var(--map-dot) 1.2px, transparent 1.6px)', backgroundSize: `${GRID}px ${GRID}px`, backgroundPosition: `${GRID / 2}px ${GRID / 2}px` }} />
            <TopologyView nodes={nodes} lines={map.lines} width={width} height={height} selected={selected} nodeProps={nodeProps} onLine={(id) => onSelect(`l${id}`)} />
          </div>
        </div>
      </div>
      <div className="absolute right-3 bottom-3 flex rounded-control border border-line bg-surface">
        <IconButton icon={Minus} label="Diminuir" disabled={zoom <= 0.3} onClick={() => setZoom(Math.max(0.3, zoom - 0.15))} />
        <IconButton icon={Plus} label="Aumentar" disabled={zoom >= 1.6} onClick={() => setZoom(Math.min(1.6, zoom + 0.15))} />
        <IconButton icon={Maximize} label="Ver o mapa inteiro" onClick={fit} />
      </div>
    </div>
  )
}

function Editor({ map, dialog, setDialog }) {
  const { user } = useSession()
  const { run } = useAction()
  const toast = useToast()
  const client = useQueryClient()
  const [selected, setSelected] = useState(null)
  const [linking, setLinking] = useState(null)
  const [arranged, setArranged] = useState(0) // grows when everything changes place, to show the whole map again
  const place = (nodes, options) => {
    // On the screen at once. An error brings the real places back.
    client.setQueryData(['drawn-map', map.id], (d) => d && { ...d, nodes: d.nodes.map((n) => ({ ...n, ...nodes.find((m) => m.device_id === n.device_id) })) })
    return run(() => api(`/maps/${map.id}/nodes`, { method: 'PUT', body: { nodes } }), { refresh: ['drawn-map', 'drawn-maps'], ...options })
  }
  const select = (key) => {
    if (!linking) return setSelected(key)
    if (!key?.startsWith('n')) return
    const to = Number(key.slice(1))
    if (to === linking) return
    setDialog({ kind: 'connect', from: linking, to })
    setLinking(null)
  }
  const tidy = () => {
    const before = map.nodes.map(({ device_id, x, y }) => ({ device_id, x, y }))
    const move = (nodes, options) => { place(nodes, options); setArranged((n) => n + 1) }
    move(organize(map.nodes, map.lines), { success: 'Mapa organizado.', undo: () => move(before) })
  }
  const remove = async () => {
    if (await run(() => api(`/maps/${map.id}`, { method: 'DELETE' }), { refresh: ['drawn-maps'] })) {
      setDialog(null)
      toast(`${map.name} foi apagado.`)
    }
  }
  const close = () => setDialog(null)
  return (
    <>
      <div className="flex min-h-0 flex-1 border-t border-line max-lg:flex-col">
        <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
          {linking && (
            <p role="status" className="flex items-center gap-3 border-b border-line bg-info-bg py-1 pr-1 pl-4 text-sm"><span className="min-w-0 flex-1">Clique no equipamento que se liga a <strong>{map.nodes.find((n) => n.device_id === linking)?.name}</strong>.</span><IconButton icon={X} label="Cancelar ligação" onClick={() => setLinking(null)} /></p>
          )}
          {map.nodes.length === 0 ? (
            <EmptyState icon={Waypoints} title="Este mapa está vazio" action={user.can_write && <><Button look="primary" icon={Plus} onClick={() => setDialog({ kind: 'add' })}>Equipamento</Button><Button onClick={() => setDialog({ kind: 'rename' })}>Renomear</Button><Button onClick={() => setDialog({ kind: 'delete' })}>Apagar</Button></>}>Ponha os equipamentos e ligue um no outro. As ligações que o Mimic já conhece aparecem sozinhas.</EmptyState>
          ) : <Board map={map} selected={linking ? `n${linking}` : selected} linking={linking} onSelect={select} onPlace={place} readOnly={!user.can_write} arranged={arranged} />}
        </div>
        {map.nodes.length > 0 && (
          <aside aria-label="Opções" className="shrink-0 overflow-y-auto border-line bg-surface max-lg:max-h-[45%] max-lg:border-t lg:w-80 lg:border-l">
            <TopologyPanel map={map} selected={selected} onSelect={setSelected} onPlace={place} onLink={setLinking} onRename={() => setDialog({ kind: 'rename' })} onDelete={() => setDialog({ kind: 'delete' })} />
          </aside>
        )}
      </div>
      {dialog?.kind === 'add' && <AddDialog map={map} onPlace={place} onClose={close} />}
      {dialog?.kind === 'connect' && <ConnectDialog map={map} from={dialog.from} to={dialog.to} onClose={close} onDone={(key) => { setSelected(key); close() }} />}
      {dialog?.kind === 'tidy' && (
        <Dialog title="Organizar o mapa?" onClose={close} footer={<><Button onClick={close}>Cancelar</Button><Button look="primary" onClick={() => { close(); tidy() }}>Organizar</Button></>}>
          <p>{plural(map.nodes.length, 'equipamento muda', 'equipamentos mudam')} de lugar: o topo em cima e cada um embaixo de quem ele depende. Dá para desfazer logo depois.</p>
        </Dialog>
      )}
      {dialog?.kind === 'tv' && <TVDialog map={map} onClose={close} />}
      {dialog?.kind === 'rename' && <NameDialog title="Renomear mapa" name={map.name} action="Salvar" onClose={close} onSave={(name) => api(`/maps/${map.id}`, { method: 'PATCH', body: { name } }).then(() => true)} />}
      {dialog?.kind === 'delete' && (
        <Dialog title={`Apagar ${map.name}?`} onClose={close} footer={<><Button onClick={close}>Cancelar</Button><Button look="danger" onClick={remove}>Apagar mapa</Button></>}>
          <p>O desenho e os endereços de TV deste mapa somem, e isso não pode ser desfeito. Os equipamentos e as ligações continuam no Mimic.</p>
        </Dialog>
      )}
    </>
  )
}

function MapArea({ id, dialog, setDialog }) {
  const q = useQuery(mapQuery(id))
  return <QueryState query={q}>{(map) => <Editor key={map.id} map={map} dialog={dialog} setDialog={setDialog} />}</QueryState>
}

export default function TopologyPage() {
  useTitle('Mapa da rede')
  const { user } = useSession()
  const filters = useFilters()
  const maps = useQuery({ queryKey: ['drawn-maps'], queryFn: ({ signal }) => api('/maps', { signal }) })
  const [dialog, setDialog] = useState(null)
  const items = maps.data?.items ?? []
  const current = items.find((m) => m.id === Number(filters.get('mapa'))) ?? items[0]
  const open = (id) => { setDialog(null); filters.set({ mapa: id }) }
  const create = async (name) => { const m = await api('/maps', { method: 'POST', body: { name } }); await maps.refetch(); open(m.id); return m }
  const many = current?.devices > 1
  return (
    <div className="flex h-full flex-col">
      <PageHeader title="Mapa da rede">
        <MapModes value="" />
        {current && user.can_write && (
          <>
            <Button icon={Plus} onClick={() => setDialog({ kind: 'add' })}>Equipamento</Button>
            <Button icon={Cable} disabled={!many} onClick={() => setDialog({ kind: 'connect' })}>Ligação</Button>
            <Button icon={AlignVerticalJustifyCenter} disabled={!many} onClick={() => setDialog({ kind: 'tidy' })}>Organizar</Button>
          </>
        )}
        {current && <Button look="primary" icon={Tv} onClick={() => setDialog({ kind: 'tv' })}>Abrir na TV</Button>}
      </PageHeader>
      <QueryState query={maps}>
        {() => current ? (
          <>
            <Tabs label="Mapas" className="px-4 lg:px-8" items={[...items.map((m) => ({ label: m.name, on: m.id === current.id, onClick: () => open(m.id) })), ...(user.can_write ? [{ label: '+ Novo mapa', on: false, onClick: () => setDialog({ kind: 'new' }) }] : [])]} />
            <MapArea id={current.id} dialog={dialog} setDialog={setDialog} />
          </>
        ) : (
          <EmptyState icon={Waypoints} title="Desenhe o mapa da sua rede" action={user.can_write && <Button look="primary" icon={Plus} onClick={() => setDialog({ kind: 'new' })}>Criar mapa</Button>}>
            Ponha os equipamentos onde quiser, escolha a forma de cada um e ligue as portas. Depois abra na TV do NOC: o mapa mostra quem caiu e quem caiu junto.
          </EmptyState>
        )}
      </QueryState>
      {dialog?.kind === 'new' && <NameDialog title="Novo mapa" action="Criar mapa" onSave={create} onClose={() => setDialog((d) => (d?.kind === 'new' ? null : d))} />}
    </div>
  )
}
