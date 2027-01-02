import { useQuery } from '@tanstack/react-query'
import { CircleCheck, CircleDashed, ExternalLink, Sparkles } from 'lucide-react'
import { Link } from 'react-router'
import { api } from '../lib/api'
import { fmtAgo } from '../lib/format'
import { CHATGPT_URL, claudeUrl } from '../lib/providers'
import { useSession } from '../lib/session'
import { buttonClass } from './ui'

export const tokensQuery = { queryKey: ['mcp-tokens'], queryFn: () => api('/mcp-tokens') }

/** The newest connection of this person with each AI. Claude Code counts as Claude. */
export function myConnections(tokens, userId) {
  const mine = tokens.filter((t) => !t.revoked_at && t.created_by === userId)
  const newest = (list) => list.sort((a, b) => new Date(b.last_used_at ?? 0) - new Date(a.last_used_at ?? 0))[0]
  return { claude: newest(mine.filter((t) => t.provider !== 'chatgpt')), chatgpt: newest(mine.filter((t) => t.provider === 'chatgpt')) }
}

function Connection({ name, token }) {
  const Icon = token ? CircleCheck : CircleDashed
  return (
    <span className="inline-flex items-center gap-2">
      <Icon size={16} className={token ? 'text-ok' : 'text-ink-3'} aria-hidden />
      <strong className="font-semibold">{name}</strong>
      <span className="text-ink-2">{!token ? 'não conectado' : token.last_used_at ? `conectado, última consulta ${fmtAgo(token.last_used_at)}` : 'conectado'}</span>
    </span>
  )
}

/** The way into the AI, which works outside Mimic. */
export function AiLaunch() {
  const { user } = useSession()
  const q = useQuery({ ...tokensQuery, refetchInterval: 60_000 })
  const { claude, chatgpt } = myConnections(q.data?.items ?? [], user.id)
  const open = (href, name, look) => <a href={href} target="_blank" rel="noreferrer" className={buttonClass(look)}>{name}<ExternalLink size={16} aria-hidden /></a>
  return (
    <section className="flex flex-wrap items-center justify-between gap-x-8 gap-y-4 rounded-panel border border-line bg-surface p-5">
      <div className="min-w-0 flex-[1_1_24rem]">
        <h2 className="flex items-center gap-2.5 text-lg font-semibold"><Sparkles size={22} className="shrink-0 text-action" aria-hidden />Algum problema na rede? Peça para a IA investigar</h2>
        <p className="mt-2 max-w-prose text-sm text-ink-2">Descreva o problema na conversa. A IA consulta os backups e os equipamentos pelo Mimic, só para ler, e o caso fica guardado aqui.</p>
        {q.data && <p className="mt-2 flex flex-wrap gap-x-6 gap-y-1 text-sm"><Connection name="Claude" token={claude} /><Connection name="ChatGPT" token={chatgpt} /></p>}
      </div>
      {q.data && (
        <div className="flex flex-wrap gap-2">
          {!claude && !chatgpt ? <Link to="/network/ia/conectar" className={buttonClass('primary')}>Conectar sua IA</Link> : (
            <>
              {claude && open(claudeUrl(), 'Abrir no Claude', 'primary')}
              {chatgpt && open(CHATGPT_URL, 'Abrir no ChatGPT', claude ? 'secondary' : 'primary')}
            </>
          )}
        </div>
      )}
    </section>
  )
}
