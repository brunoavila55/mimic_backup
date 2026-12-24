import { useQuery } from '@tanstack/react-query'
import { Check, ChevronRight, CircleCheck, KeyRound } from 'lucide-react'
import { Link } from 'react-router'
import { PathChain } from '../components/path-chain'
import { buttonClass, cx, PageHeader, QueryState, Section, SeverityBadge, SeverityIcon, Skeleton } from '../components/ui'
import { overviewQuery } from '../lib/overview'
import { fmtAgo, fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'

const STEPS = [
  { key: 'has_backups', title: 'Receber os backups', text: 'Um arquivo de configuração por equipamento, até 300 de uma vez.', to: '/network/enviar', action: 'Enviar backups' },
  { key: 'has_primary_path', title: 'Desenhar os caminhos principais', text: 'Diga por onde passa o tráfego mais importante. O Claude começa por aí.', to: '/network/mapa?novo=caminho', action: 'Desenhar no mapa' },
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

function Attention({ items, counts }) {
  const total = Object.values(counts).reduce((a, b) => a + b, 0)
  return (
    <Section title="Precisa de atenção" flush action={total > 0 && <Link to="/network/achados" className={more}>Ver {plural(total, 'achado', 'achados')} <ChevronRight size={15} aria-hidden /></Link>}>
      {items.length === 0 ? (
        <p className="flex items-center gap-2 px-4 py-5 text-sm text-ink-2"><CircleCheck size={18} className="text-ok" aria-hidden /> Nenhum achado em aberto.</p>
      ) : (
        <ul>
          {items.map((f) => (
            <li key={f.id} className="border-b border-line last:border-0">
              <Link to={`/network/achados?achado=${f.id}`} className="flex items-start gap-3 px-4 py-3 -outline-offset-2 hover:bg-surface-2">
                <SeverityBadge severity={f.severity} className="mt-px w-20" />
                <span className="min-w-0 flex-1">
                  <span className="block font-medium text-pretty">{f.title}</span>
                  <span className="block font-mono text-xs text-ink-2">{f.devices.map((d) => d.name).join(', ')}</span>
                </span>
                <ChevronRight size={18} className="mt-1 shrink-0 text-ink-3" aria-hidden />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function Paths({ paths }) {
  return (
    <Section title="Caminhos" flush action={<Link to="/network/mapa" className={more}>Abrir mapa <ChevronRight size={15} aria-hidden /></Link>}>
      {paths.length === 0 ? (
        <p className="px-4 py-5 text-sm text-ink-2">
          Nenhum caminho cadastrado. <Link to="/network/mapa?novo=caminho" className="font-medium text-action underline underline-offset-4">Desenhe o caminho principal</Link> para o Claude saber o que importa mais.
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
      {r.aguardando_liberacao > 0 && (
        <Link to="/network/enviar" className="mt-3 flex items-center gap-2 rounded-control bg-warn-bg px-3 py-2.5 text-sm font-medium hover:underline">
          <KeyRound size={17} className="shrink-0 text-warn" aria-hidden />
          <span className="flex-1">{plural(r.aguardando_liberacao, 'arquivo espera', 'arquivos esperam')} você conferir as senhas</span>
          <ChevronRight size={16} aria-hidden />
        </Link>
      )}
    </Section>
  )
}

export default function OverviewPage() {
  useTitle('Visão geral')
  const q = useQuery(overviewQuery)
  return (
    <>
      <PageHeader title="Visão geral" />
      <QueryState
        query={q}
        skeleton={
          <div role="status" aria-label="Carregando" className="grid gap-4 px-4 pb-6 lg:grid-cols-3 lg:px-6">
            <Skeleton className="h-80 lg:col-span-2" />
            <Skeleton className="h-48" />
            <Skeleton className="h-56 lg:col-span-2" />
          </div>
        }
      >
        {(d) => {
          const onboarding = STEPS.some((s) => !d.onboarding[s.key])
          return (
            <div className="grid items-start gap-4 grid-cols-[minmax(0,1fr)] px-4 pb-8 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] lg:px-6">
              <div className="space-y-4">
                {onboarding && <Onboarding state={d.onboarding} />}
                {(d.onboarding.has_findings || !onboarding) && <Attention items={d.attention} counts={d.counts} />}
                {d.onboarding.has_backups && <Paths paths={d.paths} />}
              </div>
              {d.reading.total > 0 && (
                <div className="space-y-4">
                  <Reading r={d.reading} />
                  {d.sites.length > 0 && (
                    <Section title="Locais" flush>
                      <ul className="py-1.5">
                        {d.sites.map((s) => (
                          <li key={s.id ?? 'sem'}>
                            <Link to={s.id ? `/network/achados?local=${s.id}` : '/network/equipamentos'} className="flex items-center gap-2 px-4 py-2 text-sm -outline-offset-2 hover:bg-surface-2">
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
                    <Section title="Backups com mais de 30 dias" flush>
                      <ul className="py-1.5">
                        {d.stale_backups.slice(0, 5).map((b) => (
                          <li key={b.device.id}>
                            <Link to={`/network/equipamentos/${b.device.id}`} className="flex justify-between gap-3 px-4 py-2 text-sm -outline-offset-2 hover:bg-surface-2">
                              <span className="truncate font-mono">{b.device.name}</span>
                              <span className="shrink-0 text-ink-2">{fmtAgo(b.last_backup_at)}</span>
                            </Link>
                          </li>
                        ))}
                      </ul>
                      {d.stale_total > 5 && <p className="border-t border-line px-4 py-2.5"><Link to="/network/equipamentos?ordem=backup" className={more}>Ver os {fmtNumber(d.stale_total)} <ChevronRight size={15} aria-hidden /></Link></p>}
                    </Section>
                  )}
                </div>
              )}
            </div>
          )
        }}
      </QueryState>
    </>
  )
}
