import { describe, expect, it } from 'vitest'
import { byHour, fmtBits, fmtSensor, nearest, runs, ticks } from './chart'

const text = (s) => s.replace(/\s/g, ' ')

describe('charts', () => {
  it('writes traffic in the unit that people read', () => {
    expect([0, 999, 1500, 12_340_000, 999_700_000, 1_234_000_000, null].map((v) => text(fmtBits(v)))).toEqual(['0 b/s', '999 b/s', '1,5 kb/s', '12,3 Mb/s', '1 Gb/s', '1,2 Gb/s', 'sem dado'])
    expect(text(fmtSensor('optica_rx', -18.25))).toBe('-18,25 dBm')
    expect(fmtSensor('cpu', 8)).toBe('8%')
  })
  it('covers the values with round numbers', () => {
    expect(ticks(0, 870, { min: 0 })).toEqual([0, 250, 500, 750, 1000])
    expect(ticks(3, 9, { min: 0, max: 100 })).toEqual([0, 25, 50, 75, 100])
    const signal = ticks(-61, -60, { room: 10 })
    expect(signal[0]).toBeLessThanOrEqual(-65)
    expect(signal.at(-1)).toBeGreaterThanOrEqual(-56)
    expect(ticks(0, 0, { min: 0 }).length).toBeGreaterThan(1)
  })
  it('does not draw what nobody measured', () => {
    const points = [[0, 1, 1, 1], [60, 1, 1, 1], [3600, 2, 2, 2]]
    expect(runs(points, 60).map((r) => r.length)).toEqual([2, 1])
    expect(nearest(points, 70, 60)[0]).toBe(60)
    expect(nearest(points, 1800, 60)).toBeNull()
    expect(nearest([], 5, 60)).toBeNull()
  })
  it('finds the busiest hour only with a whole day', () => {
    const now = new Date(2027, 0, 2, 23, 30)
    const at = (h) => new Date(2027, 0, 2, h).getTime() / 1000
    const day = Array.from({ length: 24 }, (_, h) => [at(h), 0, h === 21 ? 90 : 10, 99])
    expect(byHour([day], now).peak).toBe(21)
    expect(byHour([day.slice(0, 5)], now).peak).toBeNull()
    expect(byHour([day], now).days[6].hours[21]).toBe(90)
  })
})
