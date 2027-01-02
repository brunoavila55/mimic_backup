import { useQueryClient } from '@tanstack/react-query'
import { Cable, ChevronRight, Radar } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api } from '../lib/api'
import { fmtBits } from '../lib/chart'
import { fmtCapacity, fmtDay, plural } from '../lib/format'
import { linkKindLabel, linkRoleLabel, roleLabel } from '../lib/labels'
import { useSession } from '../lib/session'
import { depths, outline, SHAPES } from '../lib/topology'
import { LinkDialog } from './link-form'
import { PingControl, Switch } from './ping'
import { Button, buttonClass, cx, Notice, useAction, useToast } from './ui'

const mapRefresh = ['drawn-map', 'drawn-maps']
const part = 'border-t border-line pt-3.5'

function ShapePicker({ value, disabled, onChange }) {
  return (
    <div>
      <p className="flex justify-between"><span className="font-medium">Forma</span><span className="text-ink-2">{SHAPES[value][0]}</span></p>
      <div role="group" aria-label="Forma" className="mt-2 grid grid-cols-5 gap-1.5">
        {Object.entries(SHAPES).map(([k, [name, a, b]]) => {
          const flat = a / b > 1.9
          return (
            <button key={k} type="button" aria-label={name} title={name} aria-pressed={value === k} disabled={disabled} onClick={() => onChange(k)} className={cx('grid h-11 place-items-center rounded-control border', value === k ? 'border-focus bg-selected' : 'border-line-strong hover:bg-surface-3')}>
              <svg width="34" height="30" viewBox="-17 -15 34 30" aria-hidden><path d={outline(k, flat ? 15 : 13, flat ? 9 : 13)} fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" /></svg>
            </button>
          )
        })}
      </div>
    </div>
  )
}

function Depends({ map, node }) {
  const { depth, next } = depths(map.nodes, map.lines)
  const name = (id) => map.nodes.find((n) => n.device_id === id).name
  const mine = depth.get(node.device_id)
  const above = [...new Set(next.get(node.device_id))].filter((id) => depth.get(id) < mine).map(name)
  const text = mine === 0
    ? next.get(node.device_id).length ? 'De ninguém. É o topo desta parte do mapa.' : 'De ninguém. Ainda não tem ligação no mapa.'
    : above.length === 1
      ? `${above[0]}. Se ele cair e não sobrar outro caminho, este aparece como afetado.`
      : `${above.join(' e ')}. Só aparece como afetado se não sobrar nenhum caminho.`
  return <div><p className="font-medium">Depende de</p><p className="mt-0.5 wrap-anywhere text-ink-2">{text}</p></div>
}

function NodePanel({ map, node, onPlace, onLink, onRemove }) {
  const { user } = useSession()
  return (
    <div className="space-y-3.5">
      <div><p className="text-ink-3">{roleLabel[node.role]}</p><h2 className="text-base font-semibold wrap-anywhere">{node.name}</h2></div>
      <div className={part}><PingControl key={node.device_id} id={node.device_id} /></div>
      <div className={part}><ShapePicker value={node.shape} disabled={!user.can_write} onChange={(shape) => onPlace([{ device_id: node.device_id, x: node.x, y: node.y, shape }])} /></div>
      <div className={part}>
        <Depends map={map} node={node} />
        {user.can_write && <Switch label="É o topo" hint="O resto chega por ele. Sem marcar, vale quem está mais alto." on={node.root} onChange={(root) => onPlace([{ device_id: node.device_id, x: node.x, y: node.y, root }])} />}
      </div>
      <div className={cx(part, 'flex flex-wrap gap-2')}>
        {user.can_write && <Button size="sm" icon={Cable} onClick={() => onLink(node.device_id)}>Ligar a outro</Button>}
        <Link to={`/network/equipamentos/${node.device_id}`} className={buttonClass('secondary', 'sm')}>Ver a ficha</Link>
        {user.can_write && <Button size="sm" look="quiet" onClick={() => onRemove(node)}>Tirar do mapa</Button>}
      </div>
    </div>
  )
}

