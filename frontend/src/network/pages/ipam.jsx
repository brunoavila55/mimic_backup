import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Network, Plus, Sparkles } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { linkRefresh } from '../components/link-form'
import { Button, buttonClass, CopyButton, cx, Dialog, EmptyState, Field, Input, Notice, PageHeader, QueryState, Section, Select, useAction } from '../components/ui'
import { api, query } from '../lib/api'
import { fmtDate, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'

const row = 'flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 text-sm last:border-0'
const open = (prefix) => `/network/ips?rede=${encodeURIComponent(prefix)}`
const kindText = { interface: 'Em uso', rota: 'Rota', agregado: 'Só anunciado', pool: 'Pool', citado: 'Citado', reserva: 'Reservado', rede: 'Rede cadastrada', especial: 'Não usar' }
const percent = (n) => (n > 0 && n < 1 ? 'menos de 1%' : `${Math.round(n)}%`)

function Usage({ value }) {
  return <span aria-hidden className="block h-1.5 w-24 overflow-hidden rounded-full bg-surface-3"><span className="block h-full bg-action" style={{ width: `${value}%` }} /></span>
}

/* ---------- organize ---------- */

function JobResult({ job }) {
  if (job.running) return <Notice title="Organizando a rede">{job.step}. Pode sair desta tela, isso continua sozinho.</Notice>
  if (!job.finished_at) return null
  const found = [job.links && plural(job.links, 'ligação sugerida', 'ligações sugeridas'), job.names && plural(job.names, 'sub-rede com nome', 'sub-redes com nome')].filter(Boolean).join(' e ')
  return (
    <Notice tone={job.error ? 'danger' : 'info'} title={job.error ? 'A organização parou no meio' : found || 'Nada novo desta vez'} action={job.links > 0 && <Link to="/network/mapa?modo=lista" className={buttonClass('secondary', 'sm')}>Conferir ligações</Link>}>
      {job.error || `Terminou em ${fmtDate(job.finished_at)}.`}{job.error && found && ` Até ali: ${found}.`}{job.skipped > 0 && ` A LLM não respondeu direito sobre ${plural(job.skipped, 'item', 'itens')}. Um modelo maior costuma resolver.`}
    </Notice>
  )
}

/* ---------- registered networks ---------- */

function AddNetwork({ onClose }) {
  const { run, busy } = useAction()
  const [form, setForm] = useState({ prefix: '', name: '' })
  const submit = async (e) => {
    e.preventDefault()
    if (await run(() => api('/ipam/networks', { method: 'POST', body: form }), { refresh: ['ipam'], success: 'Rede cadastrada.' })) onClose()
  }
  return (
    <Dialog title="Cadastrar uma rede" onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button type="submit" form="add-network" look="primary" busy={busy}>Cadastrar</Button></>}>
      <form id="add-network" onSubmit={submit} className="grid gap-3">
        <Field label="Rede" hint="IPv4 ou IPv6, com o tamanho.">{(p) => <Input {...p} required autoComplete="off" spellCheck={false} className="font-mono" placeholder="198.51.100.0/22" value={form.prefix} onChange={(e) => setForm({ ...form, prefix: e.target.value })} />}</Field>
        <Field label="Nome" optional>{(p) => <Input {...p} maxLength={80} placeholder="Bloco público" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />}</Field>
      </form>
    </Dialog>
  )
}

