import { useVirtualizer } from '@tanstack/react-virtual'
import { useEffect, useRef } from 'react'
import { cx } from './ui'

const MASK = /\[SEGREDO:[^\]\s]{1,60}\]/g

/** Splits a line in pieces to show masked values and the spans received. Text only, never HTML. */
export function linePieces(text, spans = []) {
  const chars = Array.from(text)
  const marks = spans.map((s) => ({ start: s.start, end: s.end, kind: s.kind ?? 'suspicion', span: s }))
  for (const m of text.matchAll(MASK)) {
    const start = Array.from(text.slice(0, m.index)).length
    marks.push({ start, end: start + Array.from(m[0]).length, kind: 'mask' })
  }
  marks.sort((a, b) => a.start - b.start || b.end - a.end)
  const out = []
  let at = 0
  for (const m of marks) {
    if (m.start < at || m.end <= m.start) continue
    if (m.start > at) out.push({ text: chars.slice(at, m.start).join(''), start: at })
    out.push({ text: chars.slice(m.start, m.end).join(''), start: m.start, kind: m.kind, span: m.span })
    at = m.end
  }
  if (at < chars.length || out.length === 0) out.push({ text: chars.slice(at).join(''), start: at })
  return out
}

const pieceLook = {
  mask: 'rounded-[3px] bg-mask px-0.5 text-ink-2',
  suspicion: 'rounded-[3px] bg-alta-bg px-0.5 font-medium text-alta underline decoration-wavy underline-offset-4',
}

export function ConfigLine({ number, text, spans, highlighted, sign, className, style, innerRef, index }) {
  return (
    <div
      ref={innerRef}
      data-index={index}
      data-line={number}
      style={style}
      className={cx(
        'flex font-mono text-sm leading-6',
        highlighted && 'bg-mark',
        sign === '+' && 'bg-add',
        sign === '-' && 'bg-del',
        className,
      )}
    >
      <span className="w-14 shrink-0 pr-3 text-right text-gutter select-none" aria-hidden>
        {number}
      </span>
      {sign !== undefined && <span className="w-4 shrink-0 select-none">{sign}</span>}
      <code data-text className="min-w-0 flex-1 pr-3 wrap-anywhere whitespace-pre-wrap">
        {linePieces(text, spans).map((p) => (
          <span key={p.start} data-start={p.start} className={pieceLook[p.kind]} title={p.span?.reason}>
            {p.text}
          </span>
        ))}
        {text === '' && '\u200b'}
      </code>
    </div>
  )
}

/** Short excerpt with the problem lines highlighted. */
export function Excerpt({ from, lines, start, end }) {
  return (
    <div className="py-1.5">
      {lines.map((text, i) => {
        const n = from + i
        return <ConfigLine key={n} number={n} text={text} highlighted={n >= start && n <= end} />
      })}
    </div>
  )
}

/** Whole configuration, virtualized. `lineAt(n)` returns the text or undefined while loading. */
export function ConfigViewer({ lineCount, lineAt, spansAt, highlight, goTo, onRange, className, label = 'Configuração' }) {
  const parent = useRef(null)
  // The virtualizer is read on every render on purpose, so the compiler rule does not apply.
  // eslint-disable-next-line react-hooks/incompatible-library
  const v = useVirtualizer({
    count: lineCount,
    getScrollElement: () => parent.current,
    estimateSize: () => 24,
    overscan: 30,
  })
  const items = v.getVirtualItems()
  const first = items[0]?.index
  const last = items[items.length - 1]?.index
  useEffect(() => {
    if (first !== undefined) onRange?.(first + 1, last + 1)
  }, [first, last, onRange])
  useEffect(() => {
    if (goTo?.line) v.scrollToIndex(Math.min(goTo.line, lineCount) - 1, { align: 'center' })
    // Only when the target changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [goTo])
  return (
    // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
    <div ref={parent} tabIndex={0} role="region" aria-label={label} className={cx('overflow-auto bg-code', className)}>
      <div style={{ height: v.getTotalSize(), position: 'relative' }}>
        {items.map((item) => {
          const n = item.index + 1
          const text = lineAt(n)
          return (
            <ConfigLine
              key={item.key}
              index={item.index}
              innerRef={v.measureElement}
              number={n}
              text={text ?? '…'}
              spans={spansAt?.(n)}
              highlighted={highlight && n >= highlight[0] && n <= highlight[1]}
              className="absolute top-0 left-0 w-full"
              style={{ transform: `translateY(${item.start}px)` }}
            />
          )
        })}
      </div>
    </div>
  )
}