/** What the line shows of the traffic. It comes from the SNMP of any of the two ends. */
function LineTraffic({ line, a, b, onOptions }) {
  const { user } = useSession()
  const measured = line.port_mbps > 0 || typeof line.ab_bps === 'number'
  return (
    <div className={part}>
      {typeof line.ab_bps === 'number' && (
        <dl className="mb-2 space-y-1">
          {[[b, line.ab_bps], [a, line.ba_bps]].map(([to, bps]) => <div key={to.device_id} className="flex justify-between gap-3"><dt className="min-w-0 truncate text-ink-2">Para {to.name}</dt><dd className="tnum font-semibold whitespace-nowrap">{fmtBits(bps)}</dd></div>)}
        </dl>
      )}
      <Switch label="Mostrar o tráfego" hint={measured || !line.traffic ? 'Setas indo e vindo na linha.' : undefined} on={line.traffic} disabled={!user.can_write} onChange={(traffic) => onOptions(line, { traffic })} />
      <Switch label="Mostrar os números" hint="O tráfego escrito ao lado da linha." on={line.numbers} disabled={!user.can_write || !line.traffic} onChange={(numbers) => onOptions(line, { numbers })} />
      {line.traffic && typeof line.ab_bps !== 'number' && <p className="text-pretty text-ink-2">{line.interface_a || line.interface_b ? 'Ainda sem medida. Ligue o monitoramento de uma das pontas e confira se a porta acima tem o mesmo nome que aparece nele.' : 'Informe a porta de pelo menos uma das pontas, em Editar portas, para o Mimic saber qual tráfego mostrar.'}</p>}
      {[a, b].map((n) => <Link key={n.device_id} to={`/network/equipamentos/${n.device_id}?aba=monitoramento`} className="flex min-h-9 items-center text-action hover:underline">Gráficos de {n.name}</Link>)}
    </div>
  )
}

function LinePanel({ map, line, onErase, onOptions }) {
  const { user } = useSession()
  const [editing, setEditing] = useState(false)
  const client = useQueryClient()
  const [a, b] = [line.a, line.b].map((id) => map.nodes.find((n) => n.device_id === id))
  const seen = [[a, line.seen_by_a], [b, line.seen_by_b]].filter(([, at]) => at)
  const facts = [line.kind !== 'outro' && linkKindLabel[line.kind], line.role !== 'principal' && linkRoleLabel[line.role], line.capacity_mbps && fmtCapacity(line.capacity_mbps)].filter(Boolean)
  return (
    <div className="space-y-3.5">
      <div><p className="text-ink-3">Ligação</p><h2 className="text-base font-semibold wrap-anywhere">{a.name}<br />{b.name}</h2>{facts.length > 0 && <p className="text-ink-2">{facts.join(' · ')}</p>}</div>
      <dl className={cx(part, 'space-y-3')}>
        {[[a, line.interface_a], [b, line.interface_b]].map(([n, port]) => <div key={n.device_id}><dt className="wrap-anywhere text-ink-2">Porta em {n.name}</dt><dd className={port ? 'font-mono wrap-anywhere' : 'text-ink-3'}>{port || 'Não informada'}</dd></div>)}
      </dl>
      <LineTraffic line={line} a={a} b={b} onOptions={onOptions} />
      {line.note && <p className="wrap-anywhere text-ink-2">{line.note}</p>}
      <p className={cx(part, 'text-ink-2')}>{seen.length ? seen.map(([n, at]) => `${n.name} enxergou o vizinho ${fmtDay(at)}.`).join(' ') : 'Informada por uma pessoa ou pela configuração. Nenhuma das pontas confirmou pela lista de vizinhos.'}</p>
      {user.can_write && (
        <div className="flex flex-wrap gap-2">
          <Button size="sm" onClick={() => setEditing(true)}>Editar portas</Button>
          <Button size="sm" look="quiet" onClick={() => onErase(line)}>Tirar do mapa</Button>
        </div>
      )}
      {editing && <LinkDialog link={{ ...line, id: line.link_id, device_a: { id: a.device_id, name: a.name }, device_b: { id: b.device_id, name: b.name } }} onClose={() => { setEditing(false); client.invalidateQueries({ queryKey: ['drawn-map'] }) }} />}
    </div>
  )
}

