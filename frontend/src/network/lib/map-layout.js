// Places the network map. Pure functions, so they can be tested without a browser.
export const NODE = { w: 164, h: 48 }
const GAP = { x: 88, y: 26 }
const SMALL = { w: 150, h: 34, gap: 8 }
const GROUP = { w: 214, h: 58, gap: 18, pad: 12, head: 40 }

const ROLE_COLUMN = { bng: 0, cgnat: 0, core: 1, borda: 2 }

/** Columns that follow the direction of the paths. Contradictory hops are ignored instead of looping. */
export function pathColumns(paths) {
  const next = new Map()
  const reaches = (from, to, seen = new Set()) => {
    if (from === to) return true
    if (seen.has(from)) return false
    seen.add(from)
    return [...(next.get(from) ?? [])].some((n) => reaches(n, to, seen))
  }
  const ids = []
  for (const p of paths) {
    p.hops.forEach((h, i) => {
      const id = h.device.id
      if (!next.has(id)) {
        next.set(id, new Set())
        ids.push(id)
      }
      if (i > 0) {
        const prev = p.hops[i - 1].device.id
        if (!reaches(id, prev)) next.get(prev).add(id)
      }
    })
  }
  const column = new Map(ids.map((id) => [id, 0]))
  // Longest path: the graph has no cycles, so this settles in at most ids.length rounds.
  for (let round = 0, changed = true; changed && round <= ids.length; round++) {
    changed = false
    for (const id of ids) {
      for (const n of next.get(id)) {
        if (column.get(n) < column.get(id) + 1) {
          column.set(n, column.get(id) + 1)
          changed = true
        }
      }
    }
  }
  return { ids, column }
}

/** Free spot for a box dropped at x, y: aligned to a small grid and inside the map. */
export const snap = (n) => Math.min(20000, Math.max(-20000, Math.round(n / 8) * 8))

const touches = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

/** Devices in `positions` stay where the user put them. The others are placed around them. */
export function layoutMap({ devices, paths, sites, positions = [] }, expanded) {
  const nodes = new Map()
  const byId = new Map(devices.map((d) => [d.id, d]))
  const fixed = new Map(positions.filter((p) => byId.has(p.device_id)).map((p) => [p.device_id, { x: p.x, y: p.y, ...NODE }]))
  const obstacle = (box) => [...fixed.values()].find((f) => touches(f, box))
  let { ids, column } = pathColumns(paths)
  ids = ids.filter((id) => byId.has(id))
  if (!ids.length) {
    // Nothing drawn yet: show the backbone by role.
    const main = devices.filter((d) => d.role in ROLE_COLUMN)
    ids = main.map((d) => d.id)
    column = new Map(main.map((d) => [d.id, ROLE_COLUMN[d.role]]))
  }
  const taken = new Set()
  const row = new Map()
  const slot = (id, r) => ({ x: column.get(id) * (NODE.w + GAP.x), y: r * (NODE.h + GAP.y), ...NODE })
  const place = (id, wanted) => {
    let r = wanted
    // A fixed device keeps its automatic slot reserved, so the others do not move when it is dragged.
    while (taken.has(`${column.get(id)}:${r}`) || (!fixed.has(id) && obstacle(slot(id, r)))) r++
    taken.add(`${column.get(id)}:${r}`)
    row.set(id, r)
  }
  for (const p of paths) {
    let wanted = 0
    for (const h of p.hops) {
      const id = h.device.id
      if (!byId.has(id)) continue
      if (!row.has(id)) place(id, wanted)
      wanted = row.get(id)
    }
  }
  for (const id of ids) if (!row.has(id)) place(id, 0)

  let right = 0
  let bottom = 0
  for (const id of ids) {
    const box = slot(id, row.get(id))
    if (!fixed.has(id)) nodes.set(id, { id, ...box, device: byId.get(id) })
    right = Math.max(right, box.x + NODE.w)
    bottom = Math.max(bottom, box.y + NODE.h)
  }
  for (const [id, box] of fixed) nodes.set(id, { id, ...box, device: byId.get(id), fixed: true })

  // The rest, grouped by site.
  const groups = []
  const width = Math.max(right, 4 * (GROUP.w + GROUP.gap) - GROUP.gap)
  let x = 0
  let y = bottom ? bottom + 72 : 0
  let line = 0
  for (const s of [...sites, { id: null, name: 'Sem local' }]) {
    const list = devices.filter((d) => (d.site_id ?? null) === s.id && !nodes.has(d.id))
    if (!list.length) continue
    const open = expanded.has(s.id)
    const cols = open ? Math.min(list.length, Math.max(1, Math.floor((width - 2 * GROUP.pad + SMALL.gap) / (SMALL.w + SMALL.gap)))) : 0
    const w = open ? Math.max(GROUP.w, cols * (SMALL.w + SMALL.gap) - SMALL.gap + 2 * GROUP.pad) : GROUP.w
    const h = open ? GROUP.head + Math.ceil(list.length / cols) * (SMALL.h + SMALL.gap) - SMALL.gap + GROUP.pad : GROUP.h
    for (;;) {
      if (x > 0 && x + w > width) {
        x = 0
        y += line + GROUP.gap
        line = 0
      }
      const hit = obstacle({ x, y, w, h })
      if (!hit) break
      x = hit.x + hit.w + GROUP.gap
      // Nothing fits beside it on this line: go below the device.
      if (x + w > width) line = Math.max(line, hit.y + hit.h - y)
    }
    groups.push({ key: s.id ?? 'sem', site: s, x, y, w, h, open, devices: list })
    if (open) {
      list.forEach((d, i) => {
        nodes.set(d.id, { id: d.id, small: true, device: d, x: x + GROUP.pad + (i % cols) * (SMALL.w + SMALL.gap), y: y + GROUP.head + Math.floor(i / cols) * (SMALL.h + SMALL.gap), w: SMALL.w, h: SMALL.h })
      })
    }
    x += w + GROUP.gap
    line = Math.max(line, h)
    right = Math.max(right, x - GROUP.gap)
    bottom = Math.max(bottom, y + h)
  }
  const left = Math.min(0, ...[...fixed.values()].map((f) => f.x))
  const top = Math.min(0, ...[...fixed.values()].map((f) => f.y))
  for (const f of fixed.values()) {
    right = Math.max(right, f.x + f.w)
    bottom = Math.max(bottom, f.y + f.h)
  }
  return { nodes, groups, left, top, width: right - left, height: bottom - top }
}

