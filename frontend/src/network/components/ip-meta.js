import { countAddresses, parseRange } from '../lib/ip-space'

const bigIntFmt = new Intl.NumberFormat('pt-BR')

export const openNetwork = (prefix) => `/network/ips?rede=${encodeURIComponent(prefix)}`

export const KIND_TEXT = {
  interface: 'Em uso',
  rota: 'Rota',
  agregado: 'Só anunciado',
  pool: 'Pool',
  citado: 'Citado',
  reserva: 'Reservado',
  rede: 'Rede cadastrada',
  especial: 'Não usar',
}

export const STATE_ORDER = [
  'livre',
  'parcial',
  'interface',
  'subrede',
  'reserva',
  'pool',
  'rota',
  'citado',
  'rede',
  'especial',
  'desconhecido',
]

export const STATE_META = {
  livre: {
    label: 'Livre',
    cell: 'border-solid border-(color:--ip-free-line) bg-(color:--ip-free-bg) text-(color:--ip-free) hover:bg-(color:--ip-free-bg-hover)',
    swatch: 'border-solid border-(color:--ip-free-line) bg-(color:--ip-free-bg)',
    badge: 'border-(color:--ip-free-line) bg-(color:--ip-free-bg) text-(color:--ip-free)',
  },
  parcial: {
    label: 'Parcialmente livre',
    cell: 'border-solid border-(color:--ip-partial-line) bg-(color:--ip-partial-bg) text-(color:--ip-partial) hover:bg-(color:--ip-free-bg)',
    swatch: 'border-solid border-(color:--ip-partial-line) bg-(color:--ip-partial-bg)',
    badge: 'border-(color:--ip-partial-line) bg-(color:--ip-partial-bg) text-(color:--ip-partial)',
  },
  interface: {
    label: 'Em uso',
    cell: 'border-solid border-(color:--ip-used-line) bg-(color:--ip-used-bg) text-(color:--ip-used) hover:border-line-strong',
    swatch: 'border-solid border-(color:--ip-used-line) bg-(color:--ip-used-bg)',
    badge: 'border-(color:--ip-used-line) bg-(color:--ip-used-bg) text-(color:--ip-used)',
  },
  subrede: {
    label: 'Sub-rede em uso',
    cell: 'border-dashed border-(color:--ip-subnet-line) bg-(color:--ip-subnet-bg) text-(color:--ip-subnet) hover:border-line-strong',
    swatch: 'border-dashed border-(color:--ip-subnet-line) bg-(color:--ip-subnet-bg)',
    badge: 'border-dashed border-(color:--ip-subnet-line) bg-(color:--ip-subnet-bg) text-(color:--ip-subnet)',
  },
  reserva: {
    label: 'Reservado',
    cell: 'border-solid border-(color:--ip-reserved-line) bg-(color:--ip-reserved-bg) text-(color:--ip-reserved) hover:border-action',
    swatch: 'border-solid border-(color:--ip-reserved-line) bg-(color:--ip-reserved-bg)',
    badge: 'border-(color:--ip-reserved-line) bg-(color:--ip-reserved-bg) text-(color:--ip-reserved)',
  },
  pool: {
    label: 'Pool',
    cell: 'border-solid border-(color:--ip-pool-line) bg-(color:--ip-pool-bg) text-(color:--ip-pool) hover:border-line-strong',
    swatch: 'border-solid border-(color:--ip-pool-line) bg-(color:--ip-pool-bg)',
    badge: 'border-(color:--ip-pool-line) bg-(color:--ip-pool-bg) text-(color:--ip-pool)',
  },
  rota: {
    label: 'Rota',
    cell: 'border-dashed border-(color:--ip-route-line) bg-(color:--ip-route-bg) text-(color:--ip-route) hover:border-line-strong',
    swatch: 'border-dashed border-(color:--ip-route-line) bg-(color:--ip-route-bg)',
    badge: 'border-dashed border-(color:--ip-route-line) bg-(color:--ip-route-bg) text-(color:--ip-route)',
  },
  citado: {
    label: 'Citado',
    cell: 'border-dotted border-(color:--ip-mentioned-line) bg-(color:--ip-mentioned-bg) text-(color:--ip-mentioned) hover:border-line-strong',
    swatch: 'border-dotted border-(color:--ip-mentioned-line) bg-(color:--ip-mentioned-bg)',
    badge: 'border-dotted border-(color:--ip-mentioned-line) bg-(color:--ip-mentioned-bg) text-(color:--ip-mentioned)',
  },
  rede: {
    label: 'Rede cadastrada',
    cell: 'border-solid border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special) hover:border-line-strong',
    swatch: 'border-solid border-(color:--ip-special-line) bg-(color:--ip-special-bg)',
    badge: 'border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special)',
  },
  especial: {
    label: 'Não usar',
    cell: 'border-dashed border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special) hover:border-line-strong',
    swatch: 'border-dashed border-(color:--ip-special-line) bg-(color:--ip-special-bg)',
    badge: 'border-dashed border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special)',
  },
  desconhecido: {
    label: 'Sem detalhe',
    cell: 'border-dotted border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special) hover:border-line-strong',
    swatch: 'border-dotted border-(color:--ip-special-line) bg-(color:--ip-special-bg)',
    badge: 'border-dotted border-(color:--ip-special-line) bg-(color:--ip-special-bg) text-(color:--ip-special)',
  },
}

