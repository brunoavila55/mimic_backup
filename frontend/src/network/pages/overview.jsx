import { useQuery } from '@tanstack/react-query'
import { Check, ChevronRight, CircleCheck, CircleDashed, ExternalLink, KeyRound, Play, Server, Sparkles, TriangleAlert } from 'lucide-react'
import { Link } from 'react-router'
import { action, api as dashboardApi } from '../../api/client'
import { AiLaunch } from '../components/ai-launch'
import { CaseStatus, casesQuery, isOpen } from '../components/cases'
import { devicesQuery } from '../components/device-picker'
import { Block, Button, buttonClass, cx, Delta, EmptyState, Notice, Page, QueryState, Section, SeverityIcon, Skeleton, textLink, useAction } from '../components/ui'
import { overviewQuery } from '../lib/overview'
import { fmtAgo, fmtDay, fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { askAbout, claudeUrl, providerLabel } from '../lib/providers'
import { useSession } from '../lib/session'

const STEPS = [
  { key: 'has_backups', title: 'Trazer os equipamentos', text: 'Cadastre o acesso SSH e o Mimic busca a configuração sozinho, ou envie os arquivos.', to: '/network/equipamentos/novo', action: 'Adicionar equipamento' },
  { key: 'has_primary_path', title: 'Desenhar os caminhos principais', text: 'Diga por onde passa o tráfego mais importante. A IA começa por aí.', to: '/network/mapa?novo=caminho', action: 'Desenhar no mapa' },
  { key: 'mcp_connected', title: 'Conectar sua IA', text: 'Claude ou ChatGPT, com a sua própria conta.', to: '/network/ia/conectar', action: 'Conectar' },
  { key: 'has_findings', title: 'Ver os achados', text: 'Peça à IA para ler a fila. Os problemas aparecem aqui.', to: '/network/ia/achados', action: 'Abrir achados' },
]

function Onboarding({ state }) {
  const current = STEPS.findIndex((s) => !state[s.key])
  return (
    <Section title="Primeiros passos" flush>
      <ol>
        {STEPS.map((s, i) => {
          const done = state[s.key]
          const now = i === current
          return (
            <li key={s.key} className="flex flex-wrap items-center gap-3 border-b border-line px-4 py-3 last:border-0 sm:flex-nowrap">
              <span className={cx('grid size-7 shrink-0 place-items-center rounded-full border text-sm font-semibold', done ? 'border-transparent bg-ok-bg text-ok' : now ? 'border-action text-action' : 'border-line-strong text-ink-3')}>
                {done ? <Check size={16} aria-label="Feito" /> : i + 1}
              </span>
              <span className="min-w-0 flex-1 basis-[calc(100%-3rem)] sm:basis-0">
                <span className={cx('block font-medium', done && 'text-ink-2')}>{s.title}</span>
                {!done && <span className="block text-sm text-ink-2">{s.text}</span>}
              </span>
              {!done && <Link to={s.to} className={cx(buttonClass(now ? 'primary' : 'secondary', 'sm'), 'max-sm:ml-10')}>{s.action}</Link>}
            </li>
          )
        })}
      </ol>
    </Section>
  )
}

const DAY = 86_400_000
const LATE = ['atrasado', 'sem_backup']

/** The newest problem that is still open. */
function OpenCase() {
  const item = useQuery(casesQuery()).data?.items.find(isOpen)
  if (!item) return null
  const who = providerLabel(item.provider)
  const text = item.cause ? `${who}: ${item.cause}` : item.active ? `${who} está investigando.` : 'A investigação parou antes da conclusão.'
  return (
    <Link to={`/network/ia/casos/${item.id}`} className="-mt-4 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-panel border border-action px-5 py-3 text-sm hover:bg-surface">
      <Sparkles size={20} className="shrink-0 text-action" aria-hidden />
      <span className="min-w-0 flex-[1_1_16rem] wrap-anywhere"><span className="block font-semibold">{item.problem}</span><span className="block text-ink-2">{text}</span></span>
      <CaseStatus value={item} />
      <span className="inline-flex items-center gap-1 font-medium text-action">Ver o caso<ChevronRight size={16} aria-hidden /></span>
    </Link>
  )
}

/** One bar per collected device: height and color tell its situation. */
function Strip({ devices, now }) {
  const bars = devices.filter((d) => d.collection && d.collection.status !== 'pausado').map((d) => {
    const c = d.collection
    const kind = c.status === 'falhou' ? 'failed' : LATE.includes(c.status) ? 'late' : c.changed_at && now - new Date(c.changed_at) < DAY ? 'changed' : 'same'
    return { id: d.id, name: d.name, kind }
  })
  if (!bars.length) return null
  const KINDS = {
    failed: ['com falha', 'com falha', 'h-7 bg-danger'], late: ['atrasado ou sem backup', 'atrasados ou sem backup', 'h-6 bg-warn'],
    changed: ['mudou em 24 horas', 'mudaram em 24 horas', 'h-4.5 bg-ok'], same: ['em dia, sem mudança', 'em dia, sem mudança', 'h-4.5 bg-ok-dim'],
  }
  const legend = Object.entries(KINDS).map(([k, [one, many, look]]) => ({ k, look, n: bars.filter((b) => b.kind === k).length, one, many })).filter((l) => l.n)
  return (
    <div>
      <div role="img" aria-label={legend.map((l) => plural(l.n, l.one, l.many)).join(', ')} className="flex flex-wrap items-end gap-1">
        {bars.map((b) => <span key={b.id} title={`${b.name}: ${KINDS[b.kind][0]}`} className={cx('max-w-7 flex-[1_1_12px] rounded-[2px]', KINDS[b.kind][2])} />)}
      </div>
      <p className="mt-3 flex flex-wrap gap-x-5 gap-y-1.5 text-sm text-ink-2">
        {legend.map((l) => <span key={l.k} className="inline-flex items-center gap-2"><span className={cx('w-2 rounded-[2px]', l.look.replace(/h-\S+/, 'h-3'))} aria-hidden />{plural(l.n, l.one, l.many)}</span>)}
      </p>
    </div>
  )
}

function Need({ icon, name, title, detail, children }) {
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-3 border-b border-line p-4 last:border-0">
      {icon}
      <div className="min-w-0 flex-[1_1_17rem] text-sm">
        <p className="font-semibold wrap-anywhere">{name && <><span className="font-mono">{name}</span> · </>}{title}</p>
        <p className="line-clamp-2 wrap-anywhere text-ink-2">{detail}</p>
      </div>
      <div className="flex flex-wrap gap-2">{children}</div>
    </li>
  )
}

