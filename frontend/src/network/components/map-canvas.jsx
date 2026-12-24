import { ChevronsDownUp, ChevronsUpDown, LayoutGrid, Maximize, Minus, Plus } from 'lucide-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { plural } from '../lib/format'
import { SEVERITIES, roleLabel } from '../lib/labels'
import { edgePath, layoutEdges, layoutMap, NODE, snap } from '../lib/map-layout'
import { cx, IconButton, SeverityIcon } from './ui'

const ARROWS = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }

const clampZoom = (k) => Math.min(2, Math.max(0.2, k))

function edgeLook(e, selectedPath) {
  const main = e.paths.some((p) => p.kind === 'principal')
  const reserve = e.paths.length > 0 && !main
  const selected = selectedPath && e.paths.some((p) => p.id === selectedPath)
  return {
    className: cx('fill-transparent', selected ? 'stroke-action' : e.paths.length ? 'stroke-ink-2' : 'stroke-line-strong', selectedPath && !selected && 'opacity-30'),
    strokeWidth: main ? 3.5 : reserve ? 2.5 : 1.25,
    strokeDasharray: reserve ? '8 6' : !e.confirmed && !e.paths.length ? '2 5' : undefined,
  }
}

export function MapCanvas({ data, selected, selectedPath, picking, onSelect, onMove, onReset, onLink, onEdge, readOnly }) {
  const [expanded, setExpanded] = useState(() => new Set())
  const [moving, setMoving] = useState(null) // device following the pointer: {id, x, y}
  const settled = useMemo(() => layoutMap(data, expanded), [data, expanded])
  // While dragging only that device moves. The others make room when it is dropped.
  const layout = useMemo(() => {
    const n = moving && settled.nodes.get(moving.id)
    if (!n) return settled
    return { ...settled, nodes: new Map(settled.nodes).set(n.id, { ...n, ...NODE, small: false, x: moving.x, y: moving.y }) }
  }, [settled, moving])
  const edges = useMemo(() => layoutEdges(data, layout), [data, layout])
  const frame = useRef(null)
  const [view, setView] = useState(null) // {x, y, k}
  const [drag, setDrag] = useState(null) // new link being drawn
  const gesture = useRef(null)
  const pointers = useRef(new Map())

  const fit = useCallback(() => {
    const r = frame.current.getBoundingClientRect()
    const pad = r.width < 600 ? 16 : 40
    const min = r.width < 600 ? 0.55 : 0.35
    const k = Math.min(1.1, Math.max(min, Math.min((r.width - 2 * pad) / settled.width, (r.height - 2 * pad) / settled.height)))
    setView({ k, x: Math.max(pad, (r.width - settled.width * k) / 2) - settled.left * k, y: Math.max(pad, (r.height - settled.height * k) / 2) - settled.top * k })
  }, [settled.width, settled.height, settled.left, settled.top])
  // Fit on open and when the paths change, but not when a site is expanded.
  const shape = data.paths.map((p) => p.hops.map((h) => h.device.id).join()).join('|')
  const fitted = useRef(null)
  useLayoutEffect(() => {
    if (fitted.current !== shape) {
      fitted.current = shape
      fit()
    }
  }, [fit, shape])

  const zoomAt = useCallback((factor, px, py) => {
    setView((v) => {
      const k = clampZoom(v.k * factor)
      return { k, x: px - ((px - v.x) * k) / v.k, y: py - ((py - v.y) * k) / v.k }
    })
  }, [])
  useEffect(() => {
    const el = frame.current
    const onWheel = (e) => {
      e.preventDefault()
      const r = el.getBoundingClientRect()
      if (e.ctrlKey || e.metaKey || !e.shiftKey) zoomAt(Math.exp(-e.deltaY * 0.0015), e.clientX - r.left, e.clientY - r.top)
      else setView((v) => ({ ...v, x: v.x - e.deltaY }))
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoomAt])
  const zoomButton = (f) => {
    const r = frame.current.getBoundingClientRect()
    zoomAt(f, r.width / 2, r.height / 2)
  }

  const toMap = (e) => {
    const r = frame.current.getBoundingClientRect()
    return { x: (e.clientX - r.left - view.x) / view.k, y: (e.clientY - r.top - view.y) / view.k }
  }
  const nodeAt = (e) => Number(document.elementFromPoint(e.clientX, e.clientY)?.closest('[data-device]')?.dataset.device) || null

  const onPointerDown = (e) => {
    if (e.button !== 0 || e.target.closest('[data-control]')) return
    pointers.current.set(e.pointerId, e)
    if (pointers.current.size === 2) {
      const [a, b] = [...pointers.current.values()]
      gesture.current = { type: 'pinch', dist: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY) }
      setDrag(null)
      setMoving(null)
      return
    }
    const device = Number(e.target.closest('[data-device]')?.dataset.device) || null
    // On touch, dragging a device moves the map: positions are set on a computer and links in the list.
    const type = !device || e.pointerType === 'touch' || picking || readOnly ? 'pan' : e.target.closest('[data-link]') ? 'link' : 'move'
    gesture.current = { type, device, x: e.clientX, y: e.clientY, view, moved: false }
    if (type === 'move') {
      const n = layout.nodes.get(device)
      const p = toMap(e)
      // A small box grows when it leaves its site: keep the pointer inside it.
      gesture.current.grab = { x: ((p.x - n.x) / n.w) * NODE.w, y: ((p.y - n.y) / n.h) * NODE.h }
    }
  }
  const onPointerMove = (e) => {
    const g = gesture.current
    if (!g || !pointers.current.has(e.pointerId)) return
    pointers.current.set(e.pointerId, e)
    if (g.type === 'pinch') {
      const [a, b] = [...pointers.current.values()]
      if (!b) return
      const dist = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY)
      const r = frame.current.getBoundingClientRect()
      zoomAt(dist / g.dist, (a.clientX + b.clientX) / 2 - r.left, (a.clientY + b.clientY) / 2 - r.top)
      g.dist = dist
      return
    }
    const dx = e.clientX - g.x
    const dy = e.clientY - g.y
    if (!g.moved && Math.hypot(dx, dy) < 5) return
    if (!g.moved) {
      g.moved = true
      frame.current.setPointerCapture?.(e.pointerId)
    }
    if (g.type === 'pan') setView({ ...g.view, x: g.view.x + dx, y: g.view.y + dy })
    else if (g.type === 'move') {
      const p = toMap(e)
      setMoving({ id: g.device, x: snap(p.x - g.grab.x), y: snap(p.y - g.grab.y) })
    } else setDrag({ from: g.device, to: toMap(e), over: nodeAt(e) })
  }
  const onPointerUp = (e) => {
    pointers.current.delete(e.pointerId)
    const g = gesture.current
    if (pointers.current.size) return
    gesture.current = null
    setDrag(null)
    setMoving(null)
    if (e.type === 'pointercancel') return
    if (g?.type === 'move' && moving) onMove(moving.id, { x: moving.x, y: moving.y })
    if (g?.type === 'link' && g.moved) {
      const target = nodeAt(e)
      if (target && target !== g.device) onLink(g.device, target)
    }
    if (g?.moved) {
      // The click that follows a drag must not select anything.
      const stop = (ev) => ev.stopPropagation()
      window.addEventListener('click', stop, { capture: true, once: true })
      setTimeout(() => window.removeEventListener('click', stop, { capture: true }), 0)
    }
  }
  const toggle = (id) =>
    setExpanded((s) => {
      const n = new Set(s)
      if (!n.delete(id)) n.add(id)
      return n
    })
  const allOpen = layout.groups.length > 0 && layout.groups.every((g) => g.open)
  const pathDevices = useMemo(() => new Set(data.paths.find((p) => p.id === selectedPath)?.hops.map((h) => h.device.id)), [data.paths, selectedPath])
  const from = drag && layout.nodes.get(drag.from)

  return (
    <div
      ref={frame}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
      className={cx('relative h-full touch-none overflow-hidden bg-canvas select-none', drag ? 'cursor-crosshair' : 'cursor-grab active:cursor-grabbing')}
    >
      {view && (
        <div className="absolute top-0 left-0 origin-top-left" style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})` }}>
          <svg width={Math.max(1, layout.width)} height={Math.max(1, layout.height)} className="absolute top-0 left-0 overflow-visible" aria-hidden>
            {edges.map((e) => {
              const d = edgePath(e.from, e.to)
              const single = e.links.length > 0 && e.from.key === undefined && e.to.key === undefined
              return (
                <g key={e.key}>
                  <path d={d} {...edgeLook(e, selectedPath)} />
                  {single && <path d={d} data-control strokeWidth={16} className="cursor-pointer fill-transparent stroke-transparent hover:stroke-line/60" onClick={() => onEdge(e.links)} />}
                </g>
              )
            })}
            {from && <path d={`M${from.x + from.w / 2},${from.y + from.h / 2} L${drag.to.x},${drag.to.y}`} className="stroke-action" strokeWidth={2.5} />}
          </svg>
          {layout.groups.map((g) => {
            const worst = SEVERITIES.find((s) => g.devices.some((d) => d.worst_severity === s))
            return (
              <div key={g.key} className={cx('absolute rounded-panel border border-line', g.open ? 'bg-surface-2' : 'bg-surface')} style={{ left: g.x, top: g.y, width: g.w, height: g.h }}>
                <button type="button" aria-expanded={g.open} onClick={() => toggle(g.site.id)} className={cx('flex w-full items-center gap-2 rounded-panel px-3 text-left hover:bg-surface-3', g.open ? 'h-9' : 'h-full')}>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{g.site.name}</span>
                    {!g.open && <span className="block text-xs text-ink-2">{plural(g.devices.length, 'equipamento', 'equipamentos')} · abrir</span>}
                  </span>
                  {worst && <SeverityIcon severity={worst} size={16} />}
                  {g.open ? <ChevronsDownUp size={16} className="text-ink-3" aria-hidden /> : <ChevronsUpDown size={16} className="text-ink-3" aria-hidden />}
                </button>
              </div>
            )
          })}
          {[...layout.nodes.values()].map((n) => {
            const d = n.device
            const step = picking ? picking.map((id, i) => (id === d.id ? i + 1 : 0)).filter(Boolean) : []
            return (
              <div key={n.id} data-device={d.id} style={{ left: n.x, top: n.y, width: n.w, height: n.h }} className={cx('group absolute', (moving?.id === d.id || selected === d.id) && 'z-10')}>
              <button
                type="button"
                aria-keyshortcuts={picking || readOnly ? undefined : 'ArrowUp ArrowDown ArrowLeft ArrowRight'}
                onKeyDown={(e) => {
                  const step = ARROWS[e.key]
                  if (!step || picking || readOnly) return
                  e.preventDefault()
                  const by = e.shiftKey ? 40 : 8
                  onMove(d.id, { x: snap(n.x + step[0] * by), y: snap(n.y + step[1] * by) })
                }}
                aria-pressed={picking ? step.length > 0 : selected === d.id}
                onClick={() => onSelect(d.id)}
                className={cx(
                  'flex size-full items-center gap-2 rounded-control border bg-surface px-2.5 text-left',
                  picking ? 'cursor-copy' : readOnly ? 'cursor-pointer' : moving?.id === d.id ? 'cursor-grabbing shadow-pop' : 'cursor-move',
                  step.length || selected === d.id || drag?.over === d.id ? 'border-action outline-1 outline-action' : pathDevices.has(d.id) ? 'border-action' : n.small ? 'border-line' : 'border-line-strong',
                  selectedPath && !pathDevices.has(d.id) && 'opacity-45',
                  'hover:bg-surface-2',
                )}
              >
                {step.length > 0 && <span className="tnum grid h-5 min-w-5 place-items-center rounded-full bg-action px-1 text-xs font-semibold text-on-action">{step.join(',')}</span>}
                <span className="min-w-0 flex-1">
                  <span className={cx('block truncate font-mono font-medium', n.small ? 'text-xs' : 'text-sm')}>{d.name}</span>
                  {!n.small && <span className="block text-xs text-ink-2">{roleLabel[d.role]}</span>}
                </span>
                {d.worst_severity && <SeverityIcon severity={d.worst_severity} size={n.small ? 14 : 16} />}
              </button>
              {!picking && !readOnly && (
                // Mouse shortcut. With the keyboard or on touch, links are made in the list or on the device page.
                <span
                  data-link
                  aria-hidden
                  title={`Puxe até outro equipamento para ligar ${d.name}`}
                  className={cx('absolute top-1/2 -right-3 grid size-6 -translate-y-1/2 cursor-crosshair place-items-center opacity-0 group-hover:opacity-100 pointer-coarse:hidden', (selected === d.id || drag?.from === d.id) && 'opacity-100')}
                >
                  <span className="size-3 rounded-full border-2 border-surface bg-action" />
                </span>
              )}
              </div>
            )
          })}
        </div>
      )}
      <div data-control className="absolute right-3 bottom-3 flex flex-col rounded-control border border-line bg-surface shadow-pop">
        <IconButton icon={Plus} label="Aproximar" onClick={() => zoomButton(1.3)} />
        <IconButton icon={Minus} label="Afastar" onClick={() => zoomButton(1 / 1.3)} />
        <IconButton icon={Maximize} label="Ver tudo" onClick={fit} />
        {onReset && <IconButton icon={LayoutGrid} label="Organizar automaticamente" onClick={onReset} />}
        <IconButton icon={allOpen ? ChevronsDownUp : ChevronsUpDown} label={allOpen ? 'Fechar todos os locais' : 'Abrir todos os locais'} onClick={() => setExpanded(allOpen ? new Set() : new Set(layout.groups.map((g) => g.site.id)))} />
      </div>
    </div>
  )
}