export function isSinglePrefix(prefix) {
  if (!prefix) return false
  const [addr, bits] = prefix.split('/')
  return bits === (addr.includes(':') ? '128' : '32')
}

export function stripSingleMask(prefix) {
  if (!prefix) return ''
  return isSinglePrefix(prefix) ? prefix.split('/')[0] : prefix
}

export function fmtPercent(n) {
  if (!n || n <= 0) return '0%'
  if (n < 1) return 'menos de 1%'
  if (n > 99 && n < 100) return 'mais de 99%'
  return `${Math.round(n)}%`
}

export function fmtFreePercent(n) {
  if (!n || n <= 0) return '0%'
  if (n >= 100) return '100%'
  if (n < 1) return '<1%'
  if (n > 99) return '>99%'
  return `${Math.round(n)}%`
}

export function fmtBig(value) {
  if (value === null || value === undefined) return '0'
  const n = typeof value === 'bigint' ? value : BigInt(Math.round(value))
  if (n <= 999_999_999_999n) return bigIntFmt.format(n)
  return `> 1 tri`
}

export function pluralBig(n, one, many) {
  const value = typeof n === 'bigint' ? n : BigInt(Math.round(n ?? 0))
  return `${fmtBig(value)} ${value === 1n ? one : many}`
}

export function ipv4FreeSummary(network) {
  if (!network?.ipv4) return null
  const totalBig = countAddresses(network.prefix)
  if (totalBig === null) return null
  const total = Number(totalBig)
  if (!Number.isFinite(total) || total <= 0) return null
  if (!network.largest_free || network.used_percent >= 100) return { free: 0, total }
  if (network.used_percent <= 0) return { free: total, total }
  const free = Math.max(0, Math.min(total, Math.round(total * (1 - network.used_percent / 100))))
  return { free, total }
}

function mergeRangeSize(ranges) {
  if (ranges.length === 0) return 0n
  const sorted = [...ranges].sort((a, b) => (a.from < b.from ? -1 : a.from > b.from ? 1 : 0))
  let total = 0n
  let curFrom = sorted[0].from
  let curTo = sorted[0].to
  for (let i = 1; i < sorted.length; i++) {
    const r = sorted[i]
    if (r.from <= curTo + 1n) {
      if (r.to > curTo) curTo = r.to
    } else {
      total += curTo - curFrom + 1n
      curFrom = r.from
      curTo = r.to
    }
  }
  total += curTo - curFrom + 1n
  return total
}

function pctOf(part, total) {
  if (!total || total <= 0n || part <= 0n) return 0
  if (part >= total) return 100
  return Number((part * 10000n) / total) / 100
}

/** The server sends up to 2000 occupied pieces and 2000 free blocks. */
export const isCut = (view) => view.truncated || view.free.length >= 2000

