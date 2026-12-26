import { ChevronRight, Filter } from 'lucide-react'
import { Fragment, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link } from 'react-router'
import { useMedia } from '../lib/hooks'
import { cx } from './ui'
import { cellAriaLabel, cellTooltip, fmtFreePercent, openNetwork, STATE_META, STATE_ORDER } from './ip-meta'

function StateCue({ state, suggested }) {
  if (suggested) {
    return <span aria-hidden className="pointer-events-none absolute top-0.5 right-0.5 size-1.5 rounded-full bg-ok" />
  }
  if (state === 'reserva') {
    return <span aria-hidden className="pointer-events-none absolute inset-x-1 top-0.5 h-0.5 rounded-full bg-(color:--ip-reserved-line)" />
  }
  if (state === 'pool') {
    return <span aria-hidden className="pointer-events-none absolute inset-x-1 bottom-0.5 h-0.5 rounded-full bg-(color:--ip-pool-line)" />
  }
  if (state === 'subrede') {
    return <span aria-hidden className="pointer-events-none absolute right-0.5 bottom-0.5 size-1.5 border-r border-b border-(color:--ip-subnet-line)" />
  }
  return null
}

const IpCell = memo(function IpCell({
  cell,
  index,
  selected,
  isTabStop,
  suggested,
  emphasized,
  dimmed,
  registerRef,
  onSelect,
  onFocusIndex,
  onKeyDown,
}) {
  const meta = STATE_META[cell.state] ?? STATE_META.desconhecido
  const isFree = cell.state === 'livre'
  return (
    <button
      ref={(el) => registerRef(index, el)}
      type="button"
      tabIndex={isTabStop ? 0 : -1}
      aria-label={cellAriaLabel(cell, 'ip', suggested)}
      aria-pressed={selected}
      title={cellTooltip(cell, 'ip')}
      onClick={() => onSelect(cell, index)}
      onFocus={() => onFocusIndex(index)}
      onKeyDown={(e) => onKeyDown(e, index)}
      className={cx(
        'relative flex min-h-10 min-w-0 items-center justify-center rounded-[5px] border px-0.5 font-mono text-xs transition-opacity duration-100 select-none focus-visible:z-10 md:min-h-8.5',
        meta.cell,
        isFree ? 'font-semibold' : 'font-normal',
        suggested && 'bg-(color:--ip-suggest-bg) ring-1 ring-inset ring-ok',
        emphasized && 'ring-2 ring-ok',
        selected && 'z-10 ring-2 ring-action ring-offset-1 ring-offset-surface',
        dimmed && 'opacity-20',
      )}
    >
      <StateCue state={cell.state} suggested={suggested} />
      <span className="truncate">{cell.label}</span>
      {cell.state === 'desconhecido' && (
        <span aria-hidden className="pointer-events-none absolute right-0.5 bottom-0 text-[9px] leading-none text-ink-3">
          ?
        </span>
      )}
    </button>
  )
})

const BlockCell = memo(function BlockCell({
  cell,
  index,
  isTabStop,
  suggested,
  emphasized,
  dimmed,
  registerRef,
  onOpenBlock,
  onFocusIndex,
  onKeyDown,
}) {
  const meta = STATE_META[cell.state] ?? STATE_META.desconhecido
  const pct = Math.max(0, Math.min(100, cell.freePercent ?? 0))
  const hasFree = cell.state === 'livre' || cell.state === 'parcial'
  const statusText =
    cell.state === 'livre'
      ? '100% livre'
      : cell.state === 'parcial'
        ? `${fmtFreePercent(pct)} livre`
        : meta.label

  return (
    <button
      ref={(el) => registerRef(index, el)}
      type="button"
      tabIndex={isTabStop ? 0 : -1}
      aria-label={cellAriaLabel(cell, 'bloco', suggested)}
      title={cellTooltip(cell, 'bloco')}
      onClick={() => onOpenBlock(cell, index)}
      onFocus={() => onFocusIndex(index)}
      onKeyDown={(e) => onKeyDown(e, index)}
      className={cx(
        'group relative flex min-h-16 min-w-0 flex-col justify-between rounded-control border p-2 text-left transition-opacity duration-100 select-none focus-visible:z-10',
        meta.cell,
        suggested && 'bg-(color:--ip-suggest-bg) ring-1 ring-inset ring-ok',
        emphasized && 'ring-2 ring-ok',
        dimmed && 'opacity-20',
      )}
    >
      <div className="flex items-start justify-between gap-1">
        <span className="min-w-0 font-mono text-xs font-semibold wrap-anywhere">{cell.label}</span>
        <ChevronRight size={14} className="mt-0.5 shrink-0 opacity-60 transition-transform group-hover:translate-x-0.5" aria-hidden />
      </div>
      <div className="mt-1.5 space-y-1">
        <span className={cx('block text-[11px] leading-tight tnum', hasFree ? 'font-medium text-ok' : 'text-ink-2')}>
          {statusText}
        </span>
        <span aria-hidden className="block h-1 w-full overflow-hidden rounded-full bg-surface-3">
          <span className="block h-full rounded-full bg-ok" style={{ width: `${pct}%` }} />
        </span>
      </div>
    </button>
  )
})

