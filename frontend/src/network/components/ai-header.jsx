import { useQuery } from '@tanstack/react-query'
import { overviewQuery } from '../lib/overview'
import { tokensQuery } from './ai-launch'
import { Tabs } from './ui'

/** Title and parts of the AI area. `on` is the part that is open. */
export function AiHeader({ on, className }) {
  const overview = useQuery(overviewQuery).data
  const tokens = useQuery(tokensQuery).data
  const r = overview?.reading
  const items = [
    ['casos', 'Casos', overview?.open_cases],
    ['achados', 'Achados', overview && Object.values(overview.counts).reduce((a, b) => a + b, 0)],
    ['fila', 'Fila de leitura', r && r.pendente + r.lendo + r.parcial],
    ['conexoes', 'Conexões', tokens?.items.filter((t) => !t.revoked_at).length],
  ]
  return (
    <header className={className}>
      <h1 className="text-xl font-semibold">IA</h1>
      <Tabs label="Seções da IA" className="mt-3" items={items.map(([key, label, count]) => ({ label, count, to: `/network/ia/${key}`, on: on === key }))} />
    </header>
  )
}