/** Calculates exact free, used and reserved counts from the server view. */
export function summarizeView(view, runs) {
  const baseRange = parseRange(view?.prefix)
  const total = countAddresses(view?.prefix) ?? 0n
  let free = 0n
  for (const r of runs) free += r.count
  // The list of free blocks was cut, but the percentage covers the whole network.
  if (isCut(view) && view.ipv4) free = BigInt(Math.round(Number(total) * (1 - view.used_percent / 100)))
  if (free > total) free = total

  const reservedRanges = []
  if (baseRange) {
    for (const e of view?.entries ?? []) {
      if (e.kind !== 'reserva') continue
      const r = parseRange(e.prefix || e.block)
      if (!r || r.v6 !== baseRange.v6) continue
      const from = r.from > baseRange.from ? r.from : baseRange.from
      const to = r.to < baseRange.to ? r.to : baseRange.to
      if (to >= from) reservedRanges.push({ from, to })
    }
  }
  const occupied = total > free ? total - free : 0n
  const rawReserved = mergeRangeSize(reservedRanges)
  const reserved = rawReserved > occupied ? occupied : rawReserved
  const used = occupied - reserved

  return {
    total,
    free,
    reserved,
    used,
    freePct: pctOf(free, total),
    reservedPct: pctOf(reserved, total),
    usedPct: pctOf(used, total),
    huge: total > 999_999_999_999n,
  }
}

/** Finds all cells overlapping suggested free blocks, plus the first cell of each block. */
export function matchSuggestedCells(space, blocks) {
  const keys = new Set()
  const byBlock = new Map()
  if (!space || !blocks?.length) return { keys, byBlock }
  const parsedBlocks = blocks
    .map((b) => ({ prefix: b, range: parseRange(b) }))
    .filter((b) => b.range)
  if (parsedBlocks.length === 0) return { keys, byBlock }

  for (const group of space.groups) {
    for (const cell of group.cells) {
      const cr = parseRange(cell.prefix)
      if (!cr) continue
      for (const b of parsedBlocks) {
        if (b.range.v6 === cr.v6 && cr.from <= b.range.to && cr.to >= b.range.from) {
          keys.add(cell.key)
          if (!byBlock.has(b.prefix)) byBlock.set(b.prefix, cell.key)
        }
      }
    }
  }
  return { keys, byBlock }
}

/** Accessible label for each grid cell, never relying on color alone. */
export function cellAriaLabel(cell, mode, suggested) {
  const name = mode === 'ip' ? stripSingleMask(cell.prefix) : cell.prefix
  if (mode === 'bloco') {
    const freeText = cell.state === 'livre' ? '100% livre' : cell.state === 'parcial' ? `${fmtFreePercent(cell.freePercent)} livre` : (STATE_META[cell.state]?.label ?? cell.state).toLowerCase()
    return `${name}, ${freeText}${suggested ? ', bloco sugerido' : ''}, abrir bloco`
  }
  if (cell.state === 'livre') {
    return `${name}, livre${suggested ? ', bloco sugerido' : ''}`
  }
  if (cell.state === 'subrede') {
    const sub = cell.entry?.prefix || cell.entry?.block
    return `${name}, sub-rede em uso${sub ? ` ${sub}` : ''}${cell.entry?.name ? `, ${cell.entry.name}` : ''}`
  }
  if (cell.host) {
    const parts = [name, 'em uso', cell.host.device, cell.host.port && `porta ${cell.host.port}`].filter(Boolean)
    return parts.join(', ')
  }
  const stateLabel = (STATE_META[cell.state]?.label ?? cell.state).toLowerCase()
  const extra = cell.entry?.name || cell.entry?.sources?.[0]?.device
  return [name, stateLabel, extra].filter(Boolean).join(', ')
}

export function cellTooltip(cell, mode) {
  const name = mode === 'ip' ? stripSingleMask(cell.prefix) : cell.prefix
  if (mode === 'bloco') {
    if (cell.state === 'livre') return `${name}: 100% livre`
    if (cell.state === 'parcial') return `${name}: ${fmtFreePercent(cell.freePercent)} livre`
    return `${name}: ${STATE_META[cell.state]?.label ?? cell.state}`
  }
  if (cell.state === 'livre') return `${name}: Livre`
  if (cell.state === 'subrede') {
    const sub = cell.entry?.prefix || cell.entry?.block
    return `${name}: Sub-rede ${sub ?? ''}${cell.entry?.name ? ` (${cell.entry.name})` : ''}`.trim()
  }
  if (cell.host) {
    return `${name}: ${cell.host.device}${cell.host.port ? ` · ${cell.host.port}` : ''}${cell.host.comment ? ` · ${cell.host.comment}` : ''}`
  }
  const label = STATE_META[cell.state]?.label ?? cell.state
  return `${name}: ${label}${cell.entry?.name ? ` · ${cell.entry.name}` : ''}`
}
