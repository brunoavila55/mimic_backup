import { describe, expect, it } from 'vitest'
import { depths, fits, freeSpot, GRID, organize, outline, routes, SHAPES } from './topology'

const node = (device_id, x, y, shape = 'retangulo') => ({ device_id, x, y, shape })
const line = (a, b) => ({ a, b })
const box = (n) => ({ x: n.x * GRID, y: n.y * GRID, a: SHAPES[n.shape][1], b: SHAPES[n.shape][2] })

describe('topology', () => {
  it('draws every shape with valid numbers', () => {
    for (const s of Object.keys(SHAPES)) expect(outline(s, 40, 20)).toMatch(/^M[-\d. MLHVCQAZ]+Z?[^NaN]*$/)
  })

  it('makes lines only with corners of 90 degrees, and around other devices', () => {
    const nodes = [node(1, 10, 2), node(2, 3, 6), node(3, 10, 6), node(4, 17, 6), node(5, 10, 10), node(6, 17, 10)].map(box)
    const lines = [[0, 1], [0, 2], [0, 3], [0, 4], [1, 4], [4, 5], [1, 3]]
    const all = routes(nodes, lines)
    all.forEach((points, i) => {
      points.slice(1).forEach((p, j) => expect(p[0] === points[j][0] || p[1] === points[j][1]).toBe(true))
      for (const [j, n] of nodes.entries()) {
        if (lines[i].includes(j)) continue
        points.slice(1).forEach((p, k) => {
          const q = points[k]
          const over = Math.max(p[0], q[0]) > n.x - n.a && Math.min(p[0], q[0]) < n.x + n.a && Math.max(p[1], q[1]) > n.y - n.b && Math.min(p[1], q[1]) < n.y + n.b
          expect(over, `line ${i} over device ${j}`).toBe(false)
        })
      }
    })
    // Two cables between the same devices do not become one.
    const [p, q] = routes(nodes, [[0, 2], [0, 2]])
    expect(p).not.toEqual(q)
  })

  it('finds free places', () => {
    const nodes = [node(1, 3, 2)]
    expect(fits(nodes, 1, 'retangulo', 3, 2)).toBe(true)
    expect(fits(nodes, 2, 'retangulo', 7, 2)).toBe(false)
    expect(freeSpot(nodes)).toEqual({ x: 8, y: 2 })
  })

  it('measures from the top, or from the chosen one', () => {
    const nodes = [node(1, 5, 1), node(2, 5, 5), node(3, 5, 9), node(4, 20, 9)]
    const lines = [line(1, 2), line(2, 3)]
    expect(Object.fromEntries(depths(nodes, lines).depth)).toEqual({ 1: 0, 2: 1, 3: 2, 4: 0 })
    nodes[2].root = true
    expect(Object.fromEntries(depths(nodes, lines).depth)).toEqual({ 3: 0, 2: 1, 1: 2, 4: 0 })
  })

  it('organizes without overlaps and centers the top', () => {
    const nodes = [node(1, 9, 1, 'losango'), ...Array.from({ length: 30 }, (_, i) => node(i + 2, i, 9))]
    const lines = Array.from({ length: 25 }, (_, i) => line(1, i + 2))
    const placed = organize(nodes, lines).map((p) => ({ ...nodes.find((n) => n.device_id === p.device_id), ...p }))
    expect(placed).toHaveLength(31)
    for (const n of placed) expect(fits(placed, n.device_id, n.shape, n.x, n.y), `device ${n.device_id}`).toBe(true)
    const three = organize([node(1, 5, 1), node(2, 1, 5), node(3, 9, 5), node(4, 5, 5)], [line(1, 2), line(1, 3), line(1, 4)])
    const at = (id) => three.find((n) => n.device_id === id)
    expect(at(1).x).toBe(at(4).x)
    expect(at(1).x - at(2).x).toBe(at(3).x - at(1).x)
  })
})
