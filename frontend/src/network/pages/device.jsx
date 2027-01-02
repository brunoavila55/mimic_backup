import { useQuery } from '@tanstack/react-query'
import { Download, ExternalLink, KeyRound, Pencil, Upload } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useParams } from 'react-router'
import { BackupNow, CollectionSection, nodeQuery } from '../components/collection'
import { DeviceCases } from '../components/cases'
import { ConfigLine, ConfigViewer } from '../components/config-viewer'
import { LiveQuery } from '../components/live-query'
import { Monitoring } from '../components/monitoring'
import { PingControl } from '../components/ping'
import { LinkDialog } from '../components/link-form'
import { QuickLink } from '../components/quick-link'
import { Block, Button, buttonClass, CollectionBadge, Coverage, cx, EmptyState, ErrorState, FactRow, Notice, Page, PageTitle, QueryState, Section, Select, SeverityBadge, SkeletonRows, Tabs, textLink, useAction } from '../components/ui'
import { Versions } from '../components/versions'
import { api } from '../lib/api'
import { downloadBackup } from '../lib/files'
import { fmtAgo, fmtCapacity, fmtDate, fmtDay, fmtNumber, fmtSchedule } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { itemKindLabel, linkKindLabel, roleLabel, vendorLabel } from '../lib/labels'
import { askAbout, claudeUrl } from '../lib/providers'
import { useSession } from '../lib/session'
import { useConfigText } from '../lib/use-config-text'

const openFindings = (id) => ({ queryKey: ['findings', { device_id: id, status: 'aberto,confirmado' }], queryFn: () => api(`/findings?device_id=${id}&status=aberto,confirmado`) })
const linksQuery = (id) => ({ queryKey: ['links', id], queryFn: () => api(`/links?device_id=${id}`) })

function Findings({ id }) {
  const q = useQuery(openFindings(id))
  return (
    <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
      {(d) =>
        d.items.length === 0 ? <p className="text-sm text-ink-2">Nenhum achado em aberto neste equipamento.</p> : (
          <ul className="max-w-3xl overflow-hidden rounded-panel border border-line bg-surface">
            {d.items.map((f) => (
              <li key={f.id} className="border-b border-line last:border-0">
                <Link to={`/network/ia/achados?equipamento=${id}&achado=${f.id}`} className="flex items-start gap-3 px-4 py-3 -outline-offset-2 hover:bg-surface-2">
                  <SeverityBadge severity={f.severity} className="w-20" />
                  <span className="min-w-0 flex-1 font-medium text-pretty">{f.title}</span>
                </Link>
              </li>
            ))}
          </ul>
        )
      }
    </QueryState>
  )
}

function Links({ device }) {
  const { user } = useSession()
  const q = useQuery(linksQuery(device.id))
  const [editing, setEditing] = useState(null)
  return (
    <Section title="Ligado em" flush className="max-w-3xl">
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) => (
          <ul>
            {d.items.length === 0 && <li className="px-4 py-4 text-sm text-ink-2">Nenhuma ligação informada.</li>}
            {d.items.map((l) => {
              const isA = l.device_a.id === device.id
              const other = isA ? l.device_b : l.device_a
              const [mine, theirs] = isA ? [l.interface_a, l.interface_b] : [l.interface_b, l.interface_a]
              return (
                <li key={l.id} className="flex items-center gap-2 border-b border-line py-2 pr-2 pl-4 text-sm">
                  <span className="min-w-0 flex-1">
                    <Link to={`/network/equipamentos/${other.id}`} className="font-mono font-medium text-action hover:underline">{other.name}</Link>
                    {l.status === 'sugerida' && <span className="text-ink-2"> · sugestão</span>}
                    <span className="block text-xs wrap-anywhere text-ink-2">
                      {mine || theirs ? <span className="font-mono">{mine || '?'} → {theirs || '?'}</span> : 'Interfaces não informadas'}
                      {l.kind !== 'outro' && ` · ${linkKindLabel[l.kind]}`}{l.capacity_mbps && ` · ${fmtCapacity(l.capacity_mbps)}`}
                    </span>
                  </span>
                  {l.status === 'sugerida' ? <Link to="/network/mapa?modo=lista" className={buttonClass('quiet', 'sm')}>Conferir</Link> : user.can_write && <Button size="sm" look="quiet" onClick={() => setEditing(l)}>Editar</Button>}
                </li>
              )
            })}
          </ul>
        )}
      </QueryState>
      {user.can_write && <div className="p-4"><QuickLink fixed={device} /></div>}
      {editing && <LinkDialog link={editing} onClose={() => setEditing(null)} />}
    </Section>
  )
}

