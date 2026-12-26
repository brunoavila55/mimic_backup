import { describe, expect, test } from 'vitest'
import { countAddresses, formatAddr, freeBlockAt, freeRuns, parseRange, spaceOf } from './ip-space'

const src = (address, extra) => ({ device_id: 1, device: 'borda', backup_id: 1, line: 10, address, port: 'eth0', ...extra })
const entry = (block, kind, extra) => ({ block, kind, name: '', by_llm: false, sources: [], ...extra })
const view = (prefix, extra) => ({ prefix, name: '', ipv4: !prefix.includes(':'), used_percent: 0, truncated: false, size: 32, blocks: [], free: [], entries: [], ...extra })
const cellsOf = (space) => space.groups.flatMap((g) => g.cells)
const cellAt = (space, prefix) => cellsOf(space).find((c) => c.prefix === prefix)

describe('parseRange and formatAddr', () => {
  test('reads an IP, a prefix and a range', () => {
    expect(parseRange('192.0.2.5')).toEqual({ from: 0xc0000205n, to: 0xc0000205n, v6: false })
    expect(parseRange('192.0.2.5/24')).toEqual({ from: 0xc0000200n, to: 0xc00002ffn, v6: false })
    expect(parseRange('192.0.2.10 a 192.0.2.20')).toEqual({ from: 0xc000020an, to: 0xc0000214n, v6: false })
    expect(parseRange('2001:db8::1')).toMatchObject({ v6: true, from: parseRange('2001:db8::1').to })
    expect(parseRange('nope')).toBeNull()
    expect(parseRange('192.0.2.20 a 192.0.2.10')).toBeNull()
  })
  test('compresses IPv6 as in RFC 5952', () => {
    expect(formatAddr(parseRange('2001:db8::1').from, true)).toBe('2001:db8::1')
    expect(formatAddr(parseRange('2001:db8:0:0:1:0:0:1').from, true)).toBe('2001:db8::1:0:0:1')
    expect(formatAddr(0n, true)).toBe('::')
    expect(formatAddr(1n, true)).toBe('::1')
    expect(formatAddr(0xc0000205n, false)).toBe('192.0.2.5')
  })
  test('counts every address of the prefix', () => {
    expect(countAddresses('192.0.2.0/24')).toBe(256n)
    expect(countAddresses('192.0.2.1/32')).toBe(1n)
    expect(countAddresses('2001:db8::/120')).toBe(256n)
    expect(countAddresses('bad')).toBeNull()
  })
})