/** One list for everything that needs a person: backups with a problem, passwords to check and serious findings. */
function Needs({ net, backups, user }) {
  const { run, busy } = useAction()
  const waiting = user.can_write ? net.reading.aguardando_liberacao : 0
  const problems = backups?.stats.attention_nodes ?? 0
  const shown = backups?.attention ?? []
  const serious = net.attention.filter((f) => f.severity === 'critica' || f.severity === 'alta').slice(0, 3)
  const again = (n) => run(() => action(`/nodes/${n.id}/trigger`), { refresh: ['dashboard', 'devices'], success: (m) => m })
  if (!waiting && !shown.length && !serious.length) return <p className="flex items-center gap-2 text-sm text-ink-2"><CircleCheck size={18} className="text-ok" aria-hidden />Nada precisa de você agora.</p>
  return (
    <Block title="Precisa de ação" action={problems > shown.length && <Link to="/network/equipamentos?ver=falha" className={textLink}>Ver os {fmtNumber(problems)}</Link>}>
      <ul className="overflow-hidden rounded-panel border border-line bg-surface">
        {shown.map(({ node: n, title, detail, severity }) => (
          <Need key={n.id} name={n.name} icon={<TriangleAlert size={20} className={severity === 'danger' ? 'text-danger' : 'text-warn'} aria-hidden />}
            title={n.host_key_changed ? 'a chave SSH mudou' : title.toLowerCase()} detail={n.host_key_changed ? 'Confirme se o equipamento foi trocado antes de aceitar a chave nova.' : detail}>
            {n.host_key_changed ? <Link to={`/nodes/${n.id}?aba=dados`} className={buttonClass()}><KeyRound size={16} aria-hidden />Conferir chave</Link> : (
              <>
                {user.can_run && <Button disabled={busy} onClick={() => again(n)}>Tentar de novo</Button>}
                <a href={claudeUrl(askAbout(n.name, 'o backup por SSH não está funcionando. Veja os vizinhos e a última mudança.'))} target="_blank" rel="noreferrer" className={buttonClass()}>Investigar no Claude<ExternalLink size={16} aria-hidden /></a>
              </>
            )}
          </Need>
        ))}
        {waiting > 0 && <Need icon={<KeyRound size={20} className="text-warn" aria-hidden />} title={plural(waiting, 'arquivo espera você conferir as senhas', 'arquivos esperam você conferir as senhas')} detail="A IA só lê depois que uma pessoa libera."><Link to="/network/enviar" className={buttonClass()}>Conferir</Link></Need>}
        {serious.map((f) => <Need key={f.id} icon={<SeverityIcon severity={f.severity} size={20} />} title={f.title} detail={<span className="font-mono">{f.devices.map((d) => d.name).join(', ')}</span>}><Link to={`/network/ia/achados?achado=${f.id}`} className={buttonClass()}>Ver o achado</Link></Need>)}
      </ul>
    </Block>
  )
}

