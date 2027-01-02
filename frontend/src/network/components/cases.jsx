import { useQuery } from '@tanstack/react-query'
import { Ban, Check, CircleDashed, LoaderCircle, TriangleAlert } from 'lucide-react'
import { Link } from 'react-router'
import { api } from '../lib/api'
import { fmtDay } from '../lib/format'
import { providerLabel } from '../lib/providers'
import { cx } from './ui'

/** Problems investigated by the AI. While one is being investigated, the screen follows it. */
export const casesQuery = (device) => ({
  queryKey: ['cases', device ?? null],
  queryFn: () => api(`/cases${device ? `?device_id=${device}` : ''}`),
  refetchInterval: (q) => (q.state.data?.items.some((c) => c.active) ? 5_000 : 30_000),
})
export const isOpen = (c) => c.status === 'investigando' || c.status === 'aguardando'

const look = {
  active: [LoaderCircle, 'text-action', 'Investigando'],
  stopped: [CircleDashed, 'text-ink-3', 'Sem conclusão'],
  fix: [TriangleAlert, 'text-warn', 'Falta aplicar'],
  waiting: [TriangleAlert, 'text-warn', 'Falta resolver'],
  resolvido: [Check, 'text-ok', 'Resolvido'],
  descartado: [Ban, 'text-ink-3', 'Não era isso'],
}
const stage = (c) => (c.status === 'investigando' ? (c.active ? 'active' : 'stopped') : c.status === 'aguardando' ? (c.has_fix ? 'fix' : 'waiting') : c.status)

export function CaseStatus({ value }) {
  const [Icon, color, label] = look[stage(value)]
  return <span className={cx('inline-flex items-center gap-1.5 text-sm whitespace-nowrap', color)}><Icon size={16} className={cx('shrink-0', value.active && 'animate-spin')} aria-hidden />{label}</span>
}

const names = (c) => c.devices.map((d) => d.name).join(', ')
const th = 'border-b border-line py-2 pr-4 text-xs text-ink-3'
const td = 'border-b border-line py-3 pr-4 align-top'

export function CaseTable({ items }) {
  return (
    <table className="w-full border-separate border-spacing-0 text-sm" aria-label="Casos">
      <thead className="max-md:sr-only"><tr><th scope="col" className={cx(th, 'w-[34%]')}>Problema</th><th scope="col" className={th}>Causa</th><th scope="col" className={cx(th, 'w-36')}>Situação</th><th scope="col" className={cx(th, 'w-32')}>Investigado por</th><th scope="col" className={cx(th, 'w-28')}>Quando</th></tr></thead>
      <tbody>
        {items.map((c) => (
          <tr key={c.id} className="max-md:block max-md:border-b max-md:border-line max-md:py-3 max-md:*:block max-md:*:border-0 max-md:*:py-0.5">
            <th scope="row" className={td}>
              <Link to={`/network/ia/casos/${c.id}`} className="font-medium wrap-anywhere text-action hover:underline">{c.problem}</Link>
              <span className="block font-mono text-xs wrap-anywhere text-ink-2">{names(c)}</span>
            </th>
            <td className={cx(td, 'wrap-anywhere text-ink-2', !c.cause && 'max-md:hidden!')}>{c.cause || <span className="text-ink-3">Ainda não registrada</span>}</td>
            <td className={td}><CaseStatus value={c} /></td>
            <td className={cx(td, 'text-ink-2')}>{providerLabel(c.provider)}</td>
            <td className={cx(td, 'text-ink-2')}>{fmtDay(c.updated_at)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

/** Cases of one device, or nothing when there are none. */
export function DeviceCases({ id }) {
  const items = useQuery(casesQuery(id)).data?.items ?? []
  return items.length > 0 && <div><h2 className="mb-2 text-base font-semibold">Casos investigados</h2><CaseTable items={items} /></div>
}
