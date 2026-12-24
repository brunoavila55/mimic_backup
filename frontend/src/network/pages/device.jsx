import { useQuery } from '@tanstack/react-query'
import { ChevronRight, FileText, KeyRound, Pencil, Trash2, Upload } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { ConfigLine, ConfigViewer } from '../components/config-viewer'
import { DeviceDialog } from '../components/device-form'
import { LinkDialog } from '../components/link-form'
import { QuickLink } from '../components/quick-link'
import { Button, buttonClass, Coverage, cx, Dialog, EmptyState, ErrorState, Notice, QueryState, Section, Select, SeverityBadge, SkeletonRows, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtAgo, fmtCapacity, fmtDate, fmtNumber } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { itemKindLabel, linkKindLabel, roleLabel, vendorLabel } from '../lib/labels'
import { useConfigText } from '../lib/use-config-text'

const TABS = [['', 'Resumo'], ['inventario', 'Inventário'], ['configuracao', 'Configuração'], ['historico', 'Histórico']]

function Findings({ id }) {
  const q = useQuery({ queryKey: ['findings', { device_id: id, status: 'aberto,confirmado' }], queryFn: () => api(`/findings?device_id=${id}&status=aberto,confirmado`) })
  return (
    <Section title="Achados em aberto" flush>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) =>
          d.items.length === 0 ? (
            <p className="px-4 py-4 text-sm text-ink-2">Nenhum achado em aberto neste equipamento.</p>
          ) : (
            <ul>
              {d.items.map((f) => (
                <li key={f.id} className="border-b border-line last:border-0">
                  <Link to={`/network/achados?equipamento=${id}&achado=${f.id}`} className="flex items-start gap-3 px-4 py-3 -outline-offset-2 hover:bg-surface-2">
                    <SeverityBadge severity={f.severity} className="w-20" />
                    <span className="min-w-0 flex-1 font-medium text-pretty">{f.title}</span>
                    <ChevronRight size={18} className="shrink-0 text-ink-3" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          )
        }
      </QueryState>
    </Section>
  )
}

function Links({ device }) {
  const q = useQuery({ queryKey: ['links', device.id], queryFn: () => api(`/links?device_id=${device.id}`) })
  const [editing, setEditing] = useState(null)
  return (
    <Section title="Ligado em" flush>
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
                  {l.status === 'sugerida' ? <Link to="/network/mapa?modo=lista" className={buttonClass('quiet', 'sm')}>Conferir</Link> : <Button size="sm" look="quiet" onClick={() => setEditing(l)}>Editar</Button>}
                </li>
              )
            })}
          </ul>
        )}
      </QueryState>
      <div className="p-4"><QuickLink fixed={device} /></div>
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
    ['Backup', d.last_backup_at && `${fmtDate(d.last_backup_at)} (${fmtAgo(d.last_backup_at)})`],
    ['Coleta', d.node_id ? <Link key="n" to={`/nodes/${d.node_id}`} className="text-action hover:underline">Automática, por SSH</Link> : 'Manual, por arquivo ou texto'],
    ['Leitura', <Coverage key="l" value={d.coverage} reading={d.reading} />],
    ['Origem dos logs', d.addresses.join(', ')],
  ].filter(([, v]) => v)
  return (
    <Section title="Dados">
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
        {facts.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-ink-2">{k}</dt>
            <dd className="wrap-anywhere">{v}</dd>
          </div>
        ))}
        {d.paths.length > 0 && (
          <>
            <dt className="text-ink-2">Caminhos</dt>
            <dd className="flex flex-wrap gap-x-3">{d.paths.map((p) => <Link key={p.id} to={`/network/mapa?caminho=${p.id}`} className="text-action hover:underline">{p.name}</Link>)}</dd>
          </>
        )}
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
          return <EmptyState icon={FileText} title="Inventário vazio">{device.reading === 'sem_backup' ? 'Envie o .txt deste equipamento primeiro.' : 'O Claude Code preenche o inventário quando lê este backup.'}</EmptyState>
        }
        const kinds = Object.keys(itemKindLabel).filter((k) => d.items.some((i) => i.kind === k))
        return (
          <div className="space-y-4 p-4 lg:p-6">
            {device.reading === 'parcial' && <Notice>O Claude leu {device.coverage}% deste arquivo. Pode faltar item aqui.</Notice>}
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
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b border-line bg-surface-2 px-4 py-2 lg:px-6">
        <div className="w-72 max-w-full"><Select aria-label="Versão" value={b.id} onChange={(e) => filters.set({ backup: e.target.value, linha: null })}>{backups.map((x) => <option key={x.id} value={x.id}>{versionName(x)}</option>)}</Select></div>
        <form className="flex items-center gap-2" onSubmit={(e) => { e.preventDefault(); if (line) filters.set({ linha: String(Math.min(b.line_count, Math.max(1, Number(line)))) }) }}>
          <label htmlFor="ir-linha" className="text-sm">Ir para a linha</label>
          <input id="ir-linha" inputMode="numeric" className="h-9 w-20 rounded-control border border-line-strong bg-surface px-2 text-sm" value={line} onChange={(e) => setLine(e.target.value.replace(/\D/g, ''))} />
        </form>
        <span className="text-sm text-ink-2 sm:ml-auto">{fmtNumber(b.line_count)} linhas, com senhas mascaradas</span>
      </div>
      {text.error ? <ErrorState error={text.error} /> : <ConfigViewer key={b.id} lineCount={b.line_count} {...text} goTo={goTo} highlight={from ? [from, to || from] : null} className="min-h-0 flex-1 py-2" />}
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
          <ol className="space-y-3 p-4 lg:p-6">
            {d.items.map((b, i) => (
              <li key={b.id} className="overflow-hidden rounded-panel border border-line bg-surface">
                <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-sm">
                  <span className="min-w-0 flex-1 basis-56">
                    <span className="font-medium">{versionName(b)}</span>{i === 0 && <span className="text-ink-2"> · atual</span>}
                    <span className="block text-xs wrap-anywhere text-ink-2">{b.uploaded_by_name ? `${b.filename}, enviado por ${b.uploaded_by_name}` : 'Coletado pelo Mimic'}</span>
                  </span>
                  {b.hold && <Link to={`/network/conferir/${b.id}`} className={buttonClass('secondary', 'sm')}><KeyRound size={15} aria-hidden />Conferir senhas</Link>}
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
  return <EmptyState icon={Upload} title="Sem backup" action={<Link to={`/network/enviar?equipamento=${id}`} className={buttonClass('primary')}>Enviar backup</Link>}>Este equipamento foi cadastrado só com nome e função.</EmptyState>
}

function DeleteDialog({ device, onClose }) {
  const { run, busy } = useAction()
  const navigate = useNavigate()
  const remove = async () => {
    if (await run(() => api(`/devices/${device.id}`, { method: 'DELETE' }), { success: `${device.name} foi apagado.` })) navigate('/network/equipamentos', { replace: true })
  }
  return (
    <Dialog title={`Apagar ${device.name}?`} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar equipamento</Button></>}>
      <p>Apaga também os backups, o inventário e as ligações dele. Ele sai dos caminhos em que aparece. Não tem volta.</p>
    </Dialog>
  )
}

export default function DevicePage() {
  const id = Number(useParams().id)
  const filters = useFilters()
  const tab = filters.get('aba')
  const [dialog, setDialog] = useState(null)
  const q = useQuery({ queryKey: ['device', id], queryFn: () => api(`/devices/${id}`) })
  useTitle(q.data?.name ?? 'Equipamento')
  const toLine = (backup, a, b) => filters.set({ aba: 'configuracao', backup, linha: a === b ? a : `${a}-${b}` }, { replace: false })
  return (
    <QueryState query={q}>
      {(d) => (
        <div className="flex h-full flex-col">
          <header className="border-b border-line bg-surface px-4 pt-4 lg:px-6">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="min-w-0">
                <h1 className="font-mono text-xl font-medium wrap-anywhere">{d.name}</h1>
                <p className="text-sm text-ink-2">{[roleLabel[d.role], d.site_name, d.vendor && vendorLabel(d.vendor), d.model].filter(Boolean).join(' · ')}</p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Link to={`/network/enviar?equipamento=${id}`} className={buttonClass('secondary')}><Upload size={16} aria-hidden />Enviar backup</Link>
                <Button icon={Pencil} onClick={() => setDialog('edit')}>Editar</Button>
                {!d.node_id && <Button look="quiet" icon={Trash2} aria-label="Apagar equipamento" onClick={() => setDialog('delete')} />}
              </div>
            </div>
            <nav aria-label="Partes do equipamento" className="mt-2 flex gap-5 overflow-x-auto text-sm">
              {TABS.map(([k, l]) => (
                <button key={k} type="button" aria-current={tab === k ? 'page' : undefined} onClick={() => filters.set({ aba: k, linha: null, backup: null })} className={cx('shrink-0 border-b-2 py-2.5 font-medium -outline-offset-2', tab === k ? 'border-action' : 'border-transparent text-ink-2 hover:text-ink')}>{l}</button>
              ))}
            </nav>
          </header>
          {tab === 'configuracao' ? (
            <Configuration device={d} filters={filters} />
          ) : (
            <div className="min-h-0 flex-1 overflow-y-auto">
              {tab === 'inventario' && <Inventory device={d} toLine={toLine} />}
              {tab === 'historico' && <History device={d} />}
              {tab === '' && (
                <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 p-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] lg:p-6">
                  <div className="space-y-4">
                    {d.reading === 'aguardando_liberacao' && <Notice tone="warn" title="O Claude ainda não pode ler este arquivo" action={<Link to={`/network/conferir/${d.current_backup_id}`} className={buttonClass('secondary', 'sm')}>Conferir senhas</Link>}>Confira se todas as senhas foram mascaradas e libere.</Notice>}
                    <Findings id={id} />
                    <Links device={d} />
                  </div>
                  <Facts d={d} />
                </div>
              )}
            </div>
          )}
          {dialog === 'edit' && <DeviceDialog device={d} onClose={() => setDialog(null)} />}
          {dialog === 'delete' && <DeleteDialog device={d} onClose={() => setDialog(null)} />}
        </div>
      )}
    </QueryState>
  )
}