function Networks() {
  const { user } = useSession()
  const client = useQueryClient()
  const { run, busy } = useAction()
  const [adding, setAdding] = useState(false)
  const q = useQuery({ queryKey: ['ipam'], queryFn: () => api('/ipam'), refetchInterval: (s) => (s.state.data?.job.running ? 2000 : false) })
  const running = q.data?.job.running
  const before = useRef(running)
  useEffect(() => {
    if (before.current && !running) linkRefresh.forEach((k) => client.invalidateQueries({ queryKey: [k] }))
    before.current = running
  }, [running, client])
  const organize = () => run(() => api('/ipam/organize', { method: 'POST' }), { refresh: ['ipam'] })
  return (
    <>
      <PageHeader title="Endereços IP" description="O que está em uso é lido dos últimos backups. Cadastre as redes da empresa para ver o que está livre.">
        {user.can_write && q.data?.devices > 0 && <Button icon={Sparkles} busy={busy || running} onClick={organize}>Organizar</Button>}
        {user.can_write && <Button look="primary" icon={Plus} onClick={() => setAdding(true)}>Cadastrar rede</Button>}
      </PageHeader>
      <div className="max-w-4xl space-y-4 px-4 pb-8 lg:px-6">
        <QueryState query={q}>
          {(d) => (
            <>
              <JobResult job={d.job} />
              <Section flush>
                {d.networks.length === 0 ? <EmptyState icon={Network} title="Nenhuma rede cadastrada">{user.can_write ? 'Comece pelo bloco público e pela rede de gerência.' : 'Elas aparecem aqui quando um administrador ou operador cadastrar.'}</EmptyState> : (
                  <ul>
                    {d.networks.map((n) => (
                      <li key={n.id} className="border-b border-line last:border-0">
                        <Link to={open(n.prefix)} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-sm -outline-offset-2 hover:bg-surface-2">
                          <span className="min-w-0 flex-1 basis-48"><span className="block font-mono font-medium wrap-anywhere">{n.prefix}</span><span className="text-ink-2">{n.name || 'Sem nome'}</span></span>
                          {n.ipv4 && <span className="text-ink-2"><Usage value={n.used_percent} />{percent(n.used_percent)} em uso</span>}
                          <span className="basis-44 text-ink-2">{n.largest_free ? <>Maior livre: <span className="font-mono text-ink">{n.largest_free}</span></> : 'Sem espaço livre'}</span>
                          <ChevronRight size={18} className="text-ink-3 max-sm:hidden" aria-hidden />
                        </Link>
                      </li>
                    ))}
                  </ul>
                )}
              </Section>
              <p className="text-sm text-ink-2">
                “Organizar” procura ligações entre os equipamentos{d.llm ? ` e usa a LLM (${d.provider === 'cloudflare' ? 'Cloudflare' : 'servidor próprio'}) para ler os comentários das portas e dar nome às sub-redes. Tudo entra como sugestão.` : '. Com uma LLM, também lê os comentários das portas e dá nome às sub-redes.'}{' '}
                {!d.llm && user.can_manage_users && <Link to="/settings/llm" className="text-action hover:underline">Configurar LLM</Link>}
              </p>
            </>
          )}
        </QueryState>
      </div>
      {adding && <AddNetwork onClose={() => setAdding(false)} />}
    </>
  )
}

/* ---------- one network ---------- */

function NameDialog({ title, label, initial = '', action, required, onSave, onClose, children }) {
  const { run, busy } = useAction()
  const [name, setName] = useState(initial)
  const submit = async (e) => {
    e.preventDefault()
    if (await run(() => onSave(name), { refresh: ['ipam'] })) onClose()
  }
  return (
    <Dialog title={title} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button type="submit" form="ip-name" look="primary" busy={busy}>{action}</Button></>}>
      <form id="ip-name" onSubmit={submit} className="grid gap-3 text-sm">
        {children}
        <Field label={label}>{(p) => <Input {...p} required={required} maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
      </form>
    </Dialog>
  )
}

function Sources({ items }) {
  const [all, setAll] = useState(false)
  const shown = all ? items : items.slice(0, 3)
  return (
    <ul className="basis-full text-xs text-ink-2">
      {shown.map((s, i) => (
        <li key={i} className="wrap-anywhere">
          <Link to={`/network/equipamentos/${s.device_id}?aba=configuracao&backup=${s.backup_id}&linha=${s.line}`} className="text-action hover:underline">{s.device}, linha {s.line}</Link>
          {s.port && <> · <span className="font-mono">{s.port}</span></>}{s.address && <> · <span className="font-mono">{s.address}</span></>}{s.comment && <> · {s.comment}</>}
        </li>
      ))}
      {items.length > 3 && <li><button type="button" className="text-action hover:underline" onClick={() => setAll(!all)}>{all ? 'Mostrar menos' : `Mais ${items.length - 3}`}</button></li>}
    </ul>
  )
}