function Facts({ d }) {
  const facts = [
    ['Função', roleLabel[d.role]],
    ['Local', d.site_name ?? 'Não informado'],
    ['Marca', d.vendor ? vendorLabel(d.vendor) : 'Não informada'],
    ['Modelo', d.model],
    ['Versão', d.os_version],
    ['Série', d.serial],
    ['Hostname', d.hostname !== d.name && d.hostname],
    ['Leitura pela IA', <Coverage key="l" value={d.coverage} reading={d.reading} />],
    ['Origem dos logs', d.addresses.join(', ')],
    ['Caminhos', d.paths.length > 0 && <span key="c" className="flex flex-wrap gap-x-3">{d.paths.map((p) => <Link key={p.id} to={`/network/mapa?caminho=${p.id}`} className="text-action hover:underline">{p.name}</Link>)}</span>],
  ].filter(([, v]) => v)
  return (
    <Section title="Equipamento">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
        {facts.map(([k, v]) => <div key={k} className="contents"><dt className="text-ink-2">{k}</dt><dd className="wrap-anywhere">{v}</dd></div>)}
      </dl>
    </Section>
  )
}

const attrText = (v) => (typeof v === 'boolean' ? (v ? 'sim' : 'não') : Array.isArray(v) ? v.join(', ') : typeof v === 'object' && v ? JSON.stringify(v) : String(v))

function Inventory({ device, toLine }) {
  const q = useQuery({ queryKey: ['inventory', device.id], queryFn: () => api(`/devices/${device.id}/inventory`) })
  return (
    <QueryState query={q}>
      {(d) => {
        if (!d.items.length) {
          return <p className="text-sm text-ink-2">{device.reading === 'sem_backup' ? 'O inventário aparece depois do primeiro backup.' : 'A IA preenche o inventário quando lê este backup.'}</p>
        }
        const kinds = Object.keys(itemKindLabel).filter((k) => d.items.some((i) => i.kind === k))
        return (
          <div className="space-y-4">
            {device.reading === 'parcial' && <Notice>A IA leu {device.coverage}% deste arquivo. Pode faltar item aqui.</Notice>}
            {kinds.map((k) => {
              const items = d.items.filter((i) => i.kind === k)
              return (
                <Section key={k} title={`${itemKindLabel[k]} (${fmtNumber(items.length)})`} flush>
                  <ul className="max-h-[28rem] overflow-y-auto">
                    {items.map((i) => (
                      <li key={i.id} className="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-b border-line px-4 py-2 text-sm last:border-0">
                        <span className="min-w-40 font-mono font-medium wrap-anywhere">{i.name}</span>
                        <span className="min-w-0 flex-1 basis-60 text-ink-2">
                          {Object.entries(i.attributes).map(([a, v]) => <span key={a} className="mr-3 inline-block">{a.replaceAll('_', ' ')}: <span className="font-mono wrap-anywhere text-ink">{attrText(v)}</span></span>)}
                          {Object.entries(i.presumed).map(([a, v]) => <span key={'p' + a} className="mr-3 inline-block" title="Valor padrão da marca, não está escrito no arquivo">{a.replaceAll('_', ' ')}: <span className="font-mono">{attrText(v)}</span> (padrão presumido)</span>)}
                        </span>
                        <button type="button" onClick={() => toLine(d.backup_id, i.line_start, i.line_end)} className="rounded-control text-action underline-offset-4 hover:underline">linha {i.line_start}</button>
                      </li>
                    ))}
                  </ul>
                </Section>
              )
            })}
          </div>
        )
      }}
    </QueryState>
  )
}

const versionName = (b) => `Versão ${b.version}, ${fmtDate(b.uploaded_at)}`

