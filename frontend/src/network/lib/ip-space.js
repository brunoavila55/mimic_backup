// Pure helpers for the IP address grid. Free space comes only from the server list.

const KIND_RANK = { interface: 0, reserva: 1, pool: 2, rota: 3, especial: 4, citado: 5, rede: 6 }
const MAX_CELLS = 1024

const bitLen = (v6) => (v6 ? 128 : 32)
const maskOf = (bits, width) => (bits === 0 ? 0n : ((1n << BigInt(bits)) - 1n) << BigInt(width - bits))
const lastOf = (from, bits, width) => from + (1n << BigInt(width - bits)) - 1n
const sizeOf = (from, to) => to - from + 1n

function parseIPv4(text) {
  const parts = text.split('.')
  if (parts.length !== 4) return null
  let n = 0n
  for (const part of parts) {
    if (!/^\d{1,3}$/.test(part) || (part.length > 1 && part[0] === '0')) return null
    const value = Number(part)
    if (value > 255) return null
    n = (n << 8n) + BigInt(value)
  }
  return n
}

function parseIPv6(text) {
  if (!text || text.includes('%')) return null
  let body = text
  let tail = 0n
  let tailWords = 0
  const dotted = body.match(/^(.*:)(\d{1,3}(?:\.\d{1,3}){3})$/)
  if (dotted) {
    const v4 = parseIPv4(dotted[2])
    if (v4 === null) return null
    body = dotted[1].slice(0, -1)
    tail = v4
    tailWords = 2
    if (body === '') body = ':'
  }
  const halves = body.split('::')
  if (halves.length > 2) return null
  const words = (chunk) => {
    if (chunk === '') return []
    const out = []
    for (const part of chunk.split(':')) {
      if (!/^[0-9a-fA-F]{1,4}$/.test(part)) return null
      out.push(parseInt(part, 16))
    }
    return out
  }
  const left = words(halves[0])
  const right = halves.length === 2 ? words(halves[1]) : []
  if (!left || !right) return null
  const filled = left.length + right.length + tailWords
  if (halves.length === 1 ? filled !== 8 : filled >= 8) return null
  const all = halves.length === 1 ? left : [...left, ...Array(8 - filled).fill(0), ...right]
  let n = 0n
  for (const word of all) n = (n << 16n) + BigInt(word)
  return tailWords ? (n << 32n) + tail : n
}

function parseAddr(text) {
  if (typeof text !== 'string' || !text) return null
  if (text.includes(':')) {
    const n = parseIPv6(text)
    return n === null ? null : { n, v6: true }
  }
  const n = parseIPv4(text)
  return n === null ? null : { n, v6: false }
}

function readPrefix(text) {
  if (typeof text !== 'string') return null
  const slash = text.lastIndexOf('/')
  if (slash < 0) return null
  const addr = parseAddr(text.slice(0, slash))
  const bits = Number(text.slice(slash + 1))
  const width = addr ? bitLen(addr.v6) : 0
  if (!addr || !Number.isInteger(bits) || bits < 0 || bits > width) return null
  const from = addr.n & maskOf(bits, width)
  return { from, to: lastOf(from, bits, width), v6: addr.v6, bits, width }
}

/** IP, prefix or "a a b". Prefixes are masked to the network address. */
export function parseRange(text) {
  if (typeof text !== 'string') return null
  const value = text.trim()
  if (!value) return null
  const split = value.split(' a ')
  if (split.length === 2) {
    const from = parseAddr(split[0].trim())
    const to = parseAddr(split[1].trim())
    if (!from || !to || from.v6 !== to.v6 || from.n > to.n) return null
    return { from: from.n, to: to.n, v6: from.v6 }
  }
  if (split.length !== 1) return null
  if (value.includes('/')) {
    const prefix = readPrefix(value)
    return prefix ? { from: prefix.from, to: prefix.to, v6: prefix.v6 } : null
  }
  const addr = parseAddr(value)
  return addr ? { from: addr.n, to: addr.n, v6: addr.v6 } : null
}

function formatIPv4(n) {
  return [24n, 16n, 8n, 0n].map((shift) => Number((n >> shift) & 255n)).join('.')
}

function formatIPv6(n) {
  const parts = []
  for (let i = 7; i >= 0; i--) parts.push(Number((n >> BigInt(i * 16)) & 0xffffn).toString(16))
  let best = -1
  let bestLen = 0
  for (let i = 0; i < 8; ) {
    if (parts[i] !== '0') {
      i++
      continue
    }
    let j = i
    while (j < 8 && parts[j] === '0') j++
    if (j - i > bestLen) {
      best = i
      bestLen = j - i
    }
    i = j
  }
  if (bestLen < 2) return parts.join(':')
  return `${parts.slice(0, best).join(':')}::${parts.slice(best + bestLen).join(':')}`
}

