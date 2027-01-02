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

const clock = new Intl.DateTimeFormat('pt-BR', { timeStyle: 'short' })
const dayMonth = new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: '2-digit' })
const midnight = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()

/** "hoje, 03:00", "ontem, 23:00" or "28/12, 03:00". The year shows only when it is another one. */
export function fmtDay(v, now = new Date()) {
  if (!v) return ''
  const d = new Date(v)
  const days = Math.round((midnight(d) - midnight(now)) / 86_400_000)
  const name = { 0: 'hoje', 1: 'amanhã', [-1]: 'ontem' }[days]
  if (name) return `${name}, ${clock.format(d)}`
  return d.getFullYear() === now.getFullYear() || Math.abs(days) < 90 ? `${dayMonth.format(d)}, ${clock.format(d)}` : full.format(d)
}

const WEEKDAYS = ['segunda', 'terça', 'quarta', 'quinta', 'sexta', 'sábado', 'domingo']
export const FREQUENCIES = { 1: 'A cada hora', 6: 'A cada 6 horas', 12: 'A cada 12 horas', 24: 'Todo dia', 168: 'Toda semana' }

/** When a routine or a device runs its backup, in words. */
export const fmtSchedule = ({ frequency, backup_hour: hour, backup_day: day }) =>
  [FREQUENCIES[frequency || 24] ?? `A cada ${frequency} horas`, String(frequency) === '168' && WEEKDAYS[day], hour && `às ${hour}`].filter(Boolean).join(', ')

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
