// Geometry of the maps drawn by people: shapes, lines with square corners and automatic placement.
// Positions come in steps of an invisible grid, so devices line up by themselves.
export const GRID = 35

// name, half width, half height and how the text sits: L beside the icon, C below it, and the
// shapes with less room at the top (T, B) or a lid (D).
export const SHAPES = {
  retangulo: ['Retângulo', 78, 28, 'L'],
  capsula: ['Cápsula', 80, 28, 'L'],
  hexagono: ['Hexágono', 86, 31, 'L'],
  losango: ['Losango', 98, 48, 'C'],
  triangulo: ['Triângulo', 92, 48, 'T'],
  circulo: ['Círculo', 56, 56, 'C'],
  seta: ['Seta', 92, 30, 'L'],
  nuvem: ['Nuvem', 84, 38, 'B'],
  cilindro: ['Cilindro', 78, 36, 'D'],
  escudo: ['Escudo', 66, 46, 'C'],
}

const round = (n) => Math.round(n * 100) / 100
/** Turns "M -0.5 1" into a path where x is relative to a and y to b. */
const scaled = (a, b, parts) => {
  let n = 0
  return parts.map((v) => (typeof v === 'number' ? round(v * (n++ % 2 ? b : a)) : v)).join(' ')
}

/** SVG path of a shape centered at 0,0 with half width a and half height b. */
export function outline(shape, a, b) {
  const c = b * 0.62
  const t = b * 0.26
  const e = Math.min(a, b) * 0.4
  switch (shape) {
    case 'capsula':
      return `M${-a + b} ${-b}H${a - b}A${b} ${b} 0 0 1 ${a - b} ${b}H${-a + b}A${b} ${b} 0 0 1 ${-a + b} ${-b}Z`
    case 'hexagono':
      return `M${-a + c} ${-b}H${a - c}L${a} 0L${a - c} ${b}H${-a + c}L${-a} 0Z`
    case 'losango':
      return `M0 ${-b}L${a} 0L0 ${b}L${-a} 0Z`
    case 'triangulo':
      return `M0 ${-b}L${a} ${b}H${-a}Z`
    case 'circulo':
      return `M${-a} 0A${a} ${b} 0 0 1 ${a} 0A${a} ${b} 0 0 1 ${-a} 0Z`
    case 'seta':
      return `M${-a} ${-b}H${a - c * 1.3}L${a} 0L${a - c * 1.3} ${b}H${-a}L${-a + c * 0.7} 0Z`
    case 'nuvem':
      return scaled(a, b, ['M', -0.66, 1, 'C', -1.1, 1, -1.12, 0.02, -0.7, -0.06, 'C', -0.72, -0.78, -0.24, -1.02, -0.02, -0.64, 'C', 0.18, -1.18, 0.76, -0.94, 0.68, -0.14, 'C', 1.12, -0.04, 1.1, 1, 0.66, 1, 'Z'])
    case 'cilindro':
      return `M${-a} ${-b + t}A${a} ${t} 0 0 1 ${a} ${-b + t}V${b - t}A${a} ${t} 0 0 1 ${-a} ${b - t}ZM${a} ${-b + t}A${a} ${t} 0 0 1 ${-a} ${-b + t}`
    case 'escudo':
      return scaled(a, b, ['M', 0, -1, 'C', 0.4, -0.78, 0.7, -0.74, 1, -0.74, 'L', 1, -0.05, 'C', 1, 0.55, 0.5, 0.85, 0, 1, 'C', -0.5, 0.85, -1, 0.55, -1, -0.05, 'L', -1, -0.74, 'C', -0.7, -0.74, -0.4, -0.78, 0, -1, 'Z'])
    default:
      return `M${-a + e} ${-b}H${a - e}Q${a} ${-b} ${a} ${-b + e}V${b - e}Q${a} ${b} ${a - e} ${b}H${-a + e}Q${-a} ${b} ${-a} ${b - e}V${-b + e}Q${-a} ${-b} ${-a + e} ${-b}Z`
  }
}

const size = (shape) => SHAPES[shape] ?? SHAPES.retangulo

/** Whether a device fits at x,y (in steps) without touching the others. */
export function fits(nodes, id, shape, x, y) {
  const [, a, b] = size(shape)
  return nodes.every((n) => {
    if (n.device_id === id) return true
    const [, c, d] = size(n.shape)
    return Math.abs(n.x - x) * GRID >= a + c + 12 || Math.abs(n.y - y) * GRID >= b + d + 28
  })
}

/** First free place, from the top left. */
export function freeSpot(nodes, shape = 'retangulo') {
  for (let y = 2; ; y += 4) for (let x = 3; x <= 23; x += 5) if (fits(nodes, 0, shape, x, y)) return { x, y }
}

/**
 * Lines made of straight pieces with corners of 90 degrees. Each one leaves from its own point of
 * the device, avoids the other devices and does not run over another line.
 * nodes: [{x, y, a, b}] in pixels, with half sizes. lines: [[from, to]] as indexes.
 */