function GridLegend({ counts, mode, onlyFree, onToggleOnlyFree }) {
  const items = STATE_ORDER.filter((s) => s === 'livre' || (counts[s] ?? 0) > 0)
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-line px-4 py-2.5">
      <ul aria-label="Legenda da grade" className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs">
        {items.map((state) => {
          const meta = STATE_META[state]
          const count = counts[state] ?? 0
          return (
            <li key={state} className="inline-flex items-center gap-1.5">
              <span aria-hidden className={cx('size-3 shrink-0 rounded-[3px] border', meta.swatch)} />
              <span className={state === 'livre' ? 'font-medium text-ok' : 'text-ink-2'}>{meta.label}</span>
              <span className="tnum text-ink-3">{count}</span>
            </li>
          )
        })}
      </ul>

      <button
        type="button"
        aria-pressed={onlyFree}
        onClick={onToggleOnlyFree}
        className={cx(
          'inline-flex h-8 shrink-0 items-center gap-1.5 rounded-control border px-2.5 text-xs font-medium transition-colors',
          onlyFree
            ? 'border-(color:--ip-free-line) bg-(color:--ip-free-bg) text-ok'
            : 'border-line-strong bg-surface text-ink-2 hover:bg-surface-3 hover:text-ink',
        )}
      >
        <Filter size={13} aria-hidden />
        {mode === 'bloco' ? 'Só com livres' : 'Só livres'}
      </button>
    </div>
  )
}

