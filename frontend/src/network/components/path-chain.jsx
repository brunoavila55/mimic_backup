import { CircleDashed } from 'lucide-react'
import { Fragment } from 'react'
import { Link } from 'react-router'
import { readingLabel } from '../lib/labels'
import { cx, SeverityIcon } from './ui'

/** Devices of a path in order, joined by a line: solid for main, dashed for reserve. */
export function PathChain({ hops, kind }) {
  return (
    <ol className="flex items-center overflow-x-auto py-1">
      {hops.map((h, i) => {
        const unread = !['lido', 'sem_backup', 'oculto'].includes(h.reading)
        return (
          <Fragment key={i}>
            {i > 0 && <li aria-hidden className={cx('w-5 shrink-0 border-t-2 lg:w-8', kind === 'reserva' ? 'border-dashed border-line-strong' : 'border-line-strong')} />}
            <li className="shrink-0">
              <Link
                to={h.worst_severity ? `/network/ia/achados?equipamento=${h.device.id}` : `/network/equipamentos/${h.device.id}`}
                title={h.worst_severity ? 'Ver achados deste equipamento' : readingLabel[h.reading]}
                className="inline-flex h-8 items-center gap-1.5 rounded-control border border-line bg-surface px-2.5 font-mono text-sm hover:border-line-strong hover:bg-surface-2 max-md:h-10"
              >
                {h.worst_severity && <SeverityIcon severity={h.worst_severity} size={15} />}
                {h.device.name}
                {unread && (
                  <>
                    <CircleDashed size={14} className="text-ink-3" aria-hidden />
                    <span className="sr-only">, ainda não lido por completo</span>
                  </>
                )}
              </Link>
            </li>
          </Fragment>
        )
      })}
    </ol>
  )
}
