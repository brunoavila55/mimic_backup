import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Activity, CircleCheck, Settings2, TriangleAlert } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { api } from '../lib/api'
import { byHour, fmtBits, fmtSensor, pointTime, SENSORS } from '../lib/chart'
import { fmtAgo, fmtCapacity, fmtDay, fmtNumber, fold, plural } from '../lib/format'
import { useFilters } from '../lib/hooks'
import { useSession } from '../lib/session'
import { Chart } from './chart'
import { SnmpForm, snmpRefresh } from './snmp'
import { Button, cx, Dialog, EmptyState, Input, Notice, QueryState, Section, Segmented, Select, SkeletonRows, useAction } from './ui'
import { HostForm, OtherItems } from './zabbix'

const PERIODS = [[1, '1 hora'], [6, '6 horas'], [24, '24 horas'], [168, '7 dias'], [720, '30 dias'], [8760, '1 ano']]
const card = 'rounded-panel border border-line bg-surface p-4 sm:p-6'
const total = (p) => (p.in_bps ?? 0) + (p.out_bps ?? 0)
const portName = (p) => (p.alias ? `${p.name}, ${p.alias}` : p.name)

const historyQuery = (id, hours, series, by = '') => ({
  queryKey: ['metrics', id, 'history', hours, by, series.join()],
  queryFn: ({ signal }) => api(`/devices/${id}/history?hours=${hours}&series=${series.join()}${by && `&by=${by}`}`, { signal }),
  enabled: series.length > 0, refetchInterval: 60_000, placeholderData: keepPreviousData,
})

const Legend = ({ items }) => <ul className="flex gap-4 text-sm text-ink-2">{items.map((s) => <li key={s.name} className="flex items-center gap-2"><span aria-hidden className="h-[3px] w-4 rounded-full" style={{ background: s.color }} />{s.name}</li>)}</ul>

function Changes({ list }) {
  if (!list.length) return null
  const last = list.slice(-3)
  return (
    <p className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-ink-2">
      <span className="flex items-center gap-2"><span aria-hidden className="h-4 border-l-2 border-dashed border-warn" />{list.length > 1 ? `A configuração mudou ${list.length} vezes` : 'A configuração mudou'}</span>
      {last.map((c) => <Link key={c.id} to={`?versao=${c.id}`} className="text-action hover:underline">{fmtDay(c.uploaded_at)}</Link>)}
    </p>
  )
}