/** One line per pair of boxes on screen. Links hidden inside a closed site are summed up. */
export function layoutEdges({ links, paths }, { nodes, groups }) {
  const box = new Map()
  for (const n of nodes.values()) box.set(n.id, n)
  for (const g of groups) if (!g.open) for (const d of g.devices) box.set(d.id, g)
  const pathPairs = new Map()
  const pair = (a, b) => (a < b ? `${a}-${b}` : `${b}-${a}`)
  for (const p of paths) {
    p.hops.forEach((h, i) => {
      if (!i) return
      const k = pair(p.hops[i - 1].device.id, h.device.id)
      if (!pathPairs.has(k)) pathPairs.set(k, [])
      pathPairs.get(k).push(p)
    })
  }
  const edges = new Map()
  const add = (a, b, link, on) => {
    const from = box.get(a)
    const to = box.get(b)
    if (!from || !to || from === to) return
    const ka = from.key !== undefined ? 'g' + from.key : 'd' + from.id
    const kb = to.key !== undefined ? 'g' + to.key : 'd' + to.id
    const key = ka < kb ? `${ka}|${kb}` : `${kb}|${ka}`
    let e = edges.get(key)
    if (!e) edges.set(key, (e = { key, from, to, links: [], paths: [], confirmed: false }))
    if (link) e.links.push(link)
    if (link?.status === 'confirmada') e.confirmed = true
    for (const p of on) if (!e.paths.includes(p)) e.paths.push(p)
  }
  for (const l of links) add(l.device_a.id, l.device_b.id, l, pathPairs.get(pair(l.device_a.id, l.device_b.id)) ?? [])
  for (const [k, on] of pathPairs) {
    const [a, b] = k.split('-').map(Number)
    add(a, b, null, on) // the path is drawn even when the link was not informed
  }
  return [...edges.values()]
}

/** Curve between the facing sides of two boxes. */
export function edgePath(a, b) {
  const ca = { x: a.x + a.w / 2, y: a.y + a.h / 2 }
  const cb = { x: b.x + b.w / 2, y: b.y + b.h / 2 }
  if (a.x + a.w <= b.x || b.x + b.w <= a.x) {
    const [l, r, yl, yr] = ca.x < cb.x ? [a.x + a.w, b.x, ca.y, cb.y] : [b.x + b.w, a.x, cb.y, ca.y]
    if (Math.abs(yl - yr) < 160) {
      const m = (r - l) / 2
      return `M${l},${yl} C${l + m},${yl} ${r - m},${yr} ${r},${yr}`
    }
  }
  const [t, d] = ca.y <= cb.y ? [a, b] : [b, a]
  const x1 = t.x + t.w / 2
  const x2 = d.x + d.w / 2
  const y1 = t.y + t.h
  const m = Math.max(20, (d.y - y1) / 2)
  return `M${x1},${y1} C${x1},${y1 + m} ${x2},${d.y - m} ${x2},${d.y}`
}
