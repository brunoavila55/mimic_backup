import { useQuery } from '@tanstack/react-query'
import { CircleCheck, ExternalLink, LoaderCircle } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { Button, buttonClass, CommandBlock, Field, Input, Notice, PageHeader, Segmented, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtAgo } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { PROVIDERS } from '../lib/providers'
import { useSession } from '../lib/session'

function Step({ n, title, children }) {
  return (
    <li className="grid grid-cols-[2rem_minmax(0,1fr)] gap-x-3">
      <span className="grid size-8 place-items-center rounded-full border border-line-strong bg-surface text-sm font-semibold" aria-hidden>{n}</span>
      <div className="pb-7">
        <h2 className="pt-0.5 text-lg font-semibold">{title}</h2>
        <div className="mt-2 space-y-3">{children}</div>
      </div>
    </li>
  )
}

const underline = 'underline underline-offset-4'

function Status({ token, waiting }) {
  return (
    <div role="status">
      {token ? (
        <Notice tone="ok" title="Conectado">
          {token.last_used_at ? `Última consulta ${fmtAgo(token.last_used_at)}. ` : ''}Para desconectar, use as <Link to="/configuracoes" className={underline}>Configurações</Link>.
        </Notice>
      ) : (
        waiting && <Notice><span className="inline-flex items-center gap-2"><LoaderCircle size={16} className="animate-spin" aria-hidden /> {waiting}</span></Notice>
      )}
    </div>
  )
}

function WebSteps({ id, tokens, url }) {
  const { user } = useSession()
  const p = PROVIDERS[id]
  const mine = tokens.find((t) => t.provider === id && t.created_by === user.id && !t.revoked_at)
  return (
    <>
      {p.warning && <Notice tone="warn" title={`O ${p.label} pode não funcionar no Brasil`} className="mb-6">{p.warning}</Notice>}
      <ol>
        <Step n={1} title="Copie o endereço">
          <CommandBlock label="Endereço do Mimic" text={url} />
        </Step>
        <Step n={2} title={`Adicione no ${p.label}`}>
          <ul className="list-disc space-y-1 pl-5 text-sm">{p.steps.map((t) => <li key={t}>{t}</li>)}</ul>
          <a href={p.href} target="_blank" rel="noreferrer" className={buttonClass('primary')}>{p.open}<ExternalLink size={16} aria-hidden /></a>
          {p.note && <p className="text-sm text-ink-2">{p.note}</p>}
        </Step>
        <Step n={3} title="Autorize com o seu usuário">
          <p className="text-sm">O {p.label} abre uma tela do Mimic. Entre com o seu usuário daqui, o mesmo de sempre, e clique em Autorizar.</p>
          <Notice>Faça este passo na rede interna ou na VPN. É só uma vez: depois funciona de qualquer lugar.</Notice>
          <Status token={mine} waiting={`Esperando a autorização do ${p.label}`} />
        </Step>
        <Step n={4} title="Use pelo celular, de qualquer lugar">
          <p className="text-sm">{p.phone}</p>
          <CommandBlock label="Exemplo de pedido" text="Use o Mimic e veja o que pode estar errado no POP Centro. Mostre as linhas da configuração e como corrigir." />
          <p className="text-sm text-ink-2">A resposta vem dos backups enviados. Ela não mostra se um link está caído agora.</p>
        </Step>
      </ol>
    </>
  )
}