function Numbers({ series, data, span }) {
  const [open, setOpen] = useState(false)
  const rows = useMemo(() => {
    const at = new Map()
    series.forEach((s, i) => s.points.forEach((p) => { if (!at.has(p[0])) at.set(p[0], []); at.get(p[0])[i] = p }))
    return [...at].sort((a, b) => b[0] - a[0])
  }, [series])
  return (
    <div className="border-t border-line pt-2">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="min-h-10 text-sm font-medium text-action hover:underline">{open ? 'Esconder a tabela' : 'Ver os números em tabela'}</button>
      {open && (
        <div className="max-h-96 overflow-auto rounded-panel border border-line">
          <table className="tnum w-full text-sm">
            <thead className="sticky top-0 bg-surface-2 text-left text-ink-2"><tr><th className="px-4 py-2 font-medium">Hora</th>{series.map((s) => <th key={s.name} className="px-4 py-2 font-medium">{s.name}</th>)}</tr></thead>
            <tbody>{rows.map(([t, list]) => <tr key={t} className="border-t border-line"><td className="px-4 py-1.5">{pointTime(t, span, data.step)}</td>{series.map((s, i) => <td key={s.name} className="px-4 py-1.5">{fmtBits(list[i]?.[2])}</td>)}</tr>)}</tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function Traffic({ id, port, hours, zabbix }) {
  const ids = [port.in_id, port.out_id].filter(Boolean)
  const q = useQuery(historyQuery(id, hours, ids))
  const d = q.data
  const series = [['Entrada', port.in_id, 'var(--chart-1)'], ['Saída', port.out_id, 'var(--chart-2)']].map(([name, key, color]) => ({ name, color, points: d?.series[key] ?? [] }))
  const any = series.some((s) => s.points.length)
  return (
    <section aria-label={`Tráfego em ${port.name}`} className={card}>
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <h3 className="text-base font-semibold wrap-anywhere">Tráfego em <span className="font-mono">{port.name}</span>{port.alias && <span className="block text-sm font-normal text-ink-2">{port.alias}</span>}</h3>
        <Legend items={series} />
      </div>
      <dl className="mt-3 mb-4 flex flex-wrap gap-x-10 gap-y-2">
        {[['entrando agora', port.in_bps], ['saindo agora', port.out_bps]].map(([k, v]) => <div key={k} className="flex flex-row-reverse items-baseline gap-3"><dt className="text-sm text-ink-2">{k}</dt><dd className="tnum text-3xl font-bold tracking-tight sm:text-4xl">{fmtBits(v)}</dd></div>)}
      </dl>
      {any ? (
        <div className={cx(q.isPlaceholderData && 'opacity-60')}>
          <Chart label={`Tráfego em ${port.name}. Use as setas para ler os valores.`} series={series} from={d.from} to={d.to} step={d.step} scale={{ min: 0, room: 1000 }} fmt={fmtBits} height={320} changes={d.changes.map((c) => Date.parse(c.uploaded_at) / 1000)} limit={port.speed_mbps ? { value: port.speed_mbps * 1e6, name: `Capacidade: ${fmtCapacity(port.speed_mbps)}` } : undefined} />
          <Changes list={d.changes} />
          <div className="mt-3"><Numbers series={series} data={d} span={d.to - d.from} /></div>
        </div>
      ) : (
        <p className="grid h-40 place-items-center text-center text-sm text-ink-2">{q.isError ? q.error.message : q.isFetching && ids.length ? 'Lendo o histórico' : !port.up ? 'Esta porta está sem link.' : zabbix ? 'O Zabbix não guarda histórico desta porta no período.' : 'O gráfico começa depois de duas leituras, em cerca de um minuto.'}</p>
      )}
    </section>
  )
}

/** One kind of measure. With several parts, it starts with the one that asks for more attention. */
function Sensor({ id, kind, parts, hours }) {
  const low = ['sinal', 'optica_rx', 'ccq', 'airmax', 'optica_tx'].includes(kind) // here less is worse
  const first = parts.reduce((a, b) => ((low ? b.value < a.value : b.value > a.value) ? b : a))
  const [chosen, setChosen] = useState(first.id) // the choice does not jump at each reading
  const part = parts.find((p) => p.id === chosen) ?? first
  const [name, , scale] = SENSORS[kind]
  const q = useQuery(historyQuery(id, hours, [part.id]))
  const history = q.data
  const points = history?.series[part.id] ?? []
  return (
    <section aria-label={name} className={cx(card, 'flex min-w-0 flex-col')}>
      <div className="flex items-baseline justify-between gap-3"><h3 className="text-sm text-ink-2">{name}</h3><span className="text-xs text-ink-3">agora</span></div>
      <p className="tnum mt-1 text-2xl font-bold tracking-tight">{fmtSensor(kind, part.value)}</p>
      {parts.length > 1
        ? <Select aria-label={`Parte medida em ${name}`} className="mt-2 h-9 text-sm" value={part.id} onChange={(e) => setChosen(Number(e.target.value))}>{parts.map((p) => <option key={p.id} value={p.id}>{p.instance || 'Principal'}: {fmtSensor(kind, p.value)}</option>)}</Select>
        : part.instance && <p className="truncate text-xs text-ink-3">{part.instance}</p>}
      <div className="mt-auto pt-3">
        {points.length > 0
          ? <Chart label={`${name}. Use as setas para ler os valores.`} series={[{ name, color: 'var(--chart-1)', points }]} from={history.from} to={history.to} step={history.step} scale={scale} fmt={(v) => fmtSensor(kind, v)} axis={(v) => (kind.startsWith('taxa') ? fmtBits(v) : fmtNumber(v))} height={132} changes={history.changes.map((c) => Date.parse(c.uploaded_at) / 1000)} />
          : <p className="grid h-[132px] place-items-center text-center text-sm text-ink-3">{q.isError ? q.error.message : q.isPending ? 'Lendo o histórico' : 'Sem leitura no período'}</p>}
      </div>
    </section>
  )
}

function Ports({ ports, selected, onSelect }) {
  const [words, setWords] = useState('')
  const [all, setAll] = useState(false)
  const counts = ports.some((p) => p.errors >= 0) // not through Zabbix
  const found = ports.filter((p) => fold(`${p.name} ${p.alias}`).includes(fold(words.trim())))
  const on = found.filter((p) => p.up)
  const shown = words || all ? found : on
  return (
    <Section title="Portas" flush action={ports.length > 10 && <Input aria-label="Procurar porta" placeholder="Procurar" className="h-9 max-w-48 text-sm" value={words} onChange={(e) => setWords(e.target.value)} />}>
      <div className="max-h-[32rem] overflow-y-auto">
        <table className="tnum w-full text-sm">
          <thead className="sticky top-0 z-10 bg-surface text-left text-xs text-ink-2">
            <tr className="[&>th]:px-3 [&>th]:py-2.5 [&>th]:font-normal"><th className="pl-4!">Porta</th><th className="max-sm:hidden">Link</th><th>Agora</th><th className="max-sm:hidden">Uso</th>{counts && <th className="max-sm:hidden">Erros em 24 h</th>}</tr>
          </thead>
          <tbody>
            {shown.map((p) => {
              const use = p.speed_mbps ? Math.max(p.in_bps ?? 0, p.out_bps ?? 0) / (p.speed_mbps * 1e6) * 100 : null
              const open = p.name === selected
              return (
                <tr key={p.name} className={cx('border-t border-line [&>td]:px-3 [&>td]:py-2', open && 'bg-selected')}>
                  <td className="pl-4!"><button type="button" aria-pressed={open} onClick={() => onSelect(p.name)} className="min-h-9 text-left"><span className="font-mono wrap-anywhere text-action">{p.name}</span>{p.alias && <span className="block text-xs wrap-anywhere text-ink-2">{p.alias}</span>}</button></td>
                  <td className="whitespace-nowrap max-sm:hidden">{p.up ? <span className="inline-flex items-center gap-1.5 text-ok"><CircleCheck size={15} aria-hidden />{fmtCapacity(p.speed_mbps) || 'Com link'}</span> : <span className="inline-flex items-center gap-1.5 text-ink-2"><TriangleAlert size={15} aria-hidden />Sem link</span>}</td>
                  <td className="whitespace-nowrap">{p.up ? <><span className="block"><span className="text-ink-3">↓</span> {fmtBits(p.in_bps)}</span><span className="block"><span className="text-ink-3">↑</span> {fmtBits(p.out_bps)}</span></> : <span className="text-ink-3">Sem link</span>}</td>
                  <td className="max-sm:hidden">{use !== null && p.up && <span className="flex items-center gap-2"><span aria-hidden className="h-2 w-16 overflow-hidden rounded-full bg-surface-3"><span className={cx('block h-full rounded-full', use >= 80 ? 'bg-warn' : 'bg-(--chart-1)')} style={{ width: `${Math.min(100, Math.max(use, use > 0 ? 3 : 0))}%` }} /></span>{use > 0 && use < 1 ? '< 1' : Math.round(use)}%</span>}</td>
                  {counts && <td className={cx('max-sm:hidden', p.errors > 0 ? 'text-warn' : 'text-ink-2')}>{fmtNumber(p.errors)}</td>}
                </tr>
              )
            })}
          </tbody>
        </table>
        {!shown.length && <p className="px-4 py-4 text-sm text-ink-2">{words ? 'Nenhuma porta com esse nome.' : 'Nenhuma porta com link.'}</p>}
      </div>
      {!words && ports.length > on.length && <div className="border-t border-line px-4 py-2"><Button size="sm" look="quiet" onClick={() => setAll(!all)}>{all ? 'Esconder as portas sem link' : `Mostrar ${plural(ports.length - on.length, 'porta sem link', 'portas sem link')}`}</Button></div>}
    </Section>
  )
}

const dayName = new Intl.DateTimeFormat('pt-BR', { weekday: 'short', day: 'numeric' })

function Heat({ id, port }) {
  const ids = [port.in_id, port.out_id].filter(Boolean)
  const q = useQuery(historyQuery(id, 168, ids, 'hour'))
  const { days, top, peak } = byHour(q.data ? ids.map((i) => q.data.series[i] ?? []) : [])
  const level = (v) => (v === null ? 'transparent' : `var(--heat-${Math.min(5, Math.floor((v / (top || 1)) * 6))})`)
  return (
    <Section title={<>Uso de <span className="font-mono">{port.name}</span> por hora</>}>
      <p className="text-sm text-ink-2">{peak === null ? 'O horário de pico aparece depois do primeiro dia inteiro.' : `O pico costuma ser entre ${peak}h e ${(peak + 1) % 24}h.`}</p>
      <div role="img" aria-label={peak === null ? 'Uso por hora nos últimos 7 dias' : `Uso por hora nos últimos 7 dias. Pico às ${peak} horas.`} className="mt-4 grid grid-cols-[3.4rem_repeat(24,minmax(0,1fr))] items-center gap-[2px] text-xs text-ink-2">
        {days.map((d, i) => (
          <div key={i} className="contents">
            <span className="whitespace-nowrap">{i === 6 ? 'hoje' : dayName.format(d.day).replace('.', '').replace(',', '')}</span>
            {d.hours.map((v, h) => <span key={h} title={v === null ? undefined : `${h}h: ${fmtBits(v)}`} className={cx('h-5 rounded-[3px]', v === null && 'border border-line')} style={{ background: level(v) }} />)}
          </div>
        ))}
        <span />
        {[0, 6, 12, 18].map((h) => <span key={h} className="tnum col-span-6 pt-1 text-ink-3">{String(h).padStart(2, '0')}h</span>)}
      </div>
      {top > 0 && <p className="tnum mt-3 flex items-center gap-2 text-xs text-ink-2">0<span aria-hidden className="flex gap-[2px]">{[0, 1, 2, 3, 4, 5].map((n) => <span key={n} className="h-2 w-5 rounded-[2px]" style={{ background: `var(--heat-${n})` }} />)}</span>{fmtBits(top)}</p>}
    </Section>
  )
}

function Panels({ id, m }) {
  const filters = useFilters()
  const hours = PERIODS.some(([h]) => h === Number(filters.get('periodo'))) ? Number(filters.get('periodo')) : 6
  const busiest = m.ports.filter((p) => p.up).reduce((a, b) => (!a || total(b) > total(a) ? b : a), null)
  const [kept] = useState(busiest?.name) // the choice does not jump to another port at each reading
  const port = m.ports.find((p) => p.name === filters.get('porta')) ?? m.ports.find((p) => p.name === kept) ?? busiest ?? m.ports[0]
  const kinds = Object.keys(SENSORS).map((k) => [k, m.sensors.filter((s) => s.kind === k)]).filter(([, l]) => l.length)
  const choose = (porta) => filters.set({ porta })
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Segmented label="Período" value={hours} onChange={(h) => filters.set({ periodo: h === 6 ? null : h })} options={PERIODS.map(([value, label]) => ({ value, label }))} className="max-w-full overflow-x-auto *:shrink-0" />
        {m.ports.length > 0 && <Select aria-label="Porta" className="max-w-80" value={port.name} onChange={(e) => choose(e.target.value)}>{m.ports.map((p) => <option key={p.name} value={p.name}>{portName(p)}</option>)}</Select>}
      </div>
      {port && <Traffic id={id} port={port} hours={hours} zabbix={m.source === 'zabbix'} />}
      {kinds.length > 0 && <div className="grid grid-cols-[minmax(0,1fr)] gap-4 sm:grid-cols-2 xl:grid-cols-3">{kinds.map(([k, l]) => <Sensor key={k} id={id} kind={k} parts={l} hours={hours} />)}</div>}
      {port && <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 xl:grid-cols-[minmax(0,1.35fr)_minmax(0,1fr)]"><Ports ports={m.ports} selected={port.name} onSelect={choose} /><Heat id={id} port={port} /></div>}
      {m.source === 'zabbix' && <OtherItems id={id} hours={hours} />}
    </>
  )
}

const upFor = (s) => (s < 7200 ? plural(Math.floor(s / 60), 'minuto', 'minutos') : s < 172_800 ? plural(Math.floor(s / 3600), 'hora', 'horas') : plural(Math.floor(s / 86_400), 'dia', 'dias'))

/** By SNMP or through a Zabbix: each device has one source. */
function Source({ id, name, metrics, onDone }) {
  const [source, setSource] = useState(metrics.source || 'snmp')
  return (
    <div className="space-y-4">
      <Segmented label="De onde vêm as medidas" value={source} onChange={setSource} options={[{ value: 'snmp', label: 'SNMP direto' }, { value: 'zabbix', label: 'Zabbix' }]} />
      <p className="max-w-prose text-sm text-pretty text-ink-2">{source === 'snmp' ? 'A cada minuto, o Mimic lê no equipamento o tráfego das portas, o processador, a temperatura, o sinal e a luz das fibras, e guarda o histórico.' : 'O seu Zabbix continua coletando. O Mimic só lê de lá, e o histórico fica no Zabbix.'}</p>
      {source === 'snmp' ? <SnmpForm id={id} metrics={metrics} onDone={onDone} /> : <HostForm id={id} name={name} metrics={metrics} onDone={onDone} />}
    </div>
  )
}

/** What Mimic measures in a device. */
export function Monitoring({ id, name }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const q = useQuery({ queryKey: ['metrics', id], queryFn: ({ signal }) => api(`/devices/${id}/metrics`, { signal }), refetchInterval: (r) => (r.state.data?.source && !r.state.data.read_at && !r.state.data.sensors.length && !r.state.data.problem ? 4000 : 30_000) })
  const stop = async () => {
    if (await run(() => api(`/devices/${id}/metrics`, { method: 'DELETE' }), { refresh: snmpRefresh, success: 'Monitoramento desligado.' })) setRemoving(false)
  }
  return (
    <QueryState query={q} skeleton={<SkeletonRows rows={5} className="h-20" />}>
      {(m) => {
        if (!m.source) {
          if (!user.can_write) return <EmptyState icon={Activity} title="Monitoramento desligado">O Mimic não lê as medidas deste equipamento.</EmptyState>
          return <Section title="Ligar o monitoramento"><Source id={id} name={name} metrics={m} /></Section>
        }
        const zabbix = m.source === 'zabbix'
        const from = zabbix ? m.zabbix.name : 'SNMP'
        const stale = m.read_at && q.dataUpdatedAt - Date.parse(m.read_at) > (zabbix ? 15 : 5) * 60_000
        return (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-sm">
              <span className={cx('inline-flex items-center gap-2', (m.problem || stale) && 'text-warn')}>{m.problem || stale ? <TriangleAlert size={16} aria-hidden /> : <CircleCheck size={16} aria-hidden className="text-ok" />}{m.read_at ? `${from}, última leitura ${fmtAgo(m.read_at)}` : m.problem ? `${from} sem resposta` : 'Fazendo a primeira leitura'}</span>
              {(m.about || m.uptime_s > 0) && <span className="min-w-0 flex-1 basis-60 truncate text-ink-2" title={m.about}>{[m.about, m.uptime_s > 0 && `ligado há ${upFor(m.uptime_s)}`].filter(Boolean).join(', ')}</span>}
              {user.can_write && <span className="flex gap-1 sm:ml-auto"><Button size="sm" look="quiet" icon={Settings2} onClick={() => setEditing(!editing)}>Ajustar</Button><Button size="sm" look="quiet" onClick={() => setRemoving(true)}>Desligar</Button></span>}
            </div>
            {m.problem && <Notice tone="warn" title="A última leitura falhou">{m.problem}</Notice>}
            {editing && <Section title="Ajustar o monitoramento"><Source id={id} name={name} metrics={m} onDone={() => setEditing(false)} /></Section>}
            {zabbix && m.read_at && !m.ports.length && !m.sensors.length && <Notice title="Nenhuma porta ou medida conhecida">O Zabbix respondeu, mas os itens deste host têm nomes que o Mimic não reconhece. Procure por eles abaixo.</Notice>}
            {(m.ports.length > 0 || m.sensors.length > 0 || zabbix && m.read_at) && <Panels id={id} m={m} />}
            {removing && (
              <Dialog title="Desligar o monitoramento?" onClose={() => setRemoving(false)} footer={<><Button onClick={() => setRemoving(false)}>Cancelar</Button><Button look="danger" busy={busy} onClick={stop}>{m.source === 'zabbix' ? 'Desligar' : 'Desligar e apagar'}</Button></>}>
                <p>{zabbix ? `O Mimic para de ler ${name} no Zabbix. O histórico continua lá.` : `O Mimic para de ler ${name} por SNMP e apaga os gráficos dele. Não tem volta.`}</p>
              </Dialog>
            )}
          </div>
        )
      }}
    </QueryState>
  )
}
