import { useId, useLayoutEffect, useRef, useState } from 'react'
import { axisTime, nearest, pointTime, runs, ticks, times } from '../lib/chart'
import { cx } from './ui'

const line = (run, x, y) => run.map((p, i) => `${i ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[2]).toFixed(1)}`).join('')

function useWidth() {
  const ref = useRef(null)
  const [width, setWidth] = useState(0)
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setWidth(Math.floor(e.contentRect.width)))
    o.observe(ref.current)
    return () => o.disconnect()
  }, [])
  return [ref, width]
}

/**
 * Lines over time. series: [{name, color, points: [[seconds, lowest, mean, highest]]}]. The first one is filled.
 * changes are the moments when the configuration changed, and limit is a dashed line, such as the capacity.
 */
export function Chart({ label, series, from, to, step, scale, fmt, axis = fmt, height = 240, changes = [], limit }) {
  const [box, width] = useWidth()
  const fill = useId()
  const [at, setAt] = useState(null)
  const all = series.flatMap((s) => s.points)
  const span = to - from
  const peaks = step >= 300 // below this, each point is one reading
  const reach = limit && limit.value <= Math.max(...all.map((p) => p[3])) * 2.5 ? limit : null // far away it would crush the lines
  const marks = ticks(Math.min(...all.map((p) => p[peaks ? 1 : 2])), Math.max(reach?.value ?? -Infinity, ...all.map((p) => p[peaks ? 3 : 2])), scale, height < 160 ? 2 : 4)
  const names = marks.map(axis)
  const left = Math.max(...names.map((n) => n.length)) * 6.6 + 10
  const [top, bottom] = [reach ? 22 : 8, 24]
  const right = 8
  const x = (t) => left + ((t - from) / span) * (width - left - right)
  const y = (v) => top + (1 - (v - marks[0]) / (marks.at(-1) - marks[0])) * (height - top - bottom)
  const show = at !== null && series.map((s) => nearest(s.points, at, step))
  const point = show && show.find(Boolean)
  const move = (e) => {
    const r = e.currentTarget.getBoundingClientRect()
    setAt(from + ((e.clientX - r.left - left) / (width - left - right)) * span)
  }
  const key = (e) => {
    const d = { ArrowLeft: -1, ArrowRight: 1 }[e.key]
    if (!d) return
    e.preventDefault()
    setAt((t) => Math.min(to, Math.max(from, (point?.[0] ?? t ?? to) + d * Math.max(step, span / 120))))
  }
  return (
    <div ref={box} className="relative" style={{ height }}>
      {width > 0 && (
        // The keyboard moves the same reading line as the mouse.
         
        <svg role="img" aria-label={label} tabIndex={0} width={width} height={height} className="block touch-pan-y rounded-control" onPointerMove={move} onPointerDown={move} onPointerLeave={() => setAt(null)} onKeyDown={key} onBlur={() => setAt(null)}>
          <defs><linearGradient id={fill} x1="0" x2="0" y1="0" y2="1"><stop offset="0" stopColor={series[0].color} stopOpacity="0.38" /><stop offset="1" stopColor={series[0].color} stopOpacity="0.04" /></linearGradient></defs>
          {marks.map((m, i) => (
            <g key={m}>
              <line x1={left} x2={width - right} y1={y(m)} y2={y(m)} stroke="var(--line)" />
              <text x={left - 8} y={y(m)} dy="0.32em" textAnchor="end" className="tnum fill-ink-3 text-[12px]">{names[i]}</text>
            </g>
          ))}
          {times(from, to, Math.max(2, (width - left) / 90)).map((t) => <text key={t} x={Math.min(Math.max(x(t), left + 14), width - right - 16)} y={height - 5} textAnchor="middle" className="tnum fill-ink-3 text-[12px]">{axisTime(t, span)}</text>)}
          {series.map((s, i) => runs(s.points, step).map((run) => (
            <g key={`${s.name}${run[0][0]}`}>
              {i === 0 && run.length > 1 && <path d={`${line(run, x, y)}L${x(run.at(-1)[0])} ${y(marks[0])}L${x(run[0][0])} ${y(marks[0])}Z`} fill={`url(#${fill})`} />}
              {peaks && run.length > 1 && <path d={`${run.map((p, j) => `${j ? 'L' : 'M'}${x(p[0]).toFixed(1)} ${y(p[3]).toFixed(1)}`).join('')}${run.toReversed().map((p) => `L${x(p[0]).toFixed(1)} ${y(p[1]).toFixed(1)}`).join('')}Z`} fill={s.color} fillOpacity="0.16" />}
              {run.length > 1 ? <path d={line(run, x, y)} fill="none" stroke={s.color} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" /> : <circle cx={x(run[0][0])} cy={y(run[0][2])} r="2.5" fill={s.color} />}
            </g>
          )))}
          {reach && (
            <g>
              <line x1={left} x2={width - right} y1={y(reach.value)} y2={y(reach.value)} stroke="var(--ink-2)" strokeDasharray="4 4" />
              <text x={left} y={y(reach.value) - 7} className="fill-ink-2 text-[12px]">{reach.name}</text>
            </g>
          )}
          {changes.map((c) => <line key={c} x1={x(c)} x2={x(c)} y1={top} y2={height - bottom} stroke="var(--warn)" strokeWidth="2" strokeDasharray="6 5" />)}
          {at === null && series.map((s) => s.points.length > 0 && to - s.points.at(-1)[0] < Math.max(step * 2.5, 360) && <circle key={s.name} cx={x(s.points.at(-1)[0])} cy={y(s.points.at(-1)[2])} r="5" fill={s.color} stroke="var(--surface)" strokeWidth="2" />)}
          {point && (
            <g>
              <line x1={x(point[0])} x2={x(point[0])} y1={top} y2={height - bottom} stroke="var(--ink-3)" />
              {show.map((p, i) => p && <circle key={series[i].name} cx={x(p[0])} cy={y(p[2])} r="5" fill={series[i].color} stroke="var(--surface)" strokeWidth="2" />)}
            </g>
          )}
        </svg>
      )}
      {point && (
        <div role="status" className={cx('pointer-events-none absolute top-1 z-10 rounded-control border border-line-strong bg-surface-3 px-3 py-2 text-xs whitespace-nowrap shadow-lg', x(point[0]) > width / 2 ? '-translate-x-full' : '')} style={{ left: x(point[0]) + (x(point[0]) > width / 2 ? -12 : 12) }}>
          <p className="tnum text-ink-2">{pointTime(point[0], span, step)}</p>
          {show.map((p, i) => p && (
            <p key={series[i].name} className="mt-1 flex items-center gap-2">
              <span aria-hidden className="h-0.5 w-3 rounded-full" style={{ background: series[i].color }} />
              {series.length > 1 && <span className="text-ink-2">{series[i].name}</span>}
              <span className="tnum font-semibold">{fmt(p[2])}</span>
              {peaks && <span className="tnum text-ink-2">pico {fmt(p[3])}</span>}
            </p>
          ))}
        </div>
      )}
    </div>
  )
}