/** Asks each device who is connected to it, a few at a time. */
function Neighbors({ map }) {
  const toast = useToast()
  const client = useQueryClient()
  const [left, setLeft] = useState(null)
  const [result, setResult] = useState(null)
  const ask = map.nodes.filter((n) => n.neighbors)
  const start = async () => {
    const queue = [...ask]
    const sum = { confirmed: 0, suggested: 0, unknown: new Set(), shared: 0, failed: [] }
    setResult(null)
    setLeft(queue.length)
    const worker = async () => {
      for (let n = queue.shift(); n; n = queue.shift()) {
        try {
          const r = await api(`/devices/${n.device_id}/neighbors`, { method: 'POST' })
          sum.confirmed += r.confirmed
          sum.suggested += r.suggested
          sum.shared += r.shared.length
          r.unknown.forEach((u) => sum.unknown.add(u))
        } catch (e) {
          if (e.status === 401) return
          sum.failed.push(`${n.name}: ${e.message}`)
        }
        setLeft((v) => v - 1)
      }
    }
    await Promise.all([worker(), worker(), worker()])
    for (const k of ['drawn-map', 'links', 'map']) client.invalidateQueries({ queryKey: [k] })
    setLeft(null)
    setResult(sum)
    toast(sum.confirmed ? `${plural(sum.confirmed, 'ligação confirmada', 'ligações confirmadas')} pelos dois lados.` : 'Leitura dos vizinhos terminada.')
  }
  if (!ask.length) return null
  return (
    <div className={part}>
      <p className="font-medium">Procurar ligações</p>
      <p className="mt-0.5 text-pretty text-ink-2">O Mimic entra nos MikroTik deste mapa, só para consulta, e lê quem está ligado em cada porta. Se os dois lados se enxergam, a ligação fica confirmada.</p>
      <Button size="sm" icon={Radar} className="mt-2" busy={left !== null} onClick={start}>{left === null ? `Ler ${plural(ask.length, 'equipamento', 'equipamentos')}` : `Faltam ${left}`}</Button>
      {result && (
        <ul aria-live="polite" className="mt-3 space-y-1.5 text-ink-2">
          <li>{plural(result.confirmed, 'ligação confirmada', 'ligações confirmadas')} e {plural(result.suggested, 'sugestão nova', 'sugestões novas')}.{result.suggested > 0 && <> <Link to="/network/mapa?modo=lista" className="text-action hover:underline">Conferir sugestões</Link></>}</li>
          {result.shared > 0 && <li>{plural(result.shared, 'porta vê', 'portas veem')} mais de um vizinho. Deve haver um switch no meio, então não virou ligação.</li>}
          {result.unknown.size > 0 && <li className="wrap-anywhere">Vizinhos que não estão no Mimic: {[...result.unknown].slice(0, 15).join(', ')}{result.unknown.size > 15 && ` e mais ${result.unknown.size - 15}`}.</li>}
          {result.failed.map((f) => <li key={f} className="wrap-anywhere text-danger">{f}</li>)}
        </ul>
      )}
    </div>
  )
}