function Entry({ e, canWrite, onName, onRelease }) {
  const [address, size] = (e.prefix ?? '').split('/')
  const single = size === (address.includes(':') ? '128' : '32')
  return (
    <li className={row}>
      <span className="min-w-0 flex-1 basis-48">
        {e.prefix && !single ? <Link to={open(e.prefix)} className="font-mono font-medium wrap-anywhere text-action hover:underline">{e.block}</Link> : <span className="font-mono font-medium wrap-anywhere">{single ? address : e.block}</span>}
        {e.name && <span className="block">{e.name}{e.by_llm && <span className="text-xs text-ink-3"> (sugestão da LLM)</span>}</span>}
      </span>
      <span className={cx('rounded-full px-2 py-0.5 text-xs font-medium', e.kind === 'interface' ? 'bg-ok-bg text-ok' : e.kind === 'citado' ? 'bg-warn-bg text-warn' : 'bg-surface-3 text-ink-2')}>{kindText[e.kind]}</span>
      {canWrite && e.prefix && !e.id && !['rede', 'especial'].includes(e.kind) && <Button size="sm" look="quiet" onClick={() => onName(e)}>{e.name ? 'Renomear' : 'Dar nome'}</Button>}
      {canWrite && e.id && <Button size="sm" look="quiet" onClick={() => onRelease(e)}>Soltar</Button>}
      {e.sources.length > 0 && <Sources items={e.sources} />}
    </li>
  )
}