function Configuration({ device, filters }) {
  const q = useQuery({ queryKey: ['backups', device.id], queryFn: () => api(`/devices/${device.id}/backups`) })
  const backups = q.data?.items ?? []
  const b = backups.find((x) => x.id === Number(filters.get('backup'))) ?? backups[0]
  const [from, to] = filters.get('linha').split('-').map(Number)
  const text = useConfigText(b?.id, b?.line_count ?? 0)
  const goTo = useMemo(() => (from ? { line: from } : null), [from])
  const [line, setLine] = useState('')
  if (q.isPending) return <SkeletonRows />
  if (q.isError) return <ErrorState error={q.error} onRetry={q.refetch} />
  if (!b) return <NoBackup />
  return (
    <div className="overflow-hidden rounded-panel border border-line">
      <div className="flex flex-wrap items-center gap-2 border-b border-line bg-surface px-4 py-2">
        <div className="w-72 max-w-full"><Select aria-label="Versão" value={b.id} onChange={(e) => filters.set({ backup: e.target.value, linha: null })}>{backups.map((x) => <option key={x.id} value={x.id}>{versionName(x)}</option>)}</Select></div>
        <form className="flex items-center gap-2" onSubmit={(e) => { e.preventDefault(); if (line) filters.set({ linha: String(Math.min(b.line_count, Math.max(1, Number(line)))) }) }}>
          <label htmlFor="ir-linha" className="text-sm">Ir para a linha</label>
          <input id="ir-linha" inputMode="numeric" className="h-11 w-20 rounded-control border border-line-strong bg-canvas px-2 text-sm" value={line} onChange={(e) => setLine(e.target.value.replace(/\D/g, ''))} />
        </form>
        <span className="text-sm text-ink-2 sm:ml-auto">{fmtNumber(b.line_count)} linhas, senhas ocultas</span>
      </div>
      {text.error ? <ErrorState error={text.error} /> : <ConfigViewer key={b.id} lineCount={b.line_count} {...text} goTo={goTo} highlight={from ? [from, to || from] : null} className="h-[70dvh] py-2" />}
    </div>
  )
}

function History({ device }) {
  const q = useQuery({ queryKey: ['backups', device.id], queryFn: () => api(`/devices/${device.id}/backups`) })
  const [open, setOpen] = useState(null)
  const diff = useQuery({ queryKey: ['diff', open], queryFn: () => api(`/backups/${open}/diff`), enabled: Boolean(open) })
  return (
    <QueryState query={q}>
      {(d) =>
        d.items.length === 0 ? (
          <NoBackup />
        ) : (
          <ol className="space-y-3">
            {d.items.map((b, i) => (
              <li key={b.id} className="overflow-hidden rounded-panel border border-line bg-surface">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-sm">
                  <span className="min-w-0 flex-1 basis-56">
                    <span className="font-medium">{versionName(b)}</span>{i === 0 && <span className="text-ink-2"> · atual</span>}
                    <span className="block text-xs wrap-anywhere text-ink-2">{b.uploaded_by_name ? `${b.filename}, enviado por ${b.uploaded_by_name}` : 'Coletado pelo Mimic'}</span>
                  </span>
                  {b.hold && <HoldLink backup={b} />}
                  <Link to={`?aba=configuracao&backup=${b.id}`} className={buttonClass('quiet', 'sm')}>Ver texto</Link>
                  {i < d.items.length - 1 && <Button size="sm" aria-expanded={open === b.id} onClick={() => setOpen(open === b.id ? null : b.id)}>{open === b.id ? 'Fechar' : 'O que mudou'}</Button>}
                </div>
                {open === b.id && (
                  <div className="border-t border-line bg-code">
                    <QueryState query={diff} skeleton={<SkeletonRows rows={3} className="h-6" />}>
                      {(x) =>
                        x.hunks.length === 0 ? <p className="px-4 py-3 text-sm text-ink-2">Nada mudou no texto mascarado.</p> : (
                          <div className="max-h-[60dvh] overflow-y-auto">
                            {x.hunks.map((h, n) => (
                              <div key={n} className={cx('py-1.5', n > 0 && 'border-t border-line')}>
                                {h.lines.map((l, k) => <ConfigLine key={k} number={l.new_line ?? l.old_line} text={l.text} sign={l.op} />)}
                              </div>
                            ))}
                          </div>
                        )
                      }
                    </QueryState>
                  </div>
                )}
              </li>
            ))}
          </ol>
        )
      }
    </QueryState>
  )
}

