import { describe, expect, test } from 'vitest'
import { layoutEdges, layoutMap, pathColumns } from './map-layout'

const dev = (id, extra) => ({ id, name: `d${id}`, role: 'acesso', site_id: 1, ...extra })
const path = (id, kind, ids) => ({ id, kind, hops: ids.map((d) => ({ device: { id: d } })) })

describe('map layout', () => {
  test('columns follow the longest path', () => {
    const { column } = pathColumns([path(1, 'principal', [1, 3, 5]), path(2, 'principal', [10, 7, 1, 3, 5])])
    expect([10, 7, 1, 3, 5].map((id) => column.get(id))).toEqual([0, 1, 2, 3, 4])
  })
  test('paths in opposite directions do not loop', () => {
    const { column } = pathColumns([path(1, 'principal', [1, 2, 3]), path(2, 'reserva', [3, 2, 1])])
    expect(column.get(3)).toBe(2)
  })
  test('no two boxes overlap with 300 devices, open or closed', () => {
    const devices = Array.from({ length: 300 }, (_, i) => dev(i + 1, { site_id: i % 9 ? (i % 9) : null }))
    const sites = Array.from({ length: 8 }, (_, i) => ({ id: i + 1, name: `s${i}` }))
    const data = { devices, sites, paths: [path(1, 'principal', [1, 2, 3, 4]), path(2, 'reserva', [1, 5, 6, 4])], links: [] }
    for (const open of [new Set(), new Set([null, 1, 2, 3, 4, 5, 6, 7, 8])]) {
      const l = layoutMap(data, open)
      const hidden = l.groups.filter((g) => !g.open).reduce((n, g) => n + g.devices.length, 0)
      expect(l.nodes.size + hidden).toBe(300)
      const overlap = (list) => list.some((a, i) => list.slice(i + 1).some((b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h))
      expect(overlap([...l.nodes.values()])).toBe(false)
      expect(overlap(l.groups)).toBe(false)
    }
  })
  test('a placed device stays put, leaves its site box and nothing covers it', () => {
    const devices = Array.from({ length: 60 }, (_, i) => dev(i + 1, { site_id: i % 4 || null }))
    const base = { devices, sites: [1, 2, 3].map((id) => ({ id, name: `s${id}` })), paths: [path(1, 'principal', [1, 2, 3])], links: [] }
    const auto = layoutMap(base, new Set())
    // On top of a site box, on top of a path device, far to the left, and a path device moved away.
    const positions = [
      { device_id: 20, x: auto.groups[0].x, y: auto.groups[0].y },
      { device_id: 21, x: auto.nodes.get(2).x, y: auto.nodes.get(2).y },
      { device_id: 22, x: -800, y: -400 },
      { device_id: 3, x: 1200, y: 400 },
      { device_id: 999, x: 0, y: 0 }, // deleted device
    ]
    for (const open of [new Set(), new Set([null, 1, 2, 3])]) {
      const l = layoutMap({ ...base, positions }, open)
      for (const p of positions.slice(0, 4)) expect(l.nodes.get(p.device_id)).toMatchObject({ x: p.x, y: p.y, fixed: true })
      expect(l.nodes.has(999)).toBe(false)
      expect(l.groups.flatMap((g) => g.devices.map((d) => d.id))).not.toContain(20)
      const large = [...l.nodes.values()].filter((n) => !n.small)
      const boxes = [...large, ...l.groups]
      expect(boxes.some((a, i) => boxes.slice(i + 1).some((b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h))).toBe(false)
      expect([l.left, l.top]).toEqual([-800, -400])
    }
  })
  test('dragging a path device does not move the others', () => {
    const base = { devices: [1, 2, 3, 4].map((i) => dev(i)), sites: [], paths: [path(1, 'principal', [1, 2]), path(2, 'reserva', [3, 4])], links: [] }
    const auto = layoutMap(base, new Set())
    const l = layoutMap({ ...base, positions: [{ device_id: 1, x: 900, y: 900 }] }, new Set())
    for (const id of [2, 3, 4]) expect(l.nodes.get(id)).toEqual(auto.nodes.get(id))
  })
  test('links of a closed site are summed in one line and paths show without link', () => {
    const data = { devices: [dev(1), dev(2), dev(3), dev(4)], sites: [{ id: 1, name: 'a' }], paths: [path(1, 'principal', [1, 2])], links: [3, 4].map((id) => ({ id, status: 'confirmada', device_a: { id: 1 }, device_b: { id } })) }
    const edges = layoutEdges(data, layoutMap(data, new Set()))
    expect(edges).toHaveLength(2)
    expect(edges.find((e) => e.links.length === 2)).toBeTruthy()
    expect(edges.find((e) => e.paths.length === 1).links).toHaveLength(0)
  })
})