function FreeFinder({ d, canWrite, onSize, onReserve }) {
  const bits = d.ipv4 ? 32 : 128
  const first = Number(d.prefix.split('/')[1])
  const sizes = Array.from({ length: bits - first + 1 }, (_, i) => first + i)
  return (
    <Section title="Achar espaço livre">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <label htmlFor="size">Preciso de um</label>
        <span className="w-44"><Select id="size" value={d.size} onChange={(e) => onSize(e.target.value)}>
          {sizes.map((s) => <option key={s} value={s}>/{s}{s === bits ? ' (um IP)' : d.ipv4 && s < 31 ? ` (${2 ** (32 - s) - 2} IPs)` : ''}</option>)}
        </Select></span>
      </div>
      {d.blocks.length === 0 ? <p className="mt-3 text-sm">Não sobrou nenhum /{d.size} nesta rede.</p> : (
        <ul className="mt-3 grid gap-x-6 sm:grid-cols-2">
          {d.blocks.map((b) => (
            <li key={b} className="flex items-center gap-2 border-b border-line py-1.5 text-sm">
              <span className="min-w-0 flex-1 font-mono wrap-anywhere">{b}</span>
              <CopyButton text={b} look="quiet" />
              {canWrite && <Button size="sm" onClick={() => onReserve(b)}>Reservar</Button>}
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-xs text-ink-2">Livre quer dizer que não aparece em nenhum backup. Um aparelho de cliente ou um equipamento fora do Mimic pode usar o IP: confira antes de configurar.</p>
    </Section>
  )
}

function NetworkView({ prefix }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [params, setParams] = useSearchParams()
  const [naming, setNaming] = useState(null)
  const [reserving, setReserving] = useState(null)
  const [releasing, setReleasing] = useState(null)
  const [removing, setRemoving] = useState(false)
  const size = params.get('tamanho')
  const list = useQuery({ queryKey: ['ipam'], queryFn: () => api('/ipam') })
  const q = useQuery({ queryKey: ['ipam', prefix, size], queryFn: () => api('/ipam/view' + query({ prefix, size })), placeholderData: (old) => (old?.prefix === prefix ? old : undefined) })
  const registered = list.data?.networks.find((n) => n.prefix === q.data?.prefix)
  const setSize = (v) => { params.set('tamanho', v); setParams(params, { replace: true }) }
  const remove = async () => {
    if (await run(() => api(`/ipam/networks/${registered.id}`, { method: 'DELETE' }), { refresh: ['ipam'], success: 'Rede tirada do cadastro.' })) setRemoving(false)
  }
  const release = async () => {
    if (await run(() => api(`/ipam/reservations/${releasing.id}`, { method: 'DELETE' }), { refresh: ['ipam'], success: 'Reserva solta.' })) setReleasing(null)
  }
  return (
    <>
      <PageHeader title={<span className="font-mono wrap-anywhere">{prefix}</span>} description={q.data && [q.data.name, q.data.ipv4 && `${percent(q.data.used_percent)} em uso`].filter(Boolean).join(' · ')}>
        <Link to="/network/ips" className={buttonClass()}><ChevronLeft size={16} aria-hidden />Todas as redes</Link>
        {user.can_write && registered && <Button look="quiet" onClick={() => setRemoving(true)}>Tirar do cadastro</Button>}
      </PageHeader>
      <div className="max-w-4xl space-y-4 px-4 pb-8 lg:px-6">
        <QueryState query={q}>
          {(d) => (
            <>
              <FreeFinder d={d} canWrite={user.can_write} onSize={setSize} onReserve={setReserving} />
              <Section title="O que aparece nos backups" flush>
                {d.entries.length === 0 ? <p className="px-4 py-3 text-sm">Nada desta rede aparece nos backups.</p> : <ul>{d.entries.map((e) => <Entry key={e.kind + e.block} e={e} canWrite={user.can_write} onName={setNaming} onRelease={setReleasing} />)}</ul>}
                {d.truncated && <p className="border-t border-line px-4 py-3 text-sm text-ink-2">A lista é longa demais e foi cortada. Abra uma parte menor da rede.</p>}
              </Section>
              <Section title="Livre">
                {d.free.length === 0 ? <p className="text-sm">Nada livre.</p> : <p className="flex flex-wrap gap-x-4 gap-y-1 font-mono text-sm">{d.free.map((f) => <span key={f} className="wrap-anywhere">{f}</span>)}</p>}
              </Section>
            </>
          )}
        </QueryState>
      </div>
      {naming && <NameDialog title={`Nome de ${naming.block}`} label="Para que serve" initial={naming.name} action="Salvar" onClose={() => setNaming(null)} onSave={(name) => api('/ipam/labels', { method: 'PUT', body: { prefix: naming.prefix, name } }).then(() => true)} />}
      {reserving && <NameDialog title={`Reservar ${reserving}`} label="Para quê" action="Reservar" required onClose={() => setReserving(null)} onSave={(name) => api('/ipam/reservations', { method: 'POST', body: { base: prefix, prefix: reserving, name } }).then(() => true)}><p>A reserva só vale no Mimic. Nada muda nos equipamentos.</p></NameDialog>}
      {releasing && <Dialog title={`Soltar ${releasing.block}?`} onClose={() => setReleasing(null)} footer={<><Button onClick={() => setReleasing(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={release}>Soltar</Button></>}><p>O bloco volta a aparecer como livre, se nenhum equipamento usar.</p></Dialog>}
      {removing && <Dialog title={`Tirar ${prefix} do cadastro?`} onClose={() => setRemoving(false)} footer={<><Button onClick={() => setRemoving(false)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Tirar</Button></>}><p>Só some da lista de redes. As reservas e os nomes continuam guardados.</p></Dialog>}
    </>
  )
}

export default function IpamPage() {
  useTitle('Endereços IP')
  const [params] = useSearchParams()
  const prefix = params.get('rede')
  return prefix ? <NetworkView key={prefix} prefix={prefix} /> : <Networks />
}