describe('spaceOf', () => {
  test('a /24 is one group of 256 addresses', () => {
    const space = spaceOf(view('192.0.2.0/24', {
      free: ['192.0.2.128/25'],
      entries: [
        entry('192.0.2.1/32', 'interface', { sources: [src('192.0.2.1/24')] }),
        entry('192.0.2.0/32', 'especial', { name: 'Endereço da rede' }),
        entry('192.0.2.255/32', 'especial', { name: 'Broadcast' }),
      ],
    }))
    expect(space).toMatchObject({ mode: 'ip', bits: 32 })
    expect(space.groups).toHaveLength(1)
    expect(space.groups[0].prefix).toBe('192.0.2.0/24')
    expect(space.groups[0].cells).toHaveLength(256)
    expect(cellAt(space, '192.0.2.1/32')).toMatchObject({ label: '1', state: 'interface', host: src('192.0.2.1/24'), freePercent: 0 })
    expect(cellAt(space, '192.0.2.0/32')).toMatchObject({ label: '0', state: 'especial' })
    expect(cellAt(space, '192.0.2.200/32')).toMatchObject({ label: '200', state: 'livre', entry: null, freePercent: 100 })
    expect(cellAt(space, '192.0.2.10/32').state).toBe('desconhecido')
    expect(space.counts.livre).toBe(128)
  })

  test('a /22 is four /24 groups', () => {
    const space = spaceOf(view('198.51.100.0/22', { free: ['198.51.100.0/22'] }))
    expect(space.mode).toBe('ip')
    expect(space.groups.map((g) => g.prefix)).toEqual(['198.51.100.0/24', '198.51.101.0/24', '198.51.102.0/24', '198.51.103.0/24'])
    expect(cellsOf(space)).toHaveLength(1024)
    expect(space.counts).toEqual({ livre: 1024 })
    expect(cellAt(space, '198.51.101.5/32').label).toBe('5')
  })

  test('a /30 and a /32 stay in one group', () => {
    const link = spaceOf(view('192.0.2.8/30', {
      free: ['192.0.2.9/32', '192.0.2.10/32'],
      entries: [entry('192.0.2.8/32', 'especial'), entry('192.0.2.11/32', 'especial')],
    }))
    expect(link.groups).toHaveLength(1)
    expect(cellsOf(link).map((c) => [c.label, c.state])).toEqual([['8', 'especial'], ['9', 'livre'], ['10', 'livre'], ['11', 'especial']])
    const host = spaceOf(view('192.0.2.5/32', { entries: [entry('192.0.2.5/32', 'reserva', { name: 'loopback' })] }))
    expect(cellsOf(host)).toHaveLength(1)
    expect(cellsOf(host)[0]).toMatchObject({ prefix: '192.0.2.5/32', label: '5', state: 'reserva' })
  })

  test('a /16 is one group of /24 blocks', () => {
    const space = spaceOf(view('10.0.0.0/16', {
      free: ['10.0.0.0/17'],
      entries: [entry('10.0.128.0/24', 'rota'), entry('10.0.129.0/25', 'pool'), entry('10.0.130.0/25', 'pool'), entry('10.0.130.128/25', 'rota')],
    }))
    expect(space).toMatchObject({ mode: 'bloco', bits: 24 })
    expect(space.groups).toHaveLength(1)
    expect(space.groups[0].cells).toHaveLength(256)
    expect(cellAt(space, '10.0.4.0/24')).toMatchObject({ label: '10.0.4.0', state: 'livre', freePercent: 100 })
    expect(cellAt(space, '10.0.128.0/24')).toMatchObject({ state: 'rota', entry: expect.objectContaining({ kind: 'rota' }), freePercent: 0 })
    expect(cellAt(space, '10.0.129.0/24')).toMatchObject({ state: 'desconhecido', freePercent: 0 })
    expect(cellAt(space, '10.0.130.0/24')).toMatchObject({ state: 'pool', entry: null })
    expect(cellAt(space, '10.0.200.0/24').state).toBe('desconhecido')
    const half = spaceOf(view('10.0.0.0/16', { free: ['10.0.4.0/25'], entries: [entry('10.0.4.128/25', 'reserva')] }))
    expect(cellAt(half, '10.0.4.0/24').state).toBe('parcial')
    expect(cellAt(half, '10.0.4.0/24').freePercent).toBe(50)
    expect(cellAt(half, '10.0.4.0/24').freePercent).toBeGreaterThan(0)
    expect(cellAt(half, '10.0.4.0/24').freePercent).toBeLessThan(100)
    const thin = spaceOf(view('10.0.0.0/16', { free: ['10.0.8.1/32'] }))
    expect(cellAt(thin, '10.0.8.0/24').state).toBe('parcial')
    expect(cellAt(thin, '10.0.8.0/24').freePercent).toBeGreaterThan(0)
    expect(cellAt(thin, '10.0.8.0/24').freePercent).toBeLessThan(1)
  })

  test('ranges written as "a a b" occupy those addresses', () => {
    const space = spaceOf(view('192.0.2.0/24', {
      free: ['192.0.2.0/29', '192.0.2.21/32'],
      entries: [entry('192.0.2.10 a 192.0.2.20', 'pool', { name: 'dhcp' })],
    }))
    expect(cellAt(space, '192.0.2.10/32')).toMatchObject({ state: 'pool', entry: expect.objectContaining({ block: '192.0.2.10 a 192.0.2.20' }) })
    expect(cellAt(space, '192.0.2.20/32').state).toBe('pool')
    expect(cellAt(space, '192.0.2.21/32').state).toBe('livre')
    expect(cellAt(space, '192.0.2.7/32').state).toBe('livre')
    expect(cellAt(space, '192.0.2.9/32').state).toBe('desconhecido')
  })

  test('IPv6 uses a grid only when it fits', () => {
    expect(spaceOf(view('2001:db8::/64'))).toBeNull()
    expect(spaceOf(view('2001:db8::/80'))).toBeNull()
    const small = spaceOf(view('2001:db8::/120', {
      free: ['2001:db8::80/121'],
      entries: [entry('2001:db8::1/128', 'interface', { sources: [src('2001:db8::1/120')] })],
    }))
    expect(small).toMatchObject({ mode: 'ip', bits: 128 })
    expect(cellsOf(small)).toHaveLength(256)
    expect(cellAt(small, '2001:db8::1/128')).toMatchObject({ label: '2001:db8::1', state: 'interface' })
    expect(cellAt(small, '2001:db8::80/128').state).toBe('livre')
    const wide = spaceOf(view('2001:db8::/32', { free: ['2001:db8::/33'] }))
    expect(wide).toMatchObject({ mode: 'bloco', bits: 40 })
    expect(wide.groups).toHaveLength(1)
    expect(wide.groups[0].cells).toHaveLength(256)
    expect(wide.groups[0].cells[0].label).toBe('2001:db8::')
    expect(wide.counts.livre).toBe(128)
  })

  test('an aggregate never occupies a cell', () => {
    const space = spaceOf(view('192.0.2.0/24', {
      free: ['192.0.2.0/24'],
      entries: [entry('192.0.2.0/24', 'agregado')],
    }))
    expect(space.counts).toEqual({ livre: 256 })
    expect(cellAt(space, '192.0.2.1/32').entry).toBeNull()
    const hidden = spaceOf(view('192.0.2.0/24', { entries: [entry('192.0.2.0/25', 'agregado')] }))
    expect(cellAt(hidden, '192.0.2.1/32').state).toBe('desconhecido')
  })

  test('the configured IP is an interface, the rest of the subnet is a subnet', () => {
    const space = spaceOf(view('192.0.2.0/24', {
      entries: [entry('192.0.2.0/24', 'interface', { sources: [src('192.0.2.1/24')] })],
    }))
    expect(cellAt(space, '192.0.2.1/32')).toMatchObject({ state: 'interface', host: expect.objectContaining({ address: '192.0.2.1/24' }) })
    expect(cellAt(space, '192.0.2.2/32')).toMatchObject({ state: 'subrede', host: null, entry: expect.objectContaining({ kind: 'interface' }) })
    expect(cellAt(space, '192.0.2.1/32').state).not.toBe('livre')
  })

  test('cut lists never mark as free what the server did not say', () => {
    const free = Array.from({ length: 2000 }, (_, i) => `10.0.${Math.floor(i / 256)}.${i % 256}/32`)
    const space = spaceOf(view('10.0.0.0/16', { truncated: true, free, entries: Array.from({ length: 2000 }, (_, i) => entry(`10.1.${Math.floor(i / 256)}.${i % 256}/32`, 'citado')) }))
    expect(free).toHaveLength(2000)
    expect(cellAt(space, '10.0.0.0/24').state).toBe('livre')
    expect(cellAt(space, '10.0.7.0/24').state).not.toBe('livre')
    expect(cellAt(space, '10.0.200.0/24').state).not.toBe('livre')
    expect(cellsOf(space).filter((c) => c.state === 'livre').every((c) => c.freePercent === 100)).toBe(true)
    expect(space.counts.livre).toBe(7)
    const hosts = spaceOf(view('192.0.2.0/24', { truncated: true, free: ['192.0.2.0/25'], entries: [] }))
    expect(cellAt(hosts, '192.0.2.10/32').state).toBe('livre')
    expect(cellAt(hosts, '192.0.2.200/32').state).toBe('desconhecido')
    expect(cellsOf(hosts).some((c) => c.state === 'livre' && parseRange(c.prefix).from >= parseRange('192.0.2.128').from)).toBe(false)
  })

  test('1024 cells with 2000 entries stay cheap', () => {
    const entries = Array.from({ length: 2000 }, (_, i) => entry(`198.51.${100 + (i % 4)}.${i % 256}/32`, i % 2 ? 'citado' : 'rota'))
    const started = Date.now()
    const space = spaceOf(view('198.51.100.0/22', { entries, free: ['198.51.103.0/24'] }))
    expect(Date.now() - started).toBeLessThan(500)
    expect(cellsOf(space)).toHaveLength(1024)
    expect(space.counts.livre).toBe(256)
  })
})