export function IpGrid({
  space,
  selectedKey,
  suggestedKeys,
  emphasizedKeys,
  focusRequestKey,
  onSelectCell,
  onOpenBlock,
}) {
  const isDesktop = useMedia('(min-width: 768px)')
  const [onlyFree, setOnlyFree] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const btnRefs = useRef([])
  const blockGridRef = useRef(null)

  const { flatCells, groupOffsets, keyToIndex } = useMemo(() => {
    const flat = []
    const offsets = []
    const map = new Map()
    for (const g of space.groups) {
      offsets.push(flat.length)
      for (const c of g.cells) {
        map.set(c.key, flat.length)
        flat.push(c)
      }
    }
    return { flatCells: flat, groupOffsets: offsets, keyToIndex: map }
  }, [space])

  const safeActive = activeIndex < flatCells.length ? activeIndex : 0

  useEffect(() => {
    const target = typeof focusRequestKey === 'string' ? focusRequestKey : focusRequestKey?.key
    if (!target) return
    const idx = keyToIndex.get(target)
    if (idx !== undefined) btnRefs.current[idx]?.focus()
  }, [focusRequestKey, keyToIndex])

  const registerRef = useCallback((idx, el) => {
    btnRefs.current[idx] = el
  }, [])

  const handleSelect = useCallback(
    (cell, idx) => {
      setActiveIndex(idx)
      onSelectCell(cell)
    },
    [onSelectCell],
  )

  const handleOpenBlock = useCallback(
    (cell, idx) => {
      setActiveIndex(idx)
      onOpenBlock(cell)
    },
    [onOpenBlock],
  )

  const getCols = useCallback(() => {
    if (space.mode === 'ip') return isDesktop ? 16 : 8
    const el = blockGridRef.current
    if (!el) return isDesktop ? 6 : 2
    const cols = getComputedStyle(el).gridTemplateColumns.split(' ').filter(Boolean).length
    return cols > 0 ? cols : 2
  }, [space.mode, isDesktop])

  const handleKeyDown = useCallback(
    (e, idx) => {
      const total = flatCells.length
      if (total === 0) return
      const cols = getCols()
      let next = null
      switch (e.key) {
        case 'ArrowRight':
          next = Math.min(total - 1, idx + 1)
          break
        case 'ArrowLeft':
          next = Math.max(0, idx - 1)
          break
        case 'ArrowDown':
          next = Math.min(total - 1, idx + cols)
          break
        case 'ArrowUp':
          next = Math.max(0, idx - cols)
          break
        case 'Home':
          next = e.ctrlKey ? 0 : idx - (idx % cols)
          break
        case 'End':
          next = e.ctrlKey ? total - 1 : Math.min(total - 1, idx - (idx % cols) + cols - 1)
          break
        case 'PageDown':
          next = Math.min(total - 1, idx + cols * 4)
          break
        case 'PageUp':
          next = Math.max(0, idx - cols * 4)
          break
        default:
          return
      }
      e.preventDefault()
      setActiveIndex(next)
      btnRefs.current[next]?.focus()
    },
    [flatCells.length, getCols],
  )

  return (
    <div className="overflow-hidden rounded-panel border border-line bg-surface">
      <GridLegend
        counts={space.counts}
        mode={space.mode}
        onlyFree={onlyFree}
        onToggleOnlyFree={() => setOnlyFree((v) => !v)}
      />

      <div className="space-y-5 p-3 sm:p-4">
        {space.mode === 'ip' ? (
          space.groups.map((group, gi) => {
            const offset = groupOffsets[gi]
            const freeInGroup = group.cells.reduce((acc, c) => acc + (c.state === 'livre' ? 1 : 0), 0)
            // One subnet takes the whole group: what is free in it only shows when it is opened.
            const first = group.cells[0].entry
            const subnet = first?.kind === 'interface' && first.prefix === group.prefix
            const showRowLabels = group.cells.length > 16
            return (
              <div key={group.prefix}>
                <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
                  <h3 className="font-mono text-xs font-semibold text-ink-2">{group.prefix}</h3>
                  {subnet ? (
                    <Link to={openNetwork(group.prefix)} className="text-xs font-medium text-action hover:underline">
                      Abrir a sub-rede para ver os livres
                    </Link>
                  ) : (
                    <span className={cx('text-xs tnum', freeInGroup > 0 ? 'font-medium text-ok' : 'text-ink-3')}>
                      {freeInGroup} {freeInGroup === 1 ? 'livre' : 'livres'} de {group.cells.length}
                    </span>
                  )}
                </div>
                <div
                  role="group"
                  aria-label={`Grade de endereços ${group.prefix}`}
                  className={cx(
                    'grid grid-cols-8 gap-1',
                    showRowLabels ? 'md:grid-cols-[2.75rem_repeat(16,minmax(0,1fr))]' : 'md:grid-cols-16',
                  )}
                >
                  {group.cells.map((cell, ci) => {
                    const idx = offset + ci
                    const isSuggested = suggestedKeys.has(cell.key)
                    const isEmphasized = emphasizedKeys?.has(cell.key) ?? false
                    const dimmed = onlyFree && cell.state !== 'livre'
                    return (
                      <Fragment key={cell.key}>
                        {showRowLabels && ci % 16 === 0 && (
                          <span
                            aria-hidden
                            className="hidden items-center justify-end pr-1.5 font-mono text-[11px] text-ink-3 select-none md:flex"
                          >
                            {cell.label.includes(':') ? `:${ci.toString(16)}` : `.${cell.label}`}
                          </span>
                        )}
                        <IpCell
                          cell={cell}
                          index={idx}
                          selected={selectedKey === cell.key}
                          isTabStop={idx === safeActive}
                          suggested={isSuggested}
                          emphasized={isEmphasized}
                          dimmed={dimmed}
                          registerRef={registerRef}
                          onSelect={handleSelect}
                          onFocusIndex={setActiveIndex}
                          onKeyDown={handleKeyDown}
                        />
                      </Fragment>
                    )
                  })}
                </div>
              </div>
            )
          })
        ) : (
          space.groups.map((group, gi) => {
            const offset = groupOffsets[gi]
            return (
              <div key={group.prefix}>
                <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
                  <h3 className="font-mono text-xs font-semibold text-ink-2">
                    Sub-blocos /{space.bits} em {group.prefix}
                  </h3>
                  <span className="text-xs text-ink-3">Clique num bloco para abrir</span>
                </div>
                <div
                  ref={gi === 0 ? blockGridRef : undefined}
                  role="group"
                  aria-label={`Grade de sub-blocos ${group.prefix}`}
                  className="grid grid-cols-2 gap-1.5 sm:grid-cols-4 md:grid-cols-6 xl:grid-cols-8"
                >
                  {group.cells.map((cell, ci) => {
                    const idx = offset + ci
                    const isSuggested = suggestedKeys.has(cell.key)
                    const isEmphasized = emphasizedKeys?.has(cell.key) ?? false
                    const dimmed = onlyFree && cell.state !== 'livre' && cell.state !== 'parcial'
                    return (
                      <BlockCell
                        key={cell.key}
                        cell={cell}
                        index={idx}
                        isTabStop={idx === safeActive}
                        suggested={isSuggested}
                        emphasized={isEmphasized}
                        dimmed={dimmed}
                        registerRef={registerRef}
                        onOpenBlock={handleOpenBlock}
                        onFocusIndex={setActiveIndex}
                        onKeyDown={handleKeyDown}
                      />
                    )
                  })}
                </div>
              </div>
            )
          })
        )}
      </div>
    </div>
  )
}