function NoBackup() {
  const { id } = useParams()
  const { user } = useSession()
  if (!user.can_write) return <EmptyState icon={Upload} title="Sem backup">Este equipamento ainda não tem configuração guardada.</EmptyState>
  return <EmptyState icon={Upload} title="Sem backup" action={<Link to={`/network/enviar?equipamento=${id}`} className={buttonClass('primary')}>Enviar backup</Link>}>Ainda não há configuração guardada deste equipamento.</EmptyState>
}

function SentFiles({ device }) {
  const q = useQuery({ queryKey: ['backups', device.id], queryFn: () => api(`/devices/${device.id}/backups`) })
  const items = q.data?.items.filter((b) => b.uploaded_by_name || b.hold) ?? []
  if (!items.length) return null
  return (
    <section>
      <h2 className="mb-2 text-base font-semibold">Enviados por pessoas ou a conferir</h2>
      <ul className="space-y-2">
        {items.map((b) => (
          <li key={b.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-panel border border-line bg-surface px-4 py-3 text-sm">
            <span className="min-w-0 flex-1 basis-56"><span className="font-medium">{fmtDate(b.uploaded_at)}</span><span className="block text-xs wrap-anywhere text-ink-2">{b.uploaded_by_name ? `${b.filename}, enviado por ${b.uploaded_by_name}` : 'Coletado pelo Mimic'}</span></span>
            {b.hold && <HoldLink backup={b} />}
            <Link to={`?aba=configuracao&backup=${b.id}`} className={buttonClass('quiet', 'sm')}>Ver texto</Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function HoldLink({ backup }) {
  const { user } = useSession()
  return user.can_write ? <Link to={`/network/conferir/${backup.id}`} className={buttonClass('secondary', 'sm')}><KeyRound size={15} aria-hidden />Conferir senhas</Link> : <span className="text-warn">Espera conferência</span>
}

/** Files sent by a person, which the AI reads too. */
function SshBackups({ device }) {
  return <div className="space-y-7"><Versions nodeId={device.collection.node_id} name={device.name} /><SentFiles device={device} /></div>
}

/** What the SSH collection of the device says, in the top of the page. */
function CollectionFacts({ device, node }) {
  const c = device.collection
  return (
    <FactRow items={[
      ['Situação', <CollectionBadge key="s" status={c.status}>{device.last_backup_at && `, ${fmtAgo(device.last_backup_at)}`}</CollectionBadge>],
      ['Endereço', <span key="e" className="font-mono">{c.ip}:{c.port}</span>],
      ['Credencial', node && (node.credential_name || (node.username ? 'Usuário próprio' : 'Não informada'))],
      ['Rotina', node && (node.schedule_type === 'routine' ? node.routine_name || 'Não escolhida' : fmtSchedule(node))],
      ['Próximo backup', c.status === 'pausado' ? 'Pausado' : c.next_backup_at && fmtDay(c.next_backup_at)],
    ]} />
  )
}

// Addresses saved when the page had other parts.
const OLD_TABS = { historico: '', inventario: 'dados', configuracao: 'dados' }

export default function DevicePage() {
  const { user } = useSession()
  const id = Number(useParams().id)
  const filters = useFilters()
  const asked = filters.get('aba')
  const tab = OLD_TABS[asked] ?? asked
  const q = useQuery({ queryKey: ['device', id], queryFn: () => api(`/devices/${id}`), refetchInterval: 30_000 })
  const nodeId = q.data?.collection?.node_id
  const node = useQuery({ ...nodeQuery(nodeId), enabled: Boolean(nodeId) })
  const findings = useQuery(openFindings(id))
  const links = useQuery(linksQuery(id))
  const { run, busy } = useAction()
  useTitle(q.data?.name ?? 'Equipamento')
  const toLine = (backup, a, b) => filters.set({ aba: 'configuracao', backup, linha: a === b ? a : `${a}-${b}` }, { replace: false })
  const go = (aba) => filters.set({ aba, linha: null, backup: null, versao: null, porta: null, periodo: null }, { replace: false })
  const last = node.data?.backups.find((b) => b.status === 'success')
  return (
    <Page>
      <QueryState query={q}>
        {(d) => {
          const tabs = [
            ['', 'Backups', node.data?.backups.filter((b) => b.status === 'success').length],
            ['monitoramento', 'Monitoramento'],
            ['ligacoes', 'Ligações', links.data?.items.length],
            ['dados', 'Dados'],
            ['achados', 'IA', findings.data?.items.length],
          ]
          return (
            <>
              <PageTitle mono title={d.name} back={{ to: '/network/equipamentos', label: 'Equipamentos' }} description={[d.site_name, [d.vendor && vendorLabel(d.vendor), d.model].filter(Boolean).join(' '), d.os_version && `versão ${d.os_version}`].filter(Boolean).join(' · ')}>
                {user.can_write && <Link to={`/network/equipamentos/${id}/editar`} className={buttonClass()}><Pencil size={16} aria-hidden />Editar</Link>}
                {last && <Button icon={Download} busy={busy} onClick={() => run(() => downloadBackup(d.name, last.id, user), { success: (m) => m })}>Baixar</Button>}
                {d.collection ? <BackupNow nodeId={d.collection.node_id} name={d.name} /> : user.can_write && <Link to={`/network/enviar?equipamento=${id}`} className={buttonClass()}><Upload size={16} aria-hidden />Enviar backup</Link>}
                {d.reading !== 'oculto' && <a href={claudeUrl(askAbout(d.name))} target="_blank" rel="noreferrer" className={buttonClass('primary')}>Investigar no Claude<ExternalLink size={16} aria-hidden /></a>}
              </PageTitle>
              {d.collection && <CollectionFacts device={d} node={node.data?.node} />}
              {node.data?.node.last_status === 'error' && (
                <Notice tone="danger" title={node.data.node.host_key_changed ? 'A chave SSH mudou' : 'O último backup falhou'} action={node.data.node.host_key_changed && user.can_write && tab !== 'dados' && <Button size="sm" icon={KeyRound} onClick={() => go('dados')}>Conferir chave</Button>}>
                  <span className="wrap-anywhere">{node.data.node.host_key_changed ? 'Confirme se o equipamento foi trocado antes de aceitar a chave nova.' : node.data.node.last_error || 'O equipamento não respondeu.'}</span>
                </Notice>
              )}
              {d.reading === 'oculto' && <Notice title="Oculto da IA">O Mimic faz o backup, mas nenhuma IA vê este equipamento nem os arquivos dele.{user.can_write && ' Para mudar, marque Mostrar para a IA em Editar.'}</Notice>}
              {d.reading === 'aguardando_liberacao' && <Notice tone="warn" title="A IA ainda não pode ler este arquivo" action={user.can_write && <Link to={`/network/conferir/${d.current_backup_id}`} className={buttonClass('secondary', 'sm')}>Conferir senhas</Link>}>Confira se todas as senhas foram mascaradas e libere.</Notice>}
              <Tabs label="Partes do equipamento" items={tabs.map(([k, label, count]) => ({ label, count, on: tab === k, onClick: () => go(k) }))} />
              {tab === '' && (d.collection ? <SshBackups device={d} /> : <History device={d} />)}
              {tab === 'monitoramento' && <Monitoring id={id} name={d.name} />}
              {tab === 'ligacoes' && <Links device={d} />}
              {tab === 'achados' && <><DeviceCases id={id} /><Block title="Achados em aberto"><Findings id={id} /></Block><LiveQuery device={d} /></>}
              {asked === 'configuracao' && <Block title="Texto que a IA lê" action={<button type="button" className={textLink} onClick={() => go('dados')}>Voltar aos dados</button>}><Configuration device={d} filters={filters} /></Block>}
              {tab === 'dados' && asked !== 'configuracao' && (
                <>
                  <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-2"><div className="space-y-4"><Facts d={d} /><Section title="Ping"><PingControl id={d.id} /></Section></div>{d.collection && <CollectionSection device={d} />}</div>
                  <Block title="Inventário" action={d.current_backup_id && <button type="button" className={textLink} onClick={() => go('configuracao')}>{d.reading === 'oculto' ? 'Ver o texto sem senhas' : 'Ver o texto que a IA lê'}</button>}>
                    {d.reading === 'oculto' ? <p className="text-sm text-ink-2">A IA não lê este equipamento, então não há inventário.</p> : <Inventory device={d} toLine={toLine} />}
                  </Block>
                </>
              )}
            </>
          )
        }}
      </QueryState>
    </Page>
  )
}
