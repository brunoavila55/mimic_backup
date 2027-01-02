import { useQuery } from '@tanstack/react-query'
import { ArrowUpToLine, Server } from 'lucide-react'
import { Link } from 'react-router'
import { AiHeader } from '../components/ai-header'
import { Button, CopyButton, Coverage, EmptyState, Page, QueryState, useAction } from '../components/ui'
import { api } from '../lib/api'
import { plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { roleLabel } from '../lib/labels'
import { useSession } from '../lib/session'

const ASK = 'Use o Mimic e leia a fila.'

/** The order in which the AI reads the configurations. */
export default function QueuePage() {
  useTitle('Fila de leitura')
  const { user } = useSession()
  const q = useQuery({ queryKey: ['queue'], queryFn: () => api('/queue'), refetchInterval: 15_000 })
  const { run, busy } = useAction()
  const first = (i) => run(() => api(`/queue/${i.id}/boost`, { method: 'POST' }), { refresh: ['queue'], success: `${i.device.name} vai ser o próximo.` })
  return (
    <Page>
      <AiHeader on="fila" />
      <QueryState query={q}>
        {(d) => {
          const items = d.items.filter((i) => i.status !== 'lido')
          if (!items.length) return <EmptyState icon={Server} title={d.counts.lido ? 'Tudo lido' : 'A fila está vazia'}>{d.counts.lido ? 'Uma versão nova entra aqui quando o backup muda.' : 'Os equipamentos entram na fila depois do primeiro backup.'}</EmptyState>
          return (
            <>
              <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 text-sm">
                <p className="max-w-prose text-ink-2">{d.counts.lido > 0 && `${plural(d.counts.lido, 'equipamento já foi lido', 'equipamentos já foram lidos')}. `}Para a IA ler {d.counts.lido > 0 ? 'os outros' : 'os backups'}, cole este pedido na conversa: <span className="text-ink">“{ASK}”</span></p>
                <CopyButton text={ASK} label="Copiar pedido" size="md" />
              </div>
              <ol className="overflow-hidden rounded-panel border border-line bg-surface">
                {items.map((i, n) => (
                  <li key={i.id} className="flex min-h-14 items-center gap-3 border-b border-line px-4 py-2 text-sm last:border-0">
                    <span className="tnum w-7 text-right text-ink-3">{n + 1}</span>
                    <span className="min-w-0 flex-1">
                      <Link to={`/network/equipamentos/${i.device.id}`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{i.device.name}</Link>
                      <span className="block text-xs text-ink-2">{i.boosted ? 'Passado para a frente' : (i.path_name ?? roleLabel[i.device.role])}</span>
                    </span>
                    <Coverage value={i.coverage} reading={i.status} />
                    {user.can_write && n > 0 && i.status !== 'lendo' && <Button size="sm" look="quiet" icon={ArrowUpToLine} disabled={busy} aria-label={`Ler ${i.device.name} primeiro`} onClick={() => first(i)}><span className="max-sm:hidden">Ler primeiro</span></Button>}
                  </li>
                ))}
              </ol>
            </>
          )
        }}
      </QueryState>
    </Page>
  )
}