export function routes(nodes, lines, z = 1) {
  const gap = GRID * z
  const lane = 84 * z
  const [hw, hh] = [78 * z, 28 * z]
  // Where each line touches the top or the bottom of its two devices.
  const shift = lines.map(() => [0, 0])
  const sides = new Map()
  lines.forEach(([a, b], i) => {
    if (nodes[a].y === nodes[b].y) return
    const down = nodes[a].y < nodes[b].y
    for (const [n, other, side, end] of [[a, b, down ? 'b' : 't', 0], [b, a, down ? 't' : 'b', 1]]) {
      const key = n + side
      if (!sides.has(key)) sides.set(key, [])
      sides.get(key).push({ i, end, n, x: nodes[other].x, same: nodes[other].x === nodes[n].x })
    }
  })
  for (const list of sides.values()) {
    list.sort((p, q) => p.x - q.x || p.i - q.i)
    const straight = list.findIndex((p) => p.same)
    const center = straight < 0 ? (list.length - 1) / 2 : straight
    // With many lines they come closer, so all of them still touch the device.
    const step = Math.min(gap, (nodes[list[0].n].a * 1.5) / Math.max(1, list.length - 1))
    list.forEach((p, j) => (shift[p.i][p.end] = (j - center) * step))
  }

  const pieces = (q) => q.slice(1).map((b, i) => [Math.min(q[i][0], b[0]), Math.min(q[i][1], b[1]), Math.max(q[i][0], b[0]), Math.max(q[i][1], b[1])])
  const taken = []
  return lines.map(([a, b], i) => {
    const A = nodes[a]
    const B = nodes[b]
    const options = []
    if (A.y === B.y) {
      options.push([[A.x, A.y], [B.x, B.y]])
      // A second cable leaves from the side that faces the other device, away from the lines of the middle.
      const s = A.x < B.x ? 1 : -1
      for (const d of [-0.4, 0.4, -0.7, 0.7, -1, 1]) {
        const y = A.y + Math.sign(d) * (Math.max(A.b, B.b) + Math.abs(d) * lane * 0.6)
        for (const side of [0.55, 0.75, 0.35]) options.push([[A.x + s * A.a * side, A.y], [A.x + s * A.a * side, y], [B.x - s * B.a * side, y], [B.x - s * B.a * side, B.y]])
      }
    } else {
      const s = A.y < B.y ? 1 : -1
      const x1 = A.x + shift[i][0]
      const x2 = B.x + shift[i][1]
      const middle = (A.y + B.y) / 2
      if (x1 === x2) options.push([[x1, A.y], [x2, B.y]])
      else for (const d of [0, -0.6, 0.6, -1.2, 1.2, -1.8, 1.8, -2.4, 2.4]) options.push([[x1, A.y], [x1, middle + (d * lane) / 5], [x2, middle + (d * lane) / 5], [x2, B.y]])
      for (const x of [(A.x + B.x) / 2, A.x - hw * 1.35, A.x + hw * 1.35, B.x - hw * 1.35, B.x + hw * 1.35]) {
        for (const d of [0.5, 0.3, 0.7]) {
          const y1 = A.y + s * (hh + lane * d)
          const y2 = B.y - s * (hh + lane * d)
          options.push([[x1, A.y], [x1, y1], [x, y1], [x, y2], [x2, y2], [x2, B.y]])
        }
      }
    }
    let best = options[0]
    let least = Infinity
    options.forEach((q, k) => {
      let cost = k * 0.5 + q.length * 8
      for (const [l, t, r, d] of pieces(q)) {
        cost += (r - l + d - t) * 0.01
        if (l < hw / 2 || t < 0) cost += 400
        // Running along the border of its own device would look like part of it.
        if (t === d && q.length > 2 && [A, B].some((n) => Math.abs(t - n.y) < n.b + lane / 8 && r > n.x - n.a && l < n.x + n.a)) cost += 250
        nodes.forEach((n, j) => {
          if (j !== a && j !== b && r > n.x - n.a - 3 && l < n.x + n.a + 3 && d > n.y - n.b - 3 && t < n.y + n.b + 3) cost += 1000
        })
        for (const [tl, tt, tr, td] of taken) {
          const flat = t === d
          if (flat === (tt === td)) {
            const apart = flat ? Math.abs(t - tt) : Math.abs(l - tl)
            const beside = flat ? r > tl && l < tr : d > tt && t < td
            if (beside && apart < lane / 6) cost += apart < lane / 14 ? 300 : 60
          } else if (r > tl && l < tr && d > tt && t < td) cost += 40
        }
      }
      if (cost < least) {
        least = cost
        best = q
      }
    })
    taken.push(...pieces(best))
    return best
  })
}

export const pathOf = (points) => 'M' + points.map((p) => p.map(round).join(' ')).join('L')

