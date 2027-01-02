import { useQuery } from '@tanstack/react-query'
import { ExternalLink, Sparkles } from 'lucide-react'
import { Link } from 'react-router'
import { AiHeader } from '../components/ai-header'
import { CaseTable, casesQuery } from '../components/cases'
import { Checks } from '../components/case-checks'
import { Block, buttonClass, CopyButton, Page, QueryState } from '../components/ui'
import { api } from '../lib/api'
import { useTitle } from '../lib/hooks'
import { claudeUrl, providerLabel } from '../lib/providers'

const ASKS = [
  ['Investigar um problema', 'Use o Mimic e investigue: [o que está acontecendo, onde e desde quando].'],
  ['Ver o que mudou', 'Use o Mimic e diga o que mudou na rede hoje e o que pode causar problema.'],
  ['Procurar problemas na rede', 'Use o Mimic e analise a rede.'],
]

/** What the AI is doing now. The answers of the devices are not stored, only what was asked. */
function Live({ item }) {
  const q = useQuery({ queryKey: ['case', item.id], queryFn: () => api(`/cases/${item.id}`), refetchInterval: 5_000 })
  const who = providerLabel(item.provider)
  return (
    <section className="flex flex-wrap items-start gap-x-10 gap-y-3 rounded-panel border border-action p-5">
      <div className="min-w-0 flex-[1_1_18rem] text-sm">
        <h2 className="flex items-center gap-2 text-base font-semibold text-action"><Sparkles size={18} aria-hidden />{who} está consultando a rede</h2>
        <p className="mt-1 wrap-anywhere"><Link to={`/network/ia/casos/${item.id}`} className="font-medium text-action hover:underline">{item.problem}</Link></p>
        <p className="text-ink-2">Pedido de {item.asked_by}. A causa aparece aqui quando a IA concluir.</p>
      </div>
      <div className="min-w-0 flex-[2_1_22rem]">{q.data && <Checks items={q.data.checks.slice(-5)} short />}</div>
    </section>
  )
}

export default function CasesPage() {
  useTitle('Casos')
  const q = useQuery(casesQuery())
  return (
    <Page>
      <AiHeader on="casos" />
      <QueryState query={q}>
        {(d) => (
          <>
            {d.items.filter((c) => c.active).map((c) => <Live key={c.id} item={c} />)}
            <Block title="Pedidos prontos">
              <p className="text-sm text-ink-2">Copie, complete e cole na conversa do Claude ou do ChatGPT.</p>
              <ul>
                {ASKS.map(([title, text]) => (
                  <li key={title} className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b border-line py-3 text-sm">
                    <div className="min-w-0 flex-[1_1_22rem]"><p className="font-semibold">{title}</p><p className="text-ink-2">{text}</p></div>
                    <div className="flex flex-wrap gap-2"><CopyButton text={text} look="quiet" size="md" /><a href={claudeUrl(text)} target="_blank" rel="noreferrer" className={buttonClass()}>Abrir no Claude<ExternalLink size={16} aria-hidden /></a></div>
                  </li>
                ))}
              </ul>
            </Block>
            <Block title="Casos">
              {d.items.length ? <CaseTable items={d.items} /> : <p className="text-sm text-ink-2">Nenhum caso ainda. Quando você pedir para a IA investigar um problema, o caso fica guardado aqui.</p>}
              <p className="mt-3 text-sm text-ink-3">O Claude e o ChatGPT consultam estes casos quando um problema parecido aparece.</p>
            </Block>
          </>
        )}
      </QueryState>
    </Page>
  )
}