/** IPv6 is compressed as in RFC 5952. */
export function formatAddr(big, v6) {
  const n = BigInt(big)
  return v6 ? formatIPv6(n & ((1n << 128n) - 1n)) : formatIPv4(n & 0xffffffffn)
}

function formatPrefix(from, bits, v6) {
  return `${formatAddr(from, v6)}/${bits}`
}

export function countAddresses(prefix) {
  const parsed = readPrefix(typeof prefix === 'string' ? prefix.trim() : '')
  return parsed ? 1n << BigInt(parsed.width - parsed.bits) : null
}

function prefixBitsOf(text) {
  return readPrefix(typeof text === 'string' ? text.trim() : '')
}

function rangesOf(list, asPrefix) {
  const out = []
  for (const item of list ?? []) {
    const text = asPrefix ? item : item?.block
    const range = parseRange(text)
    if (range) out.push(asPrefix ? range : { ...range, entry: item })
  }
  out.sort((a, b) => (a.from < b.from ? -1 : a.from > b.from ? 1 : a.to > b.to ? -1 : a.to < b.to ? 1 : 0))
  return out
}

function mergeRanges(ranges) {
  const out = []
  for (const range of ranges) {
    const last = out[out.length - 1]
    if (last && range.from <= last.to + 1n) {
      if (range.to > last.to) last.to = range.to
    } else out.push({ from: range.from, to: range.to })
  }
  return out
}

function overlapSize(from, to, ranges, startAt = 0) {
  let size = 0n
  let i = startAt
  while (i < ranges.length && ranges[i].to < from) i++
  const first = i
  for (; i < ranges.length && ranges[i].from <= to; i++) {
    const a = ranges[i].from > from ? ranges[i].from : from
    const b = ranges[i].to < to ? ranges[i].to : to
    if (b >= a) size += b - a + 1n
  }
  return { size, next: first }
}

function hostOf(source) {
  if (!source?.address) return null
  const text = source.address.trim()
  const slash = text.lastIndexOf('/')
  return parseAddr(slash >= 0 ? text.slice(0, slash) : text)
}

function hostsOf(entries) {
  const map = new Map()
  for (const entry of entries ?? []) {
    for (const source of entry.sources ?? []) {
      const host = hostOf(source)
      if (!host) continue
      const key = `${host.v6 ? '6' : '4'}:${host.n}`
      if (!map.has(key)) map.set(key, source)
    }
  }
  return map
}

function better(a, b) {
  const sizeA = sizeOf(a.from, a.to)
  const sizeB = sizeOf(b.from, b.to)
  if (sizeA !== sizeB) return sizeA < sizeB ? a : b
  const rankA = KIND_RANK[a.entry.kind] ?? 99
  const rankB = KIND_RANK[b.entry.kind] ?? 99
  return rankA <= rankB ? a : b
}

function pickEntry(candidates) {
  let best = null
  for (const item of candidates) best = best ? better(best, item) : item
  return best?.entry ?? null
}

function percentFree(free, total) {
  if (free <= 0n) return 0
  if (free >= total) return 100
  const scaled = Number((free * 1000000n) / total) / 10000
  if (scaled <= 0) return 1e-9
  if (scaled >= 100) return 99.9999
  return scaled
}

function layoutOf(prefix) {
  if (prefix.v6) {
    if (prefix.bits >= 120 && prefix.bits <= 128) return { mode: 'ip', bits: 128, groupBits: prefix.bits }
    if (prefix.bits < 64) {
      const bits = Math.min(64, prefix.bits + 8)
      const cells = 1 << (bits - prefix.bits)
      if (cells > 256) return null
      return { mode: 'bloco', bits, groupBits: prefix.bits }
    }
    return null
  }
  if (prefix.bits >= 22 && prefix.bits <= 32) return { mode: 'ip', bits: 32, groupBits: prefix.bits < 24 ? 24 : prefix.bits }
  if (prefix.bits < 22) {
    const bits = Math.min(24, prefix.bits + 8)
    const cells = 1 << (bits - prefix.bits)
    if (cells > 256) return null
    return { mode: 'bloco', bits, groupBits: prefix.bits }
  }
  return null
}

function cellLabel(from, mode, v6) {
  if (v6) return formatAddr(from, true)
  if (mode === 'ip') return String(Number(from & 255n))
  return formatAddr(from, false)
}

function covers(from, to, ranges) {
  return mergeRanges(ranges).some((range) => range.from <= from && range.to >= to)
}