const th = 'border-b border-line py-2 pr-3 text-xs text-ink-3'
const td = 'border-b border-line py-2.5 pr-3 align-top'

/** Names of the changed parts. The server never sends a value of the configuration here. */
const Where = ({ sections }) => (sections.length ? <span className="font-mono text-ink-2 wrap-anywhere">{sections.slice(0, 3).join(', ')}{sections.length > 3 && ` e mais ${sections.length - 3}`}</span> : <span className="text-ink-3">Abra para ver</span>)

function Changes({ items }) {
  return (
    <Block title="O que mudou" className="flex-[3_1_35rem]" action={<Link to="/network/equipamentos?ver=mudou" className={textLink}>Ver todas as mudanças</Link>}>
      {items.length === 0 ? <p className="text-sm text-ink-2">Nenhuma mudança desde o primeiro backup.</p> : (
        <table className="w-full border-separate border-spacing-0 text-sm" aria-label="Mudanças recentes">
          <thead><tr><th scope="col" className={cx(th, 'w-[26%] max-sm:w-auto')}>Equipamento</th><th scope="col" className={cx(th, 'max-sm:hidden')}>Onde mudou</th><th scope="col" className={cx(th, 'w-24')}>Linhas</th><th scope="col" className={cx(th, 'w-28')}>Quando</th></tr></thead>
          <tbody>
            {items.map((b) => (
              <tr key={b.id}>
                <th scope="row" className={td}><Link to={`/nodes/${b.node_id}?versao=${b.id}`} className="font-mono wrap-anywhere text-action hover:underline">{b.node_name}</Link><span className="block sm:hidden"><Where sections={b.diff_sections} /></span></th>
                <td className={cx(td, 'max-sm:hidden')}><Where sections={b.diff_sections} /></td>
                <td className={td}><Delta add={b.diff_additions} del={b.diff_deletions} /></td>
                <td className={cx(td, 'text-ink-2')}>{fmtAgo(b.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Block>
  )
}

/** Next runs, with the devices of the same minute together. */
function upcoming(devices) {
  const byTime = new Map()
  for (const d of devices) {
    const at = d.collection?.next_backup_at
    if (!at || d.collection.status === 'pausado') continue
    const minute = Math.floor(new Date(at).getTime() / 60_000) * 60_000
    byTime.set(minute, [...(byTime.get(minute) ?? []), d.name])
  }
  return [...byTime].sort((a, b) => a[0] - b[0]).slice(0, 4)
}

function Next({ devices, now, sftp, user }) {
  const list = upcoming(devices)
  const Icon = sftp?.tone === 'success' ? CircleCheck : sftp?.tone === 'danger' || sftp?.tone === 'warning' ? TriangleAlert : CircleDashed
  return (
    <Block title="Próximos backups" className="flex-[1_1_17rem]" action={user.permissions?.includes('manage_operations') && <Link to="/settings/routines" className={textLink}>Rotinas</Link>}>
      {list.length === 0 && <p className="text-sm text-ink-2">Nenhum backup marcado.</p>}
      <ul className="text-sm">
        {list.map(([at, names]) => <li key={at} className="flex justify-between gap-3 border-b border-line py-2.5"><span className={cx('min-w-0 truncate', names.length === 1 && 'font-mono')}>{names.length === 1 ? names[0] : plural(names.length, 'equipamento', 'equipamentos')}</span><span className="shrink-0 text-ink-2">{at < now ? 'agora' : fmtDay(at)}</span></li>)}
      </ul>
      {sftp && <p className="mt-3 flex items-start gap-2 text-sm text-ink-2"><Icon size={16} className={cx('mt-0.5 shrink-0', sftp.tone === 'success' ? 'text-ok' : sftp.tone === 'danger' ? 'text-danger' : sftp.tone === 'warning' ? 'text-warn' : 'text-ink-3')} aria-hidden /><span>Cópia externa: {sftp.state.toLowerCase()}</span></p>}
    </Block>
  )
}

export default function OverviewPage() {
  useTitle('Visão geral')
  const { user } = useSession()
  const q = useQuery(overviewQuery)
  // The screen must still open if the summary of the backups fails, and the other way around.
  const dash = useQuery({ queryKey: ['dashboard'], queryFn: dashboardApi.dashboard, refetchInterval: 60_000 })
  const devices = useQuery({ ...devicesQuery, refetchInterval: 60_000 })
  return (
    <Page>
      <h1 className="sr-only">Visão geral</h1>
      {dash.isError && !dash.data && <Notice tone="danger" title="A situação dos backups não carregou" action={<Button size="sm" onClick={dash.refetch}>Tentar de novo</Button>}>{dash.error.message}</Notice>}
      <QueryState query={dash.isPending && !q.isError ? dash : q} skeleton={<div role="status" aria-label="Carregando" className="space-y-7"><Skeleton className="h-32" /><Skeleton className="h-24" /><Skeleton className="h-64" /></div>}>
        {(d) => <Panels d={d} b={dash.data} devices={devices.data?.items ?? []} now={devices.dataUpdatedAt} user={user} />}
      </QueryState>
    </Page>
  )
}

function Panels({ d, b, devices, now, user }) {
  const { run, busy } = useAction()
  const onboarding = user.can_write && STEPS.some((s) => !d.onboarding[s.key])
  if (!d.reading.total && !b?.stats.total_nodes) {
    return user.can_write ? <div className="max-w-3xl"><Onboarding state={d.onboarding} /></div> : <EmptyState icon={Server} title="Ainda não há equipamentos">Eles aparecem aqui quando um administrador ou operador cadastrar.</EmptyState>
  }
  const all = () => run(() => action('/trigger-backups'), { refresh: ['dashboard', 'devices'], success: 'A rodada de backups começou. Os resultados aparecem aqui.' })
  const s = b?.stats
  return (
    <>
      <AiLaunch />
      <OpenCase />
      {s?.total_nodes > 0 && (
        <section className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
            <div>
              <h2 className="text-lg font-semibold">{fmtNumber(s.healthy_nodes)} de {plural(s.active_nodes, 'equipamento', 'equipamentos')} com backup em dia</h2>
              {b.last_successful_at && <p className="text-sm text-ink-2">Último backup com sucesso {fmtAgo(b.last_successful_at)}</p>}
            </div>
            {user.can_run && <Button icon={Play} busy={busy} onClick={all}>Fazer backup de todos</Button>}
          </div>
          <Strip devices={devices} now={now} />
        </section>
      )}
      <Needs net={d} backups={b} user={user} />
      {onboarding && <Onboarding state={d.onboarding} />}
      {s?.total_nodes > 0 && <div className="flex flex-wrap gap-8"><Changes items={b.recent_changes} /><Next devices={devices} now={now} sftp={b.sftp} user={user} /></div>}
    </>
  )
}