const neighbors = (nodes, lines) => {
  const next = new Map(nodes.map((n) => [n.device_id, []]))
  for (const l of lines) {
    next.get(l.a)?.push(l.b)
    next.get(l.b)?.push(l.a)
  }
  return next
}

/** How many steps each device is from the top of its part of the map. The server uses the same tops. */
export function depths(nodes, lines) {
  const next = neighbors(nodes, lines)
  const byId = new Map(nodes.map((n) => [n.device_id, n]))
  const depth = new Map()
  const parts = []
  const seen = new Set()
  for (const n of nodes) {
    if (seen.has(n.device_id)) continue
    const part = [n.device_id]
    seen.add(n.device_id)
    for (let i = 0; i < part.length; i++) for (const o of next.get(part[i])) if (!seen.has(o)) { seen.add(o); part.push(o) }
    const marked = part.filter((id) => byId.get(id).root)
    const top = Math.min(...part.map((id) => byId.get(id).y))
    const queue = marked.length ? marked : part.filter((id) => byId.get(id).y === top)
    queue.forEach((id) => depth.set(id, 0))
    for (let i = 0; i < queue.length; i++) for (const o of next.get(queue[i])) if (!depth.has(o)) { depth.set(o, depth.get(queue[i]) + 1); queue.push(o) }
    parts.push(part)
  }
  return { depth, parts, next }
}

/** Keeps the order and the minimum distance, as close as possible to where each one wants to be. */
function spread(wanted, gap) {
  const blocks = []
  wanted.forEach((w, i) => {
    blocks.push({ sum: w - i * gap, n: 1 })
    while (blocks.length > 1 && blocks.at(-2).sum / blocks.at(-2).n >= blocks.at(-1).sum / blocks.at(-1).n) {
      const last = blocks.pop()
      blocks.at(-1).sum += last.sum
      blocks.at(-1).n += last.n
    }
  })
  return blocks.flatMap((b) => Array(b.n).fill(b.sum / b.n)).map((v, i) => v + i * gap)
}

const ROW = 12 // devices side by side, before another row

/** Places every device by its distance from the top, centered with the ones it is connected to. */
export function organize(nodes, lines) {
  if (nodes.length === 0) return []
  const wide = Math.max(5, Math.ceil((2 * Math.max(...nodes.map((n) => size(n.shape)[1])) + 12) / GRID))
  const tall = Math.max(4, Math.ceil((2 * Math.max(...nodes.map((n) => size(n.shape)[2])) + 28) / GRID) + 1)
  const old = new Map(nodes.map((n) => [n.device_id, n]))
  const { depth, parts, next } = depths(nodes, lines)
  const out = []
  let left = 0
  let bottom = 0
  for (const part of parts.filter((p) => p.length > 1).sort((p, q) => q.length - p.length)) {
    const rows = []
    for (const id of [...part].sort((p, q) => depth.get(p) - depth.get(q) || old.get(p).x - old.get(q).x)) {
      const row = rows.at(-1)
      if (row && row.length < ROW && depth.get(row[0]) === depth.get(id)) row.push(id)
      else rows.push([id])
    }
    const x = new Map()
    const rowOf = new Map(rows.flatMap((r, i) => r.map((id) => [id, i])))
    rows.forEach((r) => r.forEach((id, i) => x.set(id, (i - (r.length - 1) / 2) * wide)))
    for (let turn = 0; turn < 8; turn++) {
      const down = turn % 2 === 0
      const order = rows.map((_, i) => i)
      for (const i of down ? order : order.reverse()) {
        const want = (id) => {
          const near = next.get(id).filter((o) => (down ? rowOf.get(o) < i : rowOf.get(o) > i))
          return near.length ? near.reduce((s, o) => s + x.get(o), 0) / near.length : x.get(id)
        }
        const wanted = rows[i].map((id) => [id, want(id)]).sort((p, q) => p[1] - q[1])
        rows[i] = wanted.map(([id]) => id)
        spread(wanted.map(([, w]) => w), wide).forEach((v, j) => x.set(rows[i][j], v))
      }
    }
    const min = Math.min(...x.values())
    rows.forEach((r, i) => {
      let last = -Infinity
      for (const id of r) {
        last = Math.max(Math.round(left + x.get(id) - min), last + wide)
        out.push({ device_id: id, x: last + 3, y: 2 + i * tall })
      }
    })
    left = Math.max(...out.map((n) => n.x)) - 3 + wide + 1
    bottom = Math.max(bottom, rows.length * tall)
  }
  // The ones without lines stay together, below.
  parts.filter((p) => p.length === 1).forEach(([id], i) => out.push({ device_id: id, x: 3 + (i % 8) * wide, y: 2 + bottom + Math.floor(i / 8) * tall }))
  return out.map((n) => ({ ...n, x: Math.min(400, n.x), y: Math.min(400, n.y) }))
}
