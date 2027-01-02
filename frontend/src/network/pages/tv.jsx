import { useEffect, useLayoutEffect, useState } from 'react'
import { TopologyView } from '../components/topology-view'
import { cx } from '../components/ui'
import { fmtNumber } from '../lib/format'

const [WIDTH, HEIGHT, TOP] = [1920, 1080, 168] // the screen is drawn at this size and then scaled
const EVERY = 5000
const clock = new Intl.DateTimeFormat('pt-BR', { hour: '2-digit', minute: '2-digit' })

/** As many names as fit in the line. */
function names(list, room) {
  let n = list.length
  while (n > 1 && list.slice(0, n).join(', ').length > room) n--
  return list.slice(0, n).join(', ') + (n < list.length ? ` e mais ${list.length - n}` : '')
}

/** What the whole room has to read first. */
export function headline(data, lost) {
  const by = (state) => data.nodes.filter((n) => n.state === state).map((n) => n.name)
  const [up, down, affected, waiting] = ['no_ar', 'caiu', 'afetado', 'aguardando'].map(by)
  if (lost) return { tone: 'warn', title: 'Sem contato com o Mimic', text: `O que aparece abaixo é das ${clock.format(lost)}.` }
  if (data.ping_problem) return { tone: 'warn', title: 'O Mimic não está conseguindo pingar', text: 'Não dá para saber se algum equipamento caiu.' }
  if (down.length) {
    return {
      tone: 'danger',
      title: `${names(down, 28)} ${down.length > 1 ? 'caíram' : 'caiu'}`,
      text: affected.length ? `Origem da queda. Também fora do ar: ${names(affected, 45)}` : 'Nenhum outro equipamento afetado',
    }
  }
  if (!up.length) return { tone: 'warn', title: waiting.length ? 'Medindo' : 'Nenhum equipamento com ping', text: waiting.length ? 'Esperando as primeiras respostas.' : 'Ligue o ping dos equipamentos no mapa.' }
  const blind = data.nodes.length - up.length
  return { tone: 'ok', title: 'Tudo no ar', text: blind ? `${blind === 1 ? '1 equipamento está' : `${blind} equipamentos estão`} sem ping` : 'Nenhum equipamento fora do ar' }
}

/** Size of the grid that makes the map fill the screen. */
export function fitMap(nodes, width, height) {
  const xs = nodes.map((n) => n.x)
  const ys = nodes.map((n) => n.y)
  const [left, top] = [Math.min(...xs), Math.min(...ys)]
  const [cols, rows] = [Math.max(...xs) - left + 6, Math.max(...ys) - top + 3.6] // with room for the devices at the borders
  const sx = Math.min(77, width / cols)
  const sy = Math.min(60, height / rows)
  const z = Math.min(1.7, sx / 35, sy / 32)
  return { z, step: [sx, sy], offset: [(width - (cols - 6) * sx) / 2 - left * sx, (height - (rows - 3.6) * sy) / 2 - top * sy] }
}

function Count({ value, label, className }) {
  return <div className="text-right"><div className={cx('tnum text-[52px]/none font-bold', className)}>{fmtNumber(value)}</div><div className="mt-1 text-[22px]/tight text-ink-2">{label}</div></div>
}

const toneText = { ok: 'text-ok', danger: 'text-danger', warn: 'text-warn' }

function Screen({ data, lost }) {
  const count = (s) => data.nodes.filter((n) => n.state === s).length
  const h = headline(data, lost)
  return (
    <>
      <header className="absolute inset-x-12 top-8 flex items-center gap-12">
        <div role="status" className="min-w-0 flex-1">
          <h1 className={cx('truncate text-[48px]/[1.15] font-bold tracking-tight', toneText[h.tone])}>{h.title}</h1>
          <p className="mt-1.5 truncate text-[26px]/[1.3] text-ink-2">{h.text}</p>
        </div>
        <Count value={count('no_ar')} label="no ar" className="text-ok" />
        <Count value={count('caiu')} label="caídos" className="text-danger" />
        <Count value={count('afetado')} label="afetados" className="text-warn" />
        <div className="max-w-[420px] border-l-2 border-line pl-12 text-right"><div className="tnum text-[52px]/none font-semibold">{clock.format(new Date())}</div><div className="mt-1 truncate text-[22px]/tight text-ink-2">{data.name}</div></div>
      </header>
      <div className={cx('absolute left-0', lost && 'opacity-50')} style={{ top: TOP }}>
        {data.nodes.length > 0 && <TopologyView nodes={data.nodes} lines={data.lines} pulse={!lost} width={WIDTH} height={HEIGHT - TOP - 24} {...fitMap(data.nodes, WIDTH, HEIGHT - TOP - 24)} />}
      </div>
    </>
  )
}

/** One map on a TV. The key comes after the # of the address, so it never reaches a log. */
export default function TVPage() {
  const [data, setData] = useState(null)
  const [refused, setRefused] = useState('')
  const [lost, setLost] = useState(null) // time of the last good answer, when it stopped
  const [scale, setScale] = useState(1)
  const [, tick] = useState(0)

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = 'dark' // a TV in a dark room, whatever this browser uses
    const fit = () => setScale(Math.min(window.innerWidth / WIDTH, window.innerHeight / HEIGHT))
    fit()
    window.addEventListener('resize', fit)
    return () => window.removeEventListener('resize', fit)
  }, [])

  useEffect(() => {
    let timer
    let last = new Date()
    let stop = false
    const load = async () => {
      let next = EVERY
      try {
        const r = await fetch('/tv/data', { headers: { Authorization: `Bearer ${location.hash.slice(1)}` }, credentials: 'omit', signal: AbortSignal.timeout(10_000) })
        const body = await r.json()
        if (stop) return
        if (r.status === 401) {
          setData(null)
          setRefused(body.error.message)
          next = 60_000
        } else if (r.ok) {
          last = new Date()
          setData(body)
          setRefused('')
          setLost(null)
          document.title = `${body.name} · Mimic`
        } else setLost(last)
      } catch {
        if (!stop) setLost(last)
      }
      if (stop) return
      tick((n) => n + 1)
      timer = setTimeout(load, next)
    }
    const again = () => { clearTimeout(timer); load() }
    load()
    window.addEventListener('hashchange', again)
    return () => { stop = true; clearTimeout(timer); window.removeEventListener('hashchange', again) }
  }, [])

  return (
    <div className="net fixed inset-0 grid place-items-center overflow-hidden" style={{ background: 'var(--map-bg)' }}>
      {data ? (
        <div className="absolute top-1/2 left-1/2" style={{ width: WIDTH, height: HEIGHT, transform: `translate(-50%, -50%) scale(${scale})` }}><Screen data={data} lost={lost} /></div>
      ) : (
        <p role="status" className="max-w-xl px-6 text-center text-lg text-ink-2">{refused || (lost ? 'Sem contato com o Mimic. Tentando de novo.' : 'Abrindo o mapa')}</p>
      )}
    </div>
  )
}
