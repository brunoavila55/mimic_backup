import { CircleCheck, CircleDashed, CircleX, TriangleAlert } from 'lucide-react'
import { fmtDay } from '../lib/format'
import { checkLabel } from '../lib/labels'

const time = new Intl.DateTimeFormat('pt-BR', { timeStyle: 'short' })

/** Queries recorded by the server. `result` is the summary that the AI wrote. */
export function Checks({ items, short }) {
  if (!items.length) return <p className="text-sm text-ink-2">Nenhum equipamento consultado ainda.</p>
  return (
    <ol className="text-sm">
      {items.map((k) => {
        const [Icon, color, text] = k.failed ? [CircleX, 'text-danger', 'O equipamento não respondeu.'] : k.alert ? [TriangleAlert, 'text-warn', k.result] : k.result ? [CircleCheck, 'text-ok', k.result] : [CircleDashed, 'text-ink-3', '']
        const what = <>{checkLabel[k.kind] ?? k.kind}{k.target && <>{k.kind !== 'comando' && ' '}<span className="font-mono">{k.target}</span></>}</>
        if (short) return <li key={k.id} className="flex min-h-8 items-center gap-4"><span className="tnum font-mono text-ink-3">{time.format(new Date(k.at))}</span><span className="min-w-0 wrap-anywhere">{what} {k.kind === 'comando' ? 'em' : 'de'} <span className="font-mono">{k.device}</span>{k.failed && <span className="text-danger">, sem resposta</span>}</span></li>
        return (
          <li key={k.id} className="flex gap-3 border-b border-line py-2.5">
            <Icon size={18} className={`mt-0.5 shrink-0 ${color}`} aria-hidden />
            <div className="min-w-0 wrap-anywhere"><p className="font-medium">{what}</p>{text && <p className="text-ink-2">{text}</p>}<p className="text-xs text-ink-3"><span className="font-mono">{k.device}</span>, {fmtDay(k.at)}</p></div>
          </li>
        )
      })}
    </ol>
  )
}