describe('freeBlockAt and freeRuns', () => {
  const sample = view('192.0.2.0/24', { free: ['192.0.2.64/26', '192.0.2.16/28'] })

  test('returns the aligned free block that contains the address', () => {
    expect(freeBlockAt(sample, '192.0.2.70', 30)).toBe('192.0.2.68/30')
    expect(freeBlockAt(sample, '192.0.2.64', 26)).toBe('192.0.2.64/26')
    expect(freeBlockAt(sample, '192.0.2.20', 32)).toBe('192.0.2.20/32')
  })

  test('limits of freeBlockAt', () => {
    expect(freeBlockAt(sample, '192.0.2.70', 25)).toBeNull()
    expect(freeBlockAt(sample, '192.0.2.70', 23)).toBeNull()
    expect(freeBlockAt(sample, '192.0.2.70', 33)).toBeNull()
    expect(freeBlockAt(sample, '192.0.2.10', 30)).toBeNull()
    expect(freeBlockAt(sample, '198.51.100.1', 30)).toBeNull()
    expect(freeBlockAt(sample, 'not-an-ip', 30)).toBeNull()
    const split = view('192.0.2.0/24', { free: ['192.0.2.0/25', '192.0.2.128/25'] })
    expect(freeBlockAt(split, '192.0.2.10', 24)).toBeNull()
    expect(freeBlockAt(view('2001:db8::/120', { free: ['2001:db8::/121'] }), '2001:db8::10', 124)).toBe('2001:db8::10/124')
    expect(freeBlockAt(view('2001:db8::/120', { free: ['2001:db8::/121'] }), '2001:db8::90', 124)).toBeNull()
  })

  test('free runs keep address order and size', () => {
    expect(freeRuns(sample)).toEqual([
      { prefix: '192.0.2.16/28', count: 16n },
      { prefix: '192.0.2.64/26', count: 64n },
    ])
  })
})
