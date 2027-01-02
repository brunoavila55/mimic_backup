import { useQuery } from '@tanstack/react-query'
import { CircleCheck, CircleDashed, Server, X } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { AiHeader } from '../components/ai-header'
import { myConnections, tokensQuery } from '../components/ai-launch'
import { devicesQuery } from '../components/device-picker'
import { Block, Button, buttonClass, CopyButton, cx, Dialog, Page, QueryState, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtAgo, fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { PROVIDERS, providerLabel } from '../lib/providers'
import { useSession } from '../lib/session'

const permission = (t) => (t.scope === 'read' ? 'Só ler' : 'Ler e registrar')

function Card({ id, token, onDisconnect }) {
  const facts = token && [['Última consulta', token.last_used_at ? fmtAgo(token.last_used_at) : 'Nenhuma ainda'], ['Permissão', permission(token)], ['Por onde', providerLabel(token.provider)]]
  return (
    <section className="flex flex-[1_1_21rem] flex-col gap-3 rounded-panel border border-line bg-surface p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-semibold">{PROVIDERS[id].label}</h2>
        {token ? <span className="inline-flex items-center gap-1.5 text-sm text-ok"><CircleCheck size={16} aria-hidden />Conectado</span> : <span className="inline-flex items-center gap-1.5 text-sm text-ink-3"><CircleDashed size={16} aria-hidden />Não conectado</span>}
      </div>
      {token ? (
        <dl className="flex flex-wrap gap-x-6 gap-y-3 text-sm">{facts.map(([k, v]) => <div key={k} className="flex-[1_1_8rem]"><dt className="text-xs text-ink-3">{k}</dt><dd className="mt-0.5">{v}</dd></div>)}</dl>
      ) : <p className="text-sm text-ink-2">Use a sua própria conta do {PROVIDERS[id].label}. Leva uns dois minutos.</p>}
      <div className="mt-auto flex flex-wrap gap-2">
        <Link to={`/network/ia/conectar?ia=${id}`} className={buttonClass(token ? 'secondary' : 'primary')}>{token ? 'Como usar no celular' : 'Conectar'}</Link>
        {token && <Button look="quiet" onClick={() => onDisconnect(token)}>Desconectar</Button>}
      </div>
    </section>
  )
}

function Rules({ title, icon: Icon, tone, items }) {
  return (
    <Block title={title} className="flex-[1_1_21rem]">
      <ul className="text-sm">{items.map((t) => <li key={t} className="flex gap-2.5 border-b border-line py-2.5"><Icon size={18} className={cx('mt-px shrink-0', tone)} aria-hidden />{t}</li>)}</ul>
    </Block>
  )
}

/** Which AIs are connected and what they can reach. */
export default function ConnectionsPage() {
  useTitle('Conexões de IA')
  const { user } = useSession()
  const q = useQuery({ ...tokensQuery, refetchInterval: 30_000 })
  const devices = useQuery(devicesQuery).data?.items ?? []
  const visible = devices.filter((d) => d.reading !== 'oculto').length
  const { run, busy } = useAction()
  const [removing, setRemoving] = useState(null)
  const disconnect = async () => {
    if (await run(() => api(`/mcp-tokens/${removing.id}/revoke`, { method: 'POST' }), { refresh: ['mcp-tokens'], success: `“${removing.name}” não acessa mais.` })) setRemoving(null)
  }
  return (
    <Page>
      <AiHeader on="conexoes" />
      <QueryState query={q}>
        {(d) => {
          const mine = myConnections(d.items, user.id)
          const shown = [mine.claude?.id, mine.chatgpt?.id]
          const others = d.items.filter((t) => !t.revoked_at && !shown.includes(t.id))
          return (
            <>
              <div className="flex flex-wrap gap-4">
                <Card id="claude" token={mine.claude} onDisconnect={setRemoving} />
                <Card id="chatgpt" token={mine.chatgpt} onDisconnect={setRemoving} />
              </div>
              <Block title="Endereço do Mimic para conectar">
                <p className="text-sm text-ink-2">Cada pessoa da equipe conecta a própria conta, com o usuário dela no Mimic.</p>
                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <code className="min-w-0 flex-[0_1_30rem] rounded-control border border-line bg-code px-4 py-2.5 font-mono text-sm wrap-anywhere">{d.mcp_url}</code>
                  <CopyButton text={d.mcp_url} size="md" />
                  <Link to="/network/ia/conectar" className={buttonClass()}>Ver passo a passo</Link>
                </div>
              </Block>
              {others.length > 0 && (
                <Block title="Outras conexões">
                  <ul className="overflow-hidden rounded-panel border border-line bg-surface text-sm">
                    {others.map((t) => (
                      <li key={t.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 last:border-0">
                        <span className="min-w-0 flex-1 basis-52"><span className="font-medium">{t.name}</span><span className="block text-xs text-ink-2">{providerLabel(t.provider)}, {permission(t).toLowerCase()}, criada por {t.created_by_name}</span></span>
                        <span className="text-ink-2">{t.last_used_at ? `Usada ${fmtAgo(t.last_used_at)}` : 'Nunca usada'}</span>
                        {(t.created_by === user.id || user.can_manage_users) && <Button size="sm" look="quiet" onClick={() => setRemoving(t)}>Desconectar</Button>}
                      </li>
                    ))}
                  </ul>
                </Block>
              )}
            </>
          )
        }}
      </QueryState>
      <div className="flex flex-wrap gap-x-10 gap-y-7">
        <Rules title="O que a IA pode fazer" icon={CircleCheck} tone="text-ok" items={['Ler os backups, sem as senhas', 'Consultar o log e o estado de um MikroTik na hora', 'Registrar casos, achados, inventário e ligações no Mimic']} />
        <Rules title="O que ela nunca faz" icon={X} tone="text-danger" items={['Alterar ou reiniciar um equipamento', 'Ver senhas e chaves', 'Ler equipamento que você não liberou']} />
      </div>
      {devices.length > 0 && (
        <section className="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-5 text-sm">
          <div><p className="font-semibold">{fmtNumber(visible)} de {plural(devices.length, 'equipamento liberado', 'equipamentos liberados')} para a IA</p>{visible < devices.length && <p className="text-ink-2">{devices.length - visible === 1 ? 'O outro não aparece' : `Os outros ${fmtNumber(devices.length - visible)} não aparecem`} para ela.</p>}</div>
          {visible < devices.length && <Link to="/network/equipamentos?leitura=oculto" className={buttonClass()}><Server size={16} aria-hidden />Ver os que estão ocultos</Link>}
        </section>
      )}
      {removing && (
        <Dialog title={`Desconectar ${removing.name}?`} onClose={() => setRemoving(null)} footer={<><Button onClick={() => setRemoving(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={disconnect}>Desconectar</Button></>}>
          <p>Ela para de consultar o Mimic agora. Para voltar, é preciso conectar de novo.</p>
        </Dialog>
      )}
    </Page>
  )
}