function stateOf({ mode, from, to, host, covering, overlapping, freeSize, total }) {
  if (freeSize === total) return 'livre'
  if (mode === 'bloco' && freeSize > 0n) return 'parcial'
  if (mode === 'ip') {
    if (host || covering.some((item) => item.entry.kind === 'interface' && item.from === item.to)) return 'interface'
    const best = pickEntry(covering)
    if (best?.kind === 'interface') return 'subrede'
    if (best) return best.kind
    return 'desconhecido'
  }
  if (covers(from, to, overlapping.filter((item) => item.entry.kind === 'interface'))) return 'interface'
  // A piece that is neither free nor explained was cut from the answer.
  if (!covers(from, to, overlapping)) return 'desconhecido'
  const whole = covering.filter((item) => item.from <= from && item.to >= to)
  const best = pickEntry(whole.length ? whole : overlapping)
  return best?.kind ?? 'desconhecido'
}

/** Grid of one IPAM view. Null when a grid would not help. */
export function spaceOf(view) {
  const prefix = prefixBitsOf(view?.prefix)
  if (!prefix) return null
  const layout = layoutOf(prefix)
  if (!layout) return null
  const totalCells = Number(sizeOf(prefix.from, prefix.to) / (1n << BigInt(prefix.width - layout.bits)))
  if (!Number.isFinite(totalCells) || totalCells < 1 || totalCells > MAX_CELLS) return null

  const free = mergeRanges(rangesOf(view.free, true).filter((range) => range.v6 === prefix.v6))
  const parsed = rangesOf(view.entries, false).filter((item) => item.v6 === prefix.v6 && item.entry.kind !== 'agregado')
  const hosts = hostsOf(view.entries)
  const step = 1n << BigInt(prefix.width - layout.bits)
  const groupStep = 1n << BigInt(prefix.width - layout.groupBits)
  const groups = []
  const counts = {}
  let freeAt = 0
  let entryAt = 0
  const active = []

  for (let groupFrom = prefix.from; groupFrom <= prefix.to; groupFrom += groupStep) {
    const groupTo = groupFrom + groupStep - 1n > prefix.to ? prefix.to : groupFrom + groupStep - 1n
    const cells = []
    for (let from = groupFrom; from <= groupTo; from += step) {
      const to = from + step - 1n
      while (entryAt < parsed.length && parsed[entryAt].from <= to) active.push(parsed[entryAt++])
      for (let i = active.length - 1; i >= 0; i--) if (active[i].to < from) active.splice(i, 1)
      const overlapping = active.filter((item) => item.from <= to && item.to >= from)
      const covering = overlapping.filter((item) => item.from <= from && item.to >= to)
      const hit = overlapSize(from, to, free, freeAt)
      freeAt = hit.next
      const total = sizeOf(from, to)
      const host = layout.mode === 'ip' ? hosts.get(`${prefix.v6 ? '6' : '4'}:${from}`) ?? null : null
      const state = stateOf({ mode: layout.mode, from, to, host, covering, overlapping, freeSize: hit.size, total })
      const entry = state === 'livre' ? null : pickEntry(covering)
      const cell = {
        key: formatPrefix(from, layout.bits, prefix.v6),
        prefix: formatPrefix(from, layout.bits, prefix.v6),
        label: cellLabel(from, layout.mode, prefix.v6),
        state,
        freePercent: percentFree(hit.size, total),
        entry,
        host,
      }
      cells.push(cell)
      counts[state] = (counts[state] ?? 0) + 1
    }
    groups.push({ prefix: formatPrefix(groupFrom, layout.groupBits, prefix.v6), cells })
  }
  return { mode: layout.mode, bits: layout.bits, groups, counts }
}

/** Aligned block of `bits` that contains `address`, if one free prefix covers it all. */
export function freeBlockAt(view, address, bits) {
  const prefix = prefixBitsOf(view?.prefix)
  const addr = parseRange(typeof address === 'string' ? address.trim() : '')
  if (!prefix || !addr || addr.from !== addr.to || addr.v6 !== prefix.v6) return null
  const width = prefix.width
  if (!Number.isInteger(bits) || bits < prefix.bits || bits > width) return null
  const host = addr.from
  if (host < prefix.from || host > prefix.to) return null
  const from = host & maskOf(bits, width)
  const to = lastOf(from, bits, width)
  if (from < prefix.from || to > prefix.to) return null
  for (const item of view.free ?? []) {
    const range = parseRange(item)
    if (range && range.v6 === prefix.v6 && range.from <= from && range.to >= to) return formatPrefix(from, bits, prefix.v6)
  }
  return null
}

/** Free prefixes of the view, in address order. */
export function freeRuns(view) {
  const runs = []
  for (const prefix of view?.free ?? []) {
    const range = parseRange(prefix)
    if (range) runs.push({ prefix, count: sizeOf(range.from, range.to), from: range.from })
  }
  runs.sort((a, b) => (a.from < b.from ? -1 : a.from > b.from ? 1 : 0))
  return runs.map(({ prefix, count }) => ({ prefix, count }))
}
