// Numbers and geometry of the charts.
const decimal = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 1 })
const two = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 2 })

/** "1,2 Gb/s". Traffic is in bits per second. */
export function fmtBits(bps) {
  if (bps === null || bps === undefined) return 'sem dado'
  const [size, unit] = bps >= 999.5e6 ? [1e9, 'Gb/s'] : bps >= 999.5e3 ? [1e6, 'Mb/s'] : bps >= 1000 ? [1e3, 'kb/s'] : [1, 'b/s']
  const v = bps / size
  return `${v >= 100 || size === 1 ? Math.round(v) : decimal.format(v)} ${unit}`
}

// name, unit, and the scale: fixed limits, or the least height so noise does not look like a storm.
export const SENSORS = {
  cpu: ['Processador', '%', { min: 0, max: 100 }],
  memoria: ['Memória', '%', { min: 0, max: 100 }],
  temperatura: ['Temperatura', '°C', { room: 20 }],
  sinal: ['Sinal', 'dBm', { room: 10 }],
  ruido: ['Ruído', 'dBm', { room: 10 }],
  ccq: ['Qualidade do enlace (CCQ)', '%', { min: 0, max: 100 }],
  airmax: ['Qualidade airMAX', '%', { min: 0, max: 100 }],
  clientes: ['Clientes conectados', '', { min: 0, room: 4 }],
  taxa_tx: ['Taxa de envio do rádio', 'b/s', { min: 0 }],
  taxa_rx: ['Taxa de recepção do rádio', 'b/s', { min: 0 }],
  optica_rx: ['Luz recebida', 'dBm', { room: 4 }],
  optica_tx: ['Luz enviada', 'dBm', { room: 4 }],
  tensao: ['Tensão', 'V', { room: 4 }],
  potencia: ['Consumo', 'W', { min: 0, room: 10 }],
}

export function fmtSensor(kind, v) {
  if (v === null || v === undefined) return 'sem dado'
  const unit = SENSORS[kind]?.[1] ?? ''
  if (unit === 'b/s') return fmtBits(v)
  const text = (unit.startsWith('dB') ? two : decimal).format(v)
  return unit === '%' ? `${text}%` : [text, unit].filter(Boolean).join(' ')
}

/** Round numbers for the vertical axis, always covering low and high. */
export function ticks(low, high, { min, max, room = 0 } = {}, count = 4) {
  let [a, b] = [min ?? low, max ?? high]
  if (b - a < room) {
    const extra = (room - (b - a)) / 2
    b += min === undefined ? extra : 2 * extra
    if (min === undefined) a -= extra
  }
  if (b <= a) b = a + 1
  const raw = (b - a) / count
  const size = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 2.5, 5, 10].map((m) => m * size).find((s) => s >= raw * 0.999)
  const first = Math.floor(a / step + 1e-9)
  const last = Math.ceil(b / step - 1e-9)
  return Array.from({ length: last - first + 1 }, (_, i) => Math.round((first + i) * step * 1e6) / 1e6)
}

const MINUTE = 60
const HOUR = 3600
const DAY = 86400
/** Times for the horizontal axis, in seconds, at round hours or days of this place. */
export function times(from, to, most) {
  const span = to - from
  const step = [5, 10, 15, 30, 60, 120, 180, 360, 720, 1440, 2880, 7200, 10080, 43200, 86400].map((m) => m * MINUTE).find((s) => span / s <= most) ?? 90 * DAY
  const zone = new Date(from * 1000).getTimezoneOffset() * MINUTE
  const out = []
  for (let t = Math.ceil((from - zone) / step) * step + zone; t <= to; t += step) out.push(t)
  return out
}

const clock = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit' })
const day = new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: '2-digit' })
const long = new Intl.DateTimeFormat('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })
export const axisTime = (t, span) => (span > 2 * DAY ? day : clock).format(new Date(t * 1000))
export const pointTime = (t, span, step) => (step >= DAY ? day : span > 20 * HOUR ? long : clock).format(new Date(t * 1000))

/** Splits the points where the reading stopped, so the line does not invent what nobody measured. */
export function runs(points, step) {
  const gap = Math.max(step * 2.5, 6 * MINUTE)
  const out = []
  points.forEach((p, i) => {
    if (i === 0 || p[0] - points[i - 1][0] > gap) out.push([])
    out.at(-1).push(p)
  })
  return out
}

/** The point closest to a time, or nothing when there was no reading around it. */
export function nearest(points, t, step) {
  let [a, b] = [0, points.length - 1]
  while (b - a > 1) {
    const m = (a + b) >> 1
    if (points[m][0] < t) a = m
    else b = m
  }
  const best = [points[a], points[b]].filter(Boolean).sort((p, q) => Math.abs(p[0] - t) - Math.abs(q[0] - t))[0]
  return best && Math.abs(best[0] - t) <= Math.max(step * 1.5, 6 * MINUTE) ? best : null
}

/** Use of each hour of the last days: [{day, hours: [24 numbers or null]}] and the busiest hour. */
export function byHour(series, now = new Date()) {
  const days = Array.from({ length: 7 }, (_, i) => {
    const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 6 + i)
    return { day: d, hours: Array(24).fill(null) }
  })
  const index = new Map(days.map((d, i) => [d.day.toDateString(), i]))
  for (const points of series) {
    for (const [t, , mean] of points) {
      const at = new Date(t * 1000)
      const d = days[index.get(at.toDateString())]
      if (d) d.hours[at.getHours()] = Math.max(d.hours[at.getHours()] ?? 0, mean)
    }
  }
  const means = Array.from({ length: 24 }, (_, h) => {
    const list = days.map((d) => d.hours[h]).filter((v) => v !== null)
    return list.length ? list.reduce((a, b) => a + b, 0) / list.length : null
  })
  const known = means.filter((v) => v !== null).length
  const top = Math.max(0, ...days.flatMap((d) => d.hours).map((v) => v ?? 0))
  return { days, top, peak: known >= 20 && top > 0 ? means.indexOf(Math.max(...means.map((v) => v ?? -1))) : null }
}
