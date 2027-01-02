import { useVirtualizer } from '@tanstack/react-virtual'
import { ArrowDown, ArrowUp } from 'lucide-react'
import { useMemo, useRef } from 'react'
import { cx } from './ui'

const compare = (a, b) => {
  if (a === b) return 0
  if (a === null || a === undefined || a === '') return 1
  if (b === null || b === undefined || b === '') return -1
  return typeof a === 'string' ? a.localeCompare(b, 'pt-BR', { numeric: true }) : a < b ? -1 : 1
}

/**
 * Sortable table with a fixed header. Only visible rows are rendered above 200 rows.
 * columns: [{key, label, value(row), cell(row), width, hide, head}]; `head` replaces the sort button ; the first column names the row.
 */
export function DataTable({ columns, rows, sort, onSort, rowKey = (r) => r.id, label, rowHeight = 48, marked }) {
  const parent = useRef(null)
  const [key, dir] = (sort || columns[0].key).split(':')
  const sorted = useMemo(() => {
    const col = columns.find((c) => c.key === key) ?? columns[0]
    const value = col.value ?? ((r) => r[col.key])
    const out = rows.slice().sort((a, b) => compare(value(a), value(b)))
    return dir === 'desc' ? out.reverse() : out
  }, [rows, columns, key, dir])
  const virtual = sorted.length > 200
  // The virtualizer is read on every render on purpose.
  // eslint-disable-next-line react-hooks/incompatible-library
  const v = useVirtualizer({ count: sorted.length, getScrollElement: () => parent.current, estimateSize: () => rowHeight, overscan: 12, enabled: virtual })
  const items = virtual ? v.getVirtualItems() : sorted.map((_, index) => ({ index }))
  const before = virtual && items.length ? items[0].start : 0
  const after = virtual && items.length ? v.getTotalSize() - items[items.length - 1].end : 0
  return (
    <div ref={parent} className={cx('min-h-0 flex-1 overflow-auto', virtual && 'max-md:max-h-[80dvh]')}>
      <table className="w-full border-separate border-spacing-0 text-sm" aria-label={label} aria-rowcount={sorted.length}>
        <thead>
          <tr>
            {columns.map((c) => {
              const on = c.key === key
              return (
                <th key={c.key} scope="col" aria-sort={on ? (dir === 'desc' ? 'descending' : 'ascending') : undefined} style={{ width: c.width }} className={cx('sticky top-0 z-10 border-b border-line bg-canvas text-left text-xs', c.hide)}>
                  {c.head ?? <button type="button" onClick={() => onSort(on && dir !== 'desc' ? `${c.key}:desc` : c.key)} className="flex h-9 w-full items-center gap-1 px-3 whitespace-nowrap text-ink-3 -outline-offset-2 hover:text-ink">
                    {c.label}
                    {on && (dir === 'desc' ? <ArrowDown size={14} aria-hidden /> : <ArrowUp size={14} aria-hidden />)}
                  </button>}
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {before > 0 && <tr aria-hidden><td colSpan={columns.length} style={{ height: before }} /></tr>}
          {items.map(({ index }) => {
            const row = sorted[index]
            return (
              <tr key={rowKey(row)} aria-rowindex={index + 1} style={{ height: rowHeight }} className={marked?.(row) ? 'bg-selected' : 'hover:bg-surface'}>
                {columns.map((c) => (
                  <td key={c.key} className={cx('border-b border-line px-2 py-1.5 first:pl-4 lg:first:pl-6', c.hide)}>
                    {c.cell ? c.cell(row) : row[c.key]}
                  </td>
                ))}
              </tr>
            )
          })}
          {after > 0 && <tr aria-hidden><td colSpan={columns.length} style={{ height: after }} /></tr>}
        </tbody>
      </table>
    </div>
  )
}