function MapPanel({ map, onSelect, onDraw, onRename, onDelete }) {
  const { user } = useSession()
  const name = (id) => map.nodes.find((n) => n.device_id === id).name
  const count = (s) => map.nodes.filter((n) => n.state === s).length
  return (
    <div className="space-y-3.5">
      <div>
        <h2 className="text-base font-semibold wrap-anywhere">{map.name}</h2>
        <p className="text-ink-2">{[[count('no_ar'), 'no ar'], [count('caiu'), count('caiu') === 1 ? 'caído' : 'caídos'], [count('afetado'), count('afetado') === 1 ? 'afetado' : 'afetados'], [count('sem_ping') + count('aguardando'), 'sem medição']].filter(([n]) => n).map(([n, t]) => `${n} ${t}`).join(' · ') || 'Nenhum equipamento'}</p>
      </div>
      {map.ping_problem && <Notice tone="warn" title="O Mimic não está conseguindo pingar">O servidor não deixa. A correção está na parte “Ping” do README.</Notice>}
      {user.can_write && map.undrawn.length > 0 && (
        <Notice title={plural(map.undrawn.length, 'ligação conhecida fora do desenho', 'ligações conhecidas fora do desenho')} action={<Button size="sm" onClick={() => onDraw(map.undrawn)}>Desenhar</Button>}>
          <ul>{map.undrawn.slice(0, 5).map((l) => <li key={l.link_id} className="wrap-anywhere">{name(l.a)} e {name(l.b)}</li>)}</ul>
        </Notice>
      )}
      {user.can_write && map.nodes.length > 0 && <p className="text-pretty text-ink-2">Arraste para mudar de lugar, ou use as setas do teclado. Clique em um equipamento ou em uma linha para ver as opções.</p>}
      {user.can_write && <Neighbors key={map.id} map={map} />}
      {map.lines.length > 0 && (
        <div className={part}>
          <p className="font-medium">Ligações ({map.lines.length})</p>
          <ul className="mt-1 max-h-72 overflow-y-auto">
            {map.lines.map((l) => <li key={l.link_id}><button type="button" onClick={() => onSelect(`l${l.link_id}`)} className="flex min-h-9 w-full items-center gap-2 rounded-control text-left -outline-offset-2 hover:text-action"><span className="min-w-0 flex-1 truncate">{name(l.a)} e {name(l.b)}</span><ChevronRight size={16} aria-hidden className="shrink-0 text-ink-3" /></button></li>)}
          </ul>
        </div>
      )}
      {user.can_write && <div className={cx(part, 'flex flex-wrap gap-2')}><Button size="sm" onClick={onRename}>Renomear mapa</Button><Button size="sm" look="quiet" className="text-danger" onClick={onDelete}>Apagar mapa</Button></div>}
    </div>
  )
}

/** Options of what is selected on the map, or of the map itself. */
export function TopologyPanel({ map, selected, onSelect, onPlace, onLink, onRename, onDelete }) {
  const { run } = useAction()
  const node = map.nodes.find((n) => `n${n.device_id}` === selected)
  const line = map.lines.find((l) => `l${l.link_id}` === selected)
  const change = (fn, success) => run(fn, { refresh: mapRefresh, success })
  const erase = (l) => { onSelect(null); change(() => api(`/maps/${map.id}/lines/${l.link_id}`, { method: 'DELETE' }), 'Linha tirada do mapa. A ligação continua na lista.') }
  const options = (l, body) => change(() => api(`/maps/${map.id}/lines/${l.link_id}`, { method: 'PATCH', body }))
  const remove = (n) => { onSelect(null); change(() => api(`/maps/${map.id}/nodes/${n.device_id}`, { method: 'DELETE' }), `${n.name} saiu do mapa. O equipamento continua no Mimic.`) }
  const draw = (list) => change(async () => { for (const l of list) await api(`/maps/${map.id}/lines/${l.link_id}`, { method: 'PUT' }) })
  return (
    <div className="p-5 text-sm">
      {(node || line) && <button type="button" onClick={() => onSelect(null)} className="mb-3 inline-flex min-h-8 items-center text-action hover:underline">Opções do mapa</button>}
      {node ? <NodePanel map={map} node={node} onPlace={onPlace} onLink={onLink} onRemove={remove} /> : line ? <LinePanel map={map} line={line} onErase={erase} onOptions={options} /> : <MapPanel map={map} onSelect={onSelect} onDraw={draw} onRename={onRename} onDelete={onDelete} />}
    </div>
  )
}
