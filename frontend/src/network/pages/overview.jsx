import { useQuery } from '@tanstack/react-query'
import { Check, ChevronRight, CircleCheck, Server } from 'lucide-react'
import { Link } from 'react-router'
import { PathChain } from '../components/path-chain'
import { Button, buttonClass, cx, EmptyState, Notice, PageHeader, QueryState, Section, SeverityBadge, SeverityIcon, Skeleton } from '../components/ui'
import { AskBackup } from '../components/ask-backup'
import { overviewQuery } from '../lib/overview'
import { fmtAgo, fmtDate, fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'
import { api as dashboardApi } from '../../api/client'

const STEPS = [
  { key: 'has_backups', title: 'Trazer os equipamentos', text: 'Cadastre o acesso SSH e o Mimic busca a configuração sozinho, ou envie os arquivos.', to: '/network/equipamentos?novo=1', action: 'Adicionar equipamento' },
  { key: 'has_primary_path', title: 'Desenhar os caminhos principais', text: 'Diga por onde passa o tráfego mais importante. A IA começa por aí.', to: '/network/mapa?novo=caminho', action: 'Desenhar no mapa' },
  { key: 'mcp_connected', title: 'Conectar sua IA', text: 'Claude ou ChatGPT, com a sua própria conta.', to: '/network/conectar', action: 'Conectar' },
  { key: 'has_findings', title: 'Ver os achados', text: 'Peça à IA para ler a fila. Os problemas aparecem aqui.', to: '/network/achados', action: 'Abrir achados' },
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

const more = 'inline-flex items-center gap-0.5 text-sm font-medium text-action underline-offset-4 hover:underline'

const problemTone = { danger: 'danger', warning: 'warn' }

function ActionRow({ to, badge, title, detail }) {
  return (
    <li className="border-b border-line last:border-0">
      <Link to={to} className="flex items-start gap-3 px-4 py-3 -outline-offset-2 hover:bg-surface-2">
        <span className="mt-px w-20 shrink-0">{badge}</span>
        <span className="min-w-0 flex-1">
          <span className="block font-medium text-pretty">{title}</span>
          <span className="line-clamp-2 text-xs wrap-anywhere text-ink-2">{detail}</span>
        </span>
        <ChevronRight size={18} className="mt-1 shrink-0 text-ink-3" aria-hidden />
      </Link>
    </li>
  )
}

const Tag = ({ tone, children }) => <span className={cx('inline-flex h-6 items-center rounded-full px-2 text-xs font-semibold whitespace-nowrap', tone === 'danger' ? 'bg-danger-bg text-danger' : 'bg-warn-bg text-warn')}>{children}</span>

/** One list for everything that needs a person: passwords to check, backups with a problem and findings. */
function ToDo({ net, backups, canWrite }) {
  const waiting = canWrite ? net.reading.aguardando_liberacao : 0
  const findings = Object.values(net.counts).reduce((a, b) => a + b, 0)
  const problems = backups?.stats.attention_nodes ?? 0
  const shown = backups?.attention ?? []
  const empty = !waiting && !shown.length && !net.attention.length
  return (
    <Section title="Precisa de ação" flush>
      {empty ? (
        <p className="flex items-center gap-2 px-4 py-5 text-sm text-ink-2"><CircleCheck size={18} className="text-ok" aria-hidden /> Nada pendente agora.</p>
      ) : (
        <ul>
          {waiting > 0 && <ActionRow to="/network/enviar" badge={<Tag>Conferir</Tag>} title={plural(waiting, 'arquivo espera você conferir as senhas', 'arquivos esperam você conferir as senhas')} detail="A IA só lê depois que uma pessoa libera." />}
          {shown.map((a) => <ActionRow key={a.node.id} to={`/nodes/${a.node.id}`} badge={<Tag tone={problemTone[a.severity]}>{a.label}</Tag>} title={<><span className="font-mono">{a.node.name}</span>: {a.title.toLowerCase()}</>} detail={a.detail} />)}
          {net.attention.map((f) => <ActionRow key={f.id} to={`/network/achados?achado=${f.id}`} badge={<SeverityBadge severity={f.severity} />} title={f.title} detail={<span className="font-mono">{f.devices.map((d) => d.name).join(', ')}</span>} />)}
        </ul>
      )}
      {(problems > shown.length || findings > net.attention.length) && (
        <p className="flex flex-wrap gap-x-5 gap-y-1 border-t border-line px-4 py-2.5">
          {problems > shown.length && <Link to="/network/equipamentos?coleta=problema" className={more}>Ver {plural(problems, 'backup com problema', 'backups com problema')} <ChevronRight size={15} aria-hidden /></Link>}
          {findings > net.attention.length && <Link to="/network/achados" className={more}>Ver {plural(findings, 'achado', 'achados')} <ChevronRight size={15} aria-hidden /></Link>}
        </p>
      )}
    </Section>
  )
}

function Stat({ to, label, value, detail, alert }) {
  return (
    <Link to={to} className="rounded-panel border border-line bg-surface px-4 py-3 hover:border-line-strong hover:bg-surface-2">
      <span className="block text-sm text-ink-2">{label}</span>
      <span className="tnum block text-xl font-semibold">{value}</span>
      <span className={cx('block text-xs', alert ? 'text-warn' : 'text-ink-2')}>{detail}</span>
    </Link>
  )
}

function Stats({ net, backups }) {
  const s = backups?.stats
  const findings = Object.values(net.counts).reduce((a, b) => a + b, 0)
  const serious = net.counts.critica + net.counts.alta
  return (
    <div className="grid grid-cols-2 gap-3 px-4 pb-4 lg:grid-cols-4 lg:px-6">
      <Stat to="/network/equipamentos" label="Equipamentos" value={fmtNumber(net.reading.total)} detail={s ? `${fmtNumber(s.total_nodes)} com coleta por SSH` : ''} />
      <Stat to={s?.attention_nodes ? '/network/equipamentos?coleta=problema' : '/network/equipamentos?coleta=em_dia'} label="Backups em dia" value={s ? `${fmtNumber(s.healthy_nodes)} de ${fmtNumber(s.active_nodes)}` : '–'} detail={s?.attention_nodes ? plural(s.attention_nodes, 'com problema', 'com problema') : 'Nenhum problema'} alert={s?.attention_nodes > 0} />
      <Stat to="/network/achados" label="Achados em aberto" value={fmtNumber(findings)} detail={serious ? plural(serious, 'grave', 'graves') : 'Nenhum grave'} alert={serious > 0} />
      <Stat to="/network/equipamentos?ordem=backup:desc" label="Mudanças em 24 horas" value={s ? fmtNumber(s.changes_24h) : '–'} detail={s ? plural(s.backups_24h, 'backup feito', 'backups feitos') : ''} />
    </div>
  )
}

const line = 'flex items-baseline justify-between gap-3 px-4 py-2 text-sm -outline-offset-2 hover:bg-surface-2'

function Changes({ items }) {
  return (
    <Section title="Mudanças recentes" flush>
      <ul className="py-1.5">
        {items.map((b) => (
          <li key={b.id}>
            <Link to={`/nodes/${b.node_id}?aba=historico`} className={line}>
              <span className="min-w-0 flex-1 truncate font-mono">{b.node_name}</span>
              <span className="tnum font-mono"><span className="text-ok">+{b.diff_additions}</span> <span className="text-danger">−{b.diff_deletions}</span></span>
              <span className="w-24 shrink-0 text-right text-ink-2">{fmtAgo(b.created_at)}</span>
            </Link>
          </li>
        ))}
      </ul>
    </Section>
  )
}

function Activity({ items }) {
  return (
    <Section title="Atividade" flush action={<Link to="/settings/logs" className={more}>Ver registros <ChevronRight size={15} aria-hidden /></Link>}>
      <ul className="py-1.5">
        {items.map((a) => <li key={a.id} className="flex justify-between gap-3 px-4 py-2 text-sm"><span className="min-w-0 flex-1 wrap-anywhere">{a.message}</span><span className="shrink-0 text-ink-2">{fmtAgo(a.created_at)}</span></li>)}
      </ul>
    </Section>
  )
}

/** Backups of each day of the last week. */
function Week({ days }) {
  return (
    <Section title="Backups nos últimos 7 dias">
      <table className="tnum w-full text-sm">
        <thead><tr className="text-ink-2"><th scope="col">Dia</th><th scope="col"><span className="block text-right">Com sucesso</span></th><th scope="col"><span className="block text-right">Falhas</span></th></tr></thead>
        <tbody>
          {days.map((d) => <tr key={d.date}><td className="py-1">{d.label}</td><td><span className="block text-right">{d.successful}</span></td><td><span className={cx('block text-right', d.failed ? 'font-medium text-danger' : 'text-ink-3')}>{d.failed}</span></td></tr>)}
        </tbody>
      </table>
    </Section>
  )
}

function Upcoming({ nodes }) {
  return (
    <Section title="Próximos backups" flush>
      <ul className="py-1.5">
        {nodes.map((n) => <li key={n.id}><Link to={`/nodes/${n.id}`} className={line}><span className="truncate font-mono">{n.name}</span><span className="shrink-0 text-ink-2">{fmtDate(n.next_backup_at)}</span></Link></li>)}
      </ul>
    </Section>
  )
}

function Paths({ paths, canWrite }) {
  return (
    <Section title="Caminhos" flush action={<Link to="/network/mapa" className={more}>Abrir mapa <ChevronRight size={15} aria-hidden /></Link>}>
      {paths.length === 0 ? (
        <p className="px-4 py-5 text-sm text-ink-2">
          Nenhum caminho cadastrado. {canWrite && <><Link to="/network/mapa?novo=caminho" className="font-medium text-action underline underline-offset-4">Desenhe o caminho principal</Link> para a IA saber o que importa mais.</>}
        </p>
      ) : (
        <ul>
          {paths.map((p) => (
            <li key={p.id} className="border-b border-line px-4 py-3 last:border-0">
              <div className="flex flex-wrap items-baseline justify-between gap-x-3">
                <Link to={`/network/mapa?caminho=${p.id}`} className="font-medium underline-offset-4 hover:underline">{p.name}</Link>
                <span className="text-sm text-ink-2">
                  {p.kind === 'reserva' && 'Reserva · '}
                  {p.open_findings ? plural(p.open_findings, 'achado', 'achados') : 'Sem achados'}
                  {p.unread > 0 && ` · faltam ler ${fmtNumber(p.unread)}`}
                </span>
              </div>
              <PathChain hops={p.hops} kind={p.kind} />
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function Reading({ r }) {
  const withBackup = r.total - r.sem_backup
  const pct = withBackup ? Math.round((r.lido / withBackup) * 100) : 0
  const rest = [
    ['lendo', 'lendo agora'],
    ['parcial', 'lidos em parte'],
    ['pendente', 'na fila'],
    ['sem_backup', 'sem backup'],
  ].filter(([k]) => r[k])
  return (
    <Section title="Leitura pela IA" action={<Link to="/network/equipamentos?leitura=fila" className={more}>Ver fila <ChevronRight size={15} aria-hidden /></Link>}>
      <p className="text-lg font-semibold">
        {fmtNumber(r.lido)} de {fmtNumber(withBackup)} lidos
      </p>
      <div role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label="Equipamentos lidos" className="mt-2 h-2 overflow-hidden rounded-full bg-surface-3">
        <div className="h-full rounded-full bg-action" style={{ width: `${pct}%` }} />
      </div>
      {rest.length > 0 && <p className="mt-2 text-sm text-ink-2">{rest.map(([k, l]) => `${fmtNumber(r[k])} ${l}`).join(', ')}</p>}
    </Section>
  )
}

export default function OverviewPage() {
  useTitle('Visão geral')
  const { user } = useSession()
  const q = useQuery(overviewQuery)
  // The map must still open if the summary of the backups fails, and the other way around.
  const dash = useQuery({ queryKey: ['dashboard'], queryFn: dashboardApi.dashboard, refetchInterval: 60_000 })
  const b = dash.data
  return (
    <>
      <PageHeader title="Visão geral" />
      {dash.isError && !b && <div className="px-4 pb-4 lg:px-6"><Notice tone="danger" title="A situação dos backups não carregou" action={<Button size="sm" onClick={dash.refetch}>Tentar de novo</Button>}>{dash.error.message}</Notice></div>}
      <QueryState
        query={dash.isPending && !q.isError ? dash : q}
        skeleton={
          <div role="status" aria-label="Carregando" className="grid gap-4 px-4 pb-6 lg:grid-cols-3 lg:px-6">
            <Skeleton className="h-20 lg:col-span-3" />
            <Skeleton className="h-80 lg:col-span-2" />
            <Skeleton className="h-48" />
          </div>
        }
      >
        {(d) => <Panels d={d} b={b} user={user} />}
      </QueryState>
    </>
  )
}

function Panels({ d, b, user }) {
  const onboarding = user.can_write && STEPS.some((s) => !d.onboarding[s.key])
  if (!d.reading.total && !b?.stats.total_nodes) {
    return user.can_write ? <div className="max-w-3xl px-4 pb-8 lg:px-6"><Onboarding state={d.onboarding} /></div> : <EmptyState icon={Server} title="Ainda não há equipamentos">Eles aparecem aqui quando um administrador ou operador cadastrar.</EmptyState>
  }
  const siteLink = (s) => `/network/equipamentos?local=${s.id ? encodeURIComponent(s.name) : '-'}`
  return (
    <>
      <Stats net={d} backups={b} />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 px-4 pb-8 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] lg:px-6">
        <div className="space-y-4">
          <AskBackup />
          <ToDo net={d} backups={b} canWrite={user.can_write} />
          {onboarding && <Onboarding state={d.onboarding} />}
          {d.onboarding.has_backups && <Paths paths={d.paths} canWrite={user.can_write} />}
          {b?.recent_changes.length > 0 && <Changes items={b.recent_changes} />}
          {b?.recent_activity.length > 0 && <Activity items={b.recent_activity} />}
        </div>
        <div className="space-y-4">
          {d.reading.total > 0 && <Reading r={d.reading} />}
          {b?.stats.total_nodes > 0 && <Week days={b.trend} />}
          {b?.upcoming.length > 0 && <Upcoming nodes={b.upcoming} />}
          {d.sites.length > 0 && (
            <Section title="Locais" flush>
              <ul className="py-1.5">
                {d.sites.map((s) => (
                  <li key={s.id ?? 'sem'}>
                    <Link to={siteLink(s)} className="flex items-center gap-2 px-4 py-2 text-sm -outline-offset-2 hover:bg-surface-2">
                      <span className="w-[18px] shrink-0">{s.worst_severity && <SeverityIcon severity={s.worst_severity} size={16} />}</span>
                      <span className="min-w-0 flex-1 truncate">{s.name}</span>
                      <span className="tnum text-ink-2">{s.affected_count ? `${s.affected_count} de ${s.device_count} com achado` : plural(s.device_count, 'equipamento', 'equipamentos')}</span>
                    </Link>
                  </li>
                ))}
              </ul>
            </Section>
          )}
          {d.stale_total > 0 && (
            <Section title="Sem backup novo há mais de 30 dias" flush>
              <ul className="py-1.5">
                {d.stale_backups.slice(0, 5).map((x) => <li key={x.device.id}><Link to={`/network/equipamentos/${x.device.id}`} className={line}><span className="truncate font-mono">{x.device.name}</span><span className="shrink-0 text-ink-2">{fmtAgo(x.last_backup_at)}</span></Link></li>)}
              </ul>
              {d.stale_total > 5 && <p className="border-t border-line px-4 py-2.5"><Link to="/network/equipamentos?ordem=backup" className={more}>Ver os {fmtNumber(d.stale_total)} <ChevronRight size={15} aria-hidden /></Link></p>}
            </Section>
          )}
        </div>
      </div>
    </>
  )
}
