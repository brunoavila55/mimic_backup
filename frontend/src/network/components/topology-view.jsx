import { EthernetPort, House, RadioTower, Router, Server } from 'lucide-react'
import { useMemo } from 'react'
import { GRID, outline, pathOf, routes, SHAPES } from '../lib/topology'
import { cx } from './ui'

const roleIcon = { core: Router, borda: Router, bng: Router, cgnat: Router, switch: EthernetPort, olt: EthernetPort, acesso: RadioTower, cpe: House }

// Fill, outline, dot and text of each situation.
const look = {
  no_ar: ['var(--map-node)', 'var(--map-node-line)', 'var(--ok)', 'var(--ink-2)'],
  caiu: ['var(--bad-bg)', 'var(--bad)', 'var(--bad)', 'var(--bad)'],
  afetado: ['var(--warn-bg)', 'var(--warn)', 'var(--warn)', 'var(--warn)'],
  sem_ping: ['var(--map-node)', 'var(--map-node-line)', 'var(--ink-3)', 'var(--ink-3)'],
}

export function since(from, now = Date.now()) {
  const m = Math.max(0, Math.floor((now - new Date(from)) / 60_000))
  if (m < 1) return 'agora'
  if (m < 60) return `há ${m} min`
  return m < 2880 ? `há ${Math.floor(m / 60)} h` : `há ${Math.floor(m / 1440)} dias`
}

export function stateText(n, now) {
  if (n.state === 'caiu') return `Caiu ${since(n.since, now)}`
  if (n.state === 'no_ar') return n.latency_ms < 1 ? '< 1 ms' : `${Math.round(n.latency_ms)} ms`
  return { afetado: 'Afetado', aguardando: 'medindo' }[n.state] ?? 'sem ping'
}

/** Width that the text has inside each shape, without the icon when it is beside. */
const textWidth = { retangulo: 1.55, capsula: 1.42, hexagono: 1.24, losango: 1.3, triangulo: 1.2, circulo: 1.75, seta: 1.12, nuvem: 1.5, cilindro: 1.5, escudo: 1.75 }

function NodeFace({ node, z, selected, pulse, now }) {
  const [, a0, b0, place] = SHAPES[node.shape] ?? SHAPES.retangulo
  const [a, b] = [a0 * z, b0 * z]
  const [fill, line, dot, text] = look[node.state] ?? look.sem_ping
  const Icon = roleIcon[node.role] ?? Server
  const row = place === 'L' || place === 'D'
  const d = outline(node.shape, a, b)
  const icon = (row ? 20 : 15) * z
  const width = textWidth[node.shape] * a - (row ? 12 * z : 0)
  // A long name gets smaller before it is cut.
  const name = 12 * z * Math.max(0.75, Math.min(1, width / (node.name.length * 7.5 * z)))
  return (
    <>
      <svg aria-hidden viewBox={`${-a} ${-b} ${2 * a} ${2 * b}`} className="absolute inset-0 size-full overflow-visible">
        {pulse && node.state === 'caiu' && <path className="map-pulse" d={d} fill="none" stroke="var(--bad)" strokeWidth={2.5 * z} />}
        <path d={d} fill={selected ? 'var(--selected)' : fill} stroke={selected ? 'var(--focus)' : line} strokeWidth={(selected || node.state === 'caiu' ? 2.5 : 1.5) * z} strokeLinejoin="round" />
      </svg>
      <span
        className={cx('absolute inset-0 flex items-center justify-center', row ? 'text-left' : 'flex-col text-center')}
        style={{ gap: row ? 9 * z : 0, paddingTop: { T: 25, B: 12, D: 12 }[place] * z || 0, fontSize: 12 * z, lineHeight: 1.3 }}
      >
        {place !== 'B' && <Icon size={icon} strokeWidth={1.8} aria-hidden className="shrink-0 text-action" />}
        <span className="block min-w-0" style={{ maxWidth: width }}>
          <span className="block truncate font-semibold text-ink" style={{ fontSize: name }}>{node.name}</span>
          <span className={cx('tnum flex items-center whitespace-nowrap', !row && 'justify-center')} style={{ gap: 5 * z, color: text }}>
            <span aria-hidden className="shrink-0 rounded-full" style={{ width: 8 * z, height: 8 * z, background: dot }} />
            {stateText(node, now)}
          </span>
        </span>
      </span>
    </>
  )
}

/**
 * Draws a map. step is the size of a grid step in pixels, [x, y], and z the scale of the devices.
 * nodeProps turns the devices into buttons, and onLine makes the lines clickable.
 */
export function TopologyView({ nodes, lines, z = 1, step = [GRID, GRID], offset = [0, 0], width, height, selected, pulse, now, nodeProps, onLine }) {
  const [sx, sy] = step
  const [ox, oy] = offset
  // Only what moves a line: the states change all the time.
  const layout = JSON.stringify([nodes.map((n) => [n.device_id, n.x, n.y, n.shape]), lines.map((l) => [l.link_id, l.a, l.b])])
  const drawn = useMemo(() => {
    const [places, ends] = JSON.parse(layout)
    const index = new Map(places.map(([id], i) => [id, i]))
    const known = ends.filter(([, a, b]) => index.has(a) && index.has(b)).map(([id, a, b]) => ({ id, a, b }))
    const boxes = places.map(([, x, y, shape]) => {
      const [, a, b] = SHAPES[shape] ?? SHAPES.retangulo
      return { x: x * sx + ox, y: y * sy + oy, a: a * z, b: b * z }
    })
    return { boxes, known, paths: routes(boxes, known.map((l) => [index.get(l.a), index.get(l.b)]), z).map(pathOf), index }
  }, [layout, sx, sy, ox, oy, z])
  const off = (id) => ['caiu', 'afetado'].includes(nodes[drawn.index.get(id)]?.state)
  return (
    <div className="relative" style={{ width, height }}>
      <svg aria-hidden width={width} height={height} className="absolute inset-0 overflow-visible">
        {drawn.known.map((l, i) => {
          const on = selected === `l${l.id}`
          const dead = off(l.a) || off(l.b)
          return (
            <g key={l.id}>
              {on && <path d={drawn.paths[i]} fill="none" stroke="var(--focus)" strokeOpacity={0.3} strokeWidth={12 * z} />}
              <path d={drawn.paths[i]} fill="none" strokeLinejoin="round" strokeLinecap="round" stroke={on ? 'var(--focus)' : dead ? 'var(--bad)' : 'var(--map-wire)'} strokeWidth={(on ? 3 : 2) * z} strokeDasharray={dead ? `${2 * z} ${7 * z}` : undefined} />
            </g>
          )
        })}
        {/* Wider than the line, so it is easy to hit. The side panel has the same lines for the keyboard. */}
        {onLine && drawn.known.map((l, i) => <path key={l.id} d={drawn.paths[i]} fill="none" stroke="transparent" strokeWidth={22} style={{ pointerEvents: 'stroke', cursor: 'pointer' }} onClick={() => onLine(l.id)} />)}
      </svg>
      {nodes.map((n, i) => {
        const { x, y, a, b } = drawn.boxes[i]
        const on = selected === `n${n.device_id}`
        const Tag = nodeProps ? 'button' : 'div'
        return (
          <Tag key={n.device_id} title={n.name} className="absolute block p-0 select-none" style={{ left: x - a, top: y - b, width: 2 * a, height: 2 * b }} {...(nodeProps && { type: 'button', 'aria-pressed': on, ...nodeProps(n) })}>
            <NodeFace node={n} z={z} selected={on} pulse={pulse} now={now} />
          </Tag>
        )
      })}
    </div>
  )
}
