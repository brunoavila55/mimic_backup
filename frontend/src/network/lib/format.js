const rtf = new Intl.RelativeTimeFormat('pt-BR', { numeric: 'auto' })
const full = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short' })
const number = new Intl.NumberFormat('pt-BR')

export const fmtDate = (v) => (v ? full.format(new Date(v)) : '')
export const fmtNumber = (n) => number.format(n ?? 0)

export function fmtAgo(v, now = Date.now()) {
  if (!v) return ''
  const s = (new Date(v).getTime() - now) / 1000
  const steps = [
    ['second', 60],
    ['minute', 60],
    ['hour', 24],
    ['day', 30],
    ['month', 12],
    ['year', Infinity],
  ]
  let value = s
  for (const [unit, size] of steps) {
    if (Math.abs(value) < size) return unit === 'second' ? 'agora' : rtf.format(Math.round(value), unit)
    value /= size
  }
}

export const plural = (n, one, many) => `${fmtNumber(n)} ${n === 1 ? one : many}`

export function fmtCapacity(mbps) {
  if (!mbps) return ''
  return mbps >= 1000 ? `${number.format(mbps / 1000)} Gb/s` : `${number.format(mbps)} Mb/s`
}

export const lineRange = (a, b) => (a === b || !b ? `linha ${a}` : `linhas ${a} a ${b}`)

// Search ignoring case and accents.
export const fold = (s) =>
  (s ?? '')
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