function CodeSteps({ tokens, url, created, setCreated }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [name, setName] = useState(`Claude Code de ${user.name}`)
  const [scope, setScope] = useState(user.can_write ? 'read_write' : 'read')
  const mine = tokens.find((t) => t.id === created?.id)
  const connected = mine?.last_used_at
  const others = tokens.filter((t) => !t.provider && t.last_used_at && !t.revoked_at)

  const create = async (e) => {
    e.preventDefault()
    const r = await run(() => api('/mcp-tokens', { method: 'POST', body: { name: name.trim(), scope } }), { refresh: ['mcp-tokens'] })
    if (r) setCreated(r)
  }
  return (
      <ol>
        <Step n={1} title="Crie um token">
          {created ? (
            <p className="flex items-center gap-2 text-sm"><CircleCheck size={18} className="text-ok" aria-hidden /> Token “{created.name}” criado.</p>
          ) : (
            <form onSubmit={create} className="space-y-3">
              <Field label="Nome" hint="Para você reconhecer depois. Crie um por pessoa.">{(p) => <Input {...p} value={name} maxLength={80} onChange={(e) => setName(e.target.value)} required />}</Field>
              <div>
                <Segmented label="O que ele pode fazer" value={scope} onChange={setScope} options={[...(user.can_write ? [{ value: 'read_write', label: 'Ler e registrar' }] : []), { value: 'read', label: 'Só consultar' }]} />
                <p className="mt-1 text-xs text-ink-3">{scope === 'read' ? 'Consulta inventário, ligações e achados. Não grava nada.' : 'Necessário para ler a fila e registrar achados. Nunca apaga nada.'}</p>
              </div>
              <Button type="submit" look="primary" busy={busy}>Criar token</Button>
            </form>
          )}
        </Step>
        <Step n={2} title="Rode este comando no terminal">
          {created ? (
            <>
              <CommandBlock label="Terminal onde você usa o Claude Code" text={`claude mcp add --transport http mimic ${url} \\\n  --header "Authorization: Bearer ${created.token}"`} />
              <Notice tone="warn">Copie agora. O token não aparece de novo. Se perder, crie outro e revogue este em <Link to="/configuracoes" className="underline underline-offset-4">Configurações</Link>.</Notice>
            </>
          ) : (
            <p className="text-sm text-ink-2">O comando aparece aqui assim que você criar o token.</p>
          )}
        </Step>
        <Step n={3} title="Abra o Claude Code e peça">
          <CommandBlock label="Para ler os backups na ordem dos caminhos" text="Use o mimic e leia a fila." />
          <CommandBlock label="Depois, para procurar problemas entre os equipamentos" text="Use o mimic e analise a rede." />
          <div role="status">
            {connected ? (
              <Notice tone="ok" title="Conectado">Primeira chamada recebida {fmtAgo(mine.last_used_at)}. Acompanhe a leitura na <Link to="/" className="underline underline-offset-4">Visão geral</Link>.</Notice>
            ) : created ? (
              <Notice><span className="inline-flex items-center gap-2"><LoaderCircle size={16} className="animate-spin" aria-hidden /> Esperando a primeira chamada</span></Notice>
            ) : (
              others.length > 0 && <p className="text-sm text-ink-2">Já conectado: {others.map((t) => `${t.name} (${fmtAgo(t.last_used_at)})`).join(', ')}.</p>
            )}
          </div>
        </Step>
      </ol>
  )
}

export default function ConnectPage() {
  useTitle('Conectar sua IA')
  const { get, set } = useFilters()
  const id = PROVIDERS[get('ia')] ? get('ia') : 'claude'
  const [created, setCreated] = useState(null)
  const q = useQuery({ queryKey: ['mcp-tokens'], queryFn: () => api('/mcp-tokens'), refetchInterval: id !== 'code' || created ? 3000 : false })
  const props = { tokens: q.data?.items ?? [], url: q.data?.mcp_url ?? `${window.location.origin}/mcp` }
  return (
    <>
      <PageHeader title="Conectar sua IA" description="Cada pessoa conecta a própria conta. A IA lê os backups mascarados e ajuda a achar o problema." />
      <div className="max-w-2xl px-4 pt-3 pb-8 lg:px-6">
        <Segmented label="Qual IA você usa" value={id} onChange={(ia) => set({ ia })} className="mb-6 max-sm:grid max-sm:grid-cols-2" options={Object.entries(PROVIDERS).map(([value, p]) => ({ value, label: p.label }))} />
        {id === 'code' ? <CodeSteps {...props} created={created} setCreated={setCreated} /> : <WebSteps key={id} id={id} {...props} />}
      </div>
    </>
  )
}
