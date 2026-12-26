import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Network, Plus, Sparkles } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { IpDetail } from '../components/ip-detail'
import { IpGrid } from '../components/ip-grid'
import { IpList } from '../components/ip-list'
import {
  fmtBig,
  fmtPercent,
  ipv4FreeSummary,
  isCut,
  matchSuggestedCells,
  openNetwork,
  pluralBig,
  summarizeView,
} from '../components/ip-meta'
import { linkRefresh } from '../components/link-form'
import {
  Button,
  buttonClass,
  CopyButton,
  cx,
  Dialog,
  EmptyState,
  Field,
  Input,
  Notice,
  PageHeader,
  QueryState,
  Section,
  Select,
  useAction,
} from '../components/ui'
import { api, query } from '../lib/api'
import { fmtDate, fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { freeRuns, parseRange, spaceOf } from '../lib/ip-space'
import { useSession } from '../lib/session'

/* ---------- organize ---------- */

function JobResult({ job }) {
  if (job.running) return <Notice title="Organizando a rede">{job.step}. Pode sair desta tela, isso continua sozinho.</Notice>
  if (!job.finished_at) return null
  const found = [
    job.links && plural(job.links, 'ligação sugerida', 'ligações sugeridas'),
    job.names && plural(job.names, 'sub-rede com nome', 'sub-redes com nome'),
  ]
    .filter(Boolean)
    .join(' e ')
  return (
    <Notice
      tone={job.error ? 'danger' : 'info'}
      title={job.error ? 'A organização parou no meio' : found || 'Nada novo desta vez'}
      action={
        job.links > 0 && (
          <Link to="/network/mapa?modo=lista" className={buttonClass('secondary', 'sm')}>
            Conferir ligações
          </Link>
        )
      }
    >
      {job.error || `Terminou em ${fmtDate(job.finished_at)}.`}
      {job.error && found && ` Até ali: ${found}.`}
      {job.skipped > 0 && ` A LLM não respondeu direito sobre ${plural(job.skipped, 'item', 'itens')}. Um modelo maior costuma resolver.`}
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
    <Dialog
      title="Cadastrar uma rede"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancelar</Button>
          <Button type="submit" form="add-network" look="primary" busy={busy}>
            Cadastrar
          </Button>
        </>
      }
    >
      <form id="add-network" onSubmit={submit} className="grid gap-3">
        <Field label="Rede" hint="IPv4 ou IPv6, com o tamanho.">
          {(p) => (
            <Input
              {...p}
              required
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              placeholder="198.51.100.0/22"
              value={form.prefix}
              onChange={(e) => setForm({ ...form, prefix: e.target.value })}
            />
          )}
        </Field>
        <Field label="Nome" optional>
          {(p) => (
            <Input
              {...p}
              maxLength={80}
              placeholder="Bloco público"
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
            />
          )}
        </Field>
      </form>
    </Dialog>
  )
}

function NetworkUsageBar({ usedPercent, hasFree }) {
  const used = Math.max(0, Math.min(100, usedPercent ?? 0))
  const usedTone = used >= 95 ? 'bg-danger' : used >= 85 ? 'bg-warn' : 'bg-action'
  return (
    <span
      aria-hidden
      className={cx(
        'flex h-2 w-full overflow-hidden rounded-full',
        hasFree ? 'bg-(color:--ip-free-bg) ring-1 ring-inset ring-(color:--ip-free-line)/50' : 'bg-surface-3',
      )}
    >
      {used > 0 && <span className={cx('block h-full', usedTone)} style={{ width: `${used}%` }} />}
    </span>
  )
}

function NetworkRow({ n }) {
  const v4 = ipv4FreeSummary(n)
  const hasFree = v4 ? v4.free > 0 : Boolean(n.largest_free)
  return (
    <li className="border-b border-line last:border-0">
      <Link
        to={openNetwork(n.prefix)}
        className="grid items-center gap-x-4 gap-y-2 px-4 py-3 text-sm -outline-offset-2 transition-colors hover:bg-surface-2 md:grid-cols-[minmax(0,1.4fr)_12rem_9.5rem_10.5rem_1.25rem]"
      >
        <span className="min-w-0">
          <span className="block font-mono font-semibold wrap-anywhere text-ink">{n.prefix}</span>
          <span className="block text-ink-2 wrap-anywhere">
            {n.name || 'Sem nome'}
            {n.subnets > 0 && <span className="text-xs text-ink-3"> · {plural(n.subnets, 'sub-rede', 'sub-redes')}</span>}
          </span>
        </span>

        {v4 ? (
          <span className="min-w-0 space-y-1">
            <NetworkUsageBar usedPercent={n.used_percent} hasFree={hasFree} />
            <span className="flex items-center justify-between gap-2 text-xs tnum">
              <span className="text-ink-2">{fmtPercent(n.used_percent)} em uso</span>
              <span className={cx('md:hidden', v4.free > 0 ? 'font-medium text-ok' : 'text-ink-3')}>
                {plural(v4.free, 'livre', 'livres')}
              </span>
            </span>
          </span>
        ) : (
          <span className="text-xs text-ink-3">IPv6</span>
        )}

        <span className="hidden min-w-0 tnum md:block">
          {v4 ? (
            <>
              <span className={cx('block font-semibold', v4.free > 0 ? 'text-ok' : 'text-ink-3')}>
                {plural(v4.free, 'IP livre', 'IPs livres')}
              </span>
              <span className="block text-xs text-ink-3">de {fmtNumber(v4.total)}</span>
            </>
          ) : (
            <span className="text-xs text-ink-3">Ver blocos</span>
          )}
        </span>

        <span className="min-w-0 text-xs md:text-sm">
          <span className="text-ink-3 md:hidden">Maior livre: </span>
          {n.largest_free ? (
            <span className="font-mono font-medium wrap-anywhere text-ok">{n.largest_free}</span>
          ) : (
            <span className="text-ink-3">Sem espaço livre</span>
          )}
        </span>

        <ChevronRight size={18} className="hidden justify-self-end text-ink-3 md:block" aria-hidden />
      </Link>
    </li>
  )
}

function Networks() {
  const { user } = useSession()
  const client = useQueryClient()
  const { run, busy } = useAction()
  const [adding, setAdding] = useState(false)
  const q = useQuery({
    queryKey: ['ipam'],
    queryFn: () => api('/ipam'),
    refetchInterval: (s) => (s.state.data?.job.running ? 2000 : false),
  })
  const running = q.data?.job.running
  const before = useRef(running)
  useEffect(() => {
    if (before.current && !running) linkRefresh.forEach((k) => client.invalidateQueries({ queryKey: [k] }))
    before.current = running
  }, [running, client])
  const organize = () => run(() => api('/ipam/organize', { method: 'POST' }), { refresh: ['ipam'] })

  return (
    <>
      <PageHeader
        title="Endereços IP"
        description="O que está em uso é lido dos últimos backups. Cadastre as redes da empresa para ver o que está livre."
      >
        {user.can_write && q.data?.devices > 0 && (
          <Button icon={Sparkles} busy={busy || running} onClick={organize}>
            Organizar
          </Button>
        )}
        {user.can_write && (
          <Button look="primary" icon={Plus} onClick={() => setAdding(true)}>
            Cadastrar rede
          </Button>
        )}
      </PageHeader>
      <div className="max-w-5xl space-y-4 px-4 pb-8 lg:px-6">
        <QueryState query={q}>
          {(d) => (
            <>
              <JobResult job={d.job} />
              <Section flush>
                {d.networks.length === 0 ? (
                  <EmptyState icon={Network} title="Nenhuma rede cadastrada">
                    {user.can_write
                      ? 'Comece pelo bloco público e pela rede de gerência.'
                      : 'Elas aparecem aqui quando um administrador ou operador cadastrar.'}
                  </EmptyState>
                ) : (
                  <>
                    <div
                      aria-hidden
                      className="hidden items-center gap-x-4 border-b border-line bg-surface-2/60 px-4 py-2 text-xs font-medium text-ink-3 md:grid md:grid-cols-[minmax(0,1.4fr)_12rem_9.5rem_10.5rem_1.25rem]"
                    >
                      <span>Rede</span>
                      <span>Ocupação</span>
                      <span>IPs livres</span>
                      <span>Maior bloco livre</span>
                      <span />
                    </div>
                    <ul>
                      {d.networks.map((n) => (
                        <NetworkRow key={n.id} n={n} />
                      ))}
                    </ul>
                  </>
                )}
              </Section>
              <p className="text-sm text-ink-2">
                “Organizar” procura ligações entre os equipamentos
                {d.llm
                  ? ` e usa a LLM (${d.provider === 'cloudflare' ? 'Cloudflare' : 'servidor próprio'}) para ler os comentários das portas e dar nome às sub-redes. Tudo entra como sugestão.`
                  : '. Com uma LLM, também lê os comentários das portas e dá nome às sub-redes.'}{' '}
                {!d.llm && user.can_manage_users && (
                  <Link to="/settings/llm" className="text-action hover:underline">
                    Configurar LLM
                  </Link>
                )}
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
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancelar</Button>
          <Button type="submit" form="ip-name" look="primary" busy={busy}>
            {action}
          </Button>
        </>
      }
    >
      <form id="ip-name" onSubmit={submit} className="grid gap-3 text-sm">
        {children}
        <Field label={label}>
          {(p) => <Input {...p} required={required} maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
      </form>
    </Dialog>
  )
}

function SummaryBar({ view, runs }) {
  const s = useMemo(() => summarizeView(view, runs), [view, runs])
  const reservedEntries = useMemo(() => (view.entries ?? []).filter((e) => e.kind === 'reserva').length, [view.entries])
  const usedEntries = useMemo(
    () => (view.entries ?? []).filter((e) => e.kind !== 'reserva' && e.kind !== 'agregado').length,
    [view.entries],
  )
  const freeLabel = s.huge
    ? plural(view.free.length, 'bloco livre', 'blocos livres')
    : pluralBig(s.free, 'IP livre', 'IPs livres')
  const usedLabel = s.huge ? plural(usedEntries, 'trecho em uso', 'trechos em uso') : pluralBig(s.used, 'em uso', 'em uso')
  const reservedLabel = s.huge
    ? plural(reservedEntries, 'reserva', 'reservas')
    : pluralBig(s.reserved, 'reservado', 'reservados')

  const barAria = `${fmtPercent(s.freePct)} livre, ${fmtPercent(s.usedPct)} em uso, ${fmtPercent(s.reservedPct)} reservado`

  return (
    <div className="rounded-panel border border-line bg-surface px-4 py-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2 text-sm">
        <div className="flex flex-wrap items-baseline gap-x-5 gap-y-1.5 tnum">
          <span className="inline-flex items-baseline gap-1.5">
            <span aria-hidden className="size-2.5 self-center rounded-full bg-(color:--ip-free-line)" />
            <span className="font-semibold text-ok">{freeLabel}</span>
            {!s.huge && <span className="text-xs text-ink-3">({fmtPercent(s.freePct)})</span>}
          </span>
          <span className="inline-flex items-baseline gap-1.5">
            <span aria-hidden className="size-2.5 self-center rounded-full bg-(color:--ip-used-line)" />
            <span className="font-medium text-ink">{usedLabel}</span>
          </span>
          <span className="inline-flex items-baseline gap-1.5">
            <span aria-hidden className="size-2.5 self-center rounded-full bg-(color:--ip-reserved-line)" />
            <span className="font-medium text-(color:--ip-reserved)">{reservedLabel}</span>
          </span>
        </div>
        {!s.huge && <span className="text-xs text-ink-3 tnum">Total: {fmtBig(s.total)}</span>}
      </div>

      <div
        role="img"
        aria-label={barAria}
        className="mt-2.5 flex h-2 w-full overflow-hidden rounded-full bg-surface-3"
      >
        {s.freePct > 0 && <span className="block h-full bg-(color:--ip-free-line)" style={{ width: `${s.freePct}%` }} />}
        {s.reservedPct > 0 && (
          <span className="block h-full bg-(color:--ip-reserved-line)" style={{ width: `${s.reservedPct}%` }} />
        )}
        {s.usedPct > 0 && <span className="block h-full bg-(color:--ip-used-line)" style={{ width: `${s.usedPct}%` }} />}
      </div>
      {isCut(view) && (
        <p className="mt-2 text-xs text-warn">
          A lista desta rede foi cortada por ser longa demais. Abra uma parte menor para ver todos os endereços.
        </p>
      )}
    </div>
  )
}

function BlockFinder({
  view,
  canWrite,
  hasGrid,
  narrow,
  onSize,
  onReserve,
  onHoverBlock,
  onPickBlock,
}) {
  const bits = view.ipv4 ? 32 : 128
  const first = Number(view.prefix.split('/')[1])
  const sizes = Array.from({ length: bits - first + 1 }, (_, i) => first + i)

  return (
    <div className="rounded-panel border border-line bg-surface p-3.5 sm:p-4">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <label htmlFor="size" className="font-medium text-ink">
            Preciso de um
          </label>
          <span className="w-44">
            <Select id="size" value={view.size} onChange={(e) => onSize(e.target.value)}>
              {sizes.map((s) => (
                <option key={s} value={s}>
                  /{s}
                  {s === bits ? ' (um IP)' : view.ipv4 && s < 31 ? ` (${2 ** (32 - s) - 2} IPs)` : ''}
                </option>
              ))}
            </Select>
          </span>
        </div>
        <span className="text-xs text-ink-2">
          {view.blocks.length === 0
            ? `Não sobrou nenhum /${view.size} nesta rede.`
            : `${plural(view.blocks.length, 'bloco sugerido', 'blocos sugeridos')}${hasGrid ? ', destacados na grade' : ''}`}
        </span>
      </div>

      {view.blocks.length > 0 && (
        <ul className={cx('mt-3 grid gap-2 sm:grid-cols-2', narrow ? 'lg:grid-cols-1' : 'xl:grid-cols-4')}>
          {view.blocks.map((b) => (
            <li
              key={b}
              onMouseEnter={() => onHoverBlock(b)}
              onMouseLeave={() => onHoverBlock(null)}
              className="flex flex-wrap items-center gap-x-2 rounded-control border border-(color:--ip-free-line)/70 bg-(color:--ip-free-bg)/55 py-1 pr-1 pl-2.5 text-sm max-sm:nth-[n+4]:hidden"
            >
              {hasGrid ? (
                <button
                  type="button"
                  onClick={() => onPickBlock(b)}
                  onFocus={() => onHoverBlock(b)}
                  onBlur={() => onHoverBlock(null)}
                  className={cx('flex-1 text-left font-mono text-xs font-semibold text-ok hover:underline', view.ipv4 ? 'whitespace-nowrap' : 'min-w-0 wrap-anywhere')}
                >
                  {b}
                </button>
              ) : (
                <span className="min-w-0 flex-1 font-mono text-xs font-semibold wrap-anywhere text-ok">{b}</span>
              )}
              <span className="ml-auto flex shrink-0 items-center">
                <CopyButton text={b} look="quiet" />
                {canWrite && (
                  <Button size="sm" look="quiet" onClick={() => onReserve(b)}>
                    Reservar
                  </Button>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}

      <p className="mt-3 text-xs text-ink-2">
        Livre quer dizer que não aparece em nenhum backup. Um aparelho de cliente ou um equipamento fora do Mimic pode usar o IP: confira antes de configurar.
      </p>
    </div>
  )
}

function NetworkContent({ view, canWrite, onSize, onName, onReserve, onRelease }) {
  const navigate = useNavigate()
  const focusSeq = useRef(0)
  const [selectedKey, setSelectedKey] = useState(null)
  const [hoveredBlock, setHoveredBlock] = useState(null)
  const [focusRequestKey, setFocusRequestKey] = useState(null)

  const space = useMemo(() => spaceOf(view), [view])
  const runs = useMemo(() => freeRuns(view), [view])
  const { keys: suggestedKeys, byBlock } = useMemo(
    () => matchSuggestedCells(space, view.blocks),
    [space, view.blocks],
  )
  const emphasizedKeys = useMemo(
    () => (hoveredBlock ? matchSuggestedCells(space, [hoveredBlock]).keys : null),
    [space, hoveredBlock],
  )

  const cellByKey = useMemo(() => {
    const map = new Map()
    if (!space) return map
    for (const g of space.groups) {
      for (const c of g.cells) map.set(c.key, c)
    }
    return map
  }, [space])

  const selectedCell = selectedKey ? cellByKey.get(selectedKey) ?? null : null

  const handleSelectCell = useCallback((cell) => setSelectedKey(cell.key), [])

  const handleOpenBlock = useCallback(
    (cell) => {
      navigate(openNetwork(cell.prefix))
    },
    [navigate],
  )

  const handlePickBlock = useCallback(
    (block) => {
      if (space?.mode === 'ip') {
        const key = byBlock.get(block)
        if (!key) return
        setSelectedKey(key)
        focusSeq.current += 1
        setFocusRequestKey({ key, seq: focusSeq.current })
      } else {
        navigate(openNetwork(block))
      }
    },
    [byBlock, space, navigate],
  )

  const finder = (
    <BlockFinder
      view={view}
      canWrite={canWrite}
      hasGrid={Boolean(space)}
      narrow={space?.mode === 'ip'}
      onSize={onSize}
      onReserve={onReserve}
      onHoverBlock={setHoveredBlock}
      onPickBlock={handlePickBlock}
    />
  )

  return (
    <>
      <SummaryBar view={view} runs={runs} />

      {space?.mode === 'ip' ? (
        <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
          <div className="space-y-4 lg:sticky lg:top-4 lg:order-last lg:max-h-[calc(100dvh-2rem)] lg:overflow-y-auto">
            <IpDetail
              cell={selectedCell}
              view={view}
              canWrite={canWrite}
              onClose={() => setSelectedKey(null)}
              onReserve={onReserve}
              onName={onName}
              onRelease={onRelease}
            />
            {finder}
          </div>
          <IpGrid
            space={space}
            selectedKey={selectedCell?.key ?? null}
            suggestedKeys={suggestedKeys}
            emphasizedKeys={emphasizedKeys}
            focusRequestKey={focusRequestKey}
            onSelectCell={handleSelectCell}
            onOpenBlock={handleOpenBlock}
          />
        </div>
      ) : (
        finder
      )}

      {space && space.mode === 'bloco' && (
        <IpGrid
          space={space}
          selectedKey={null}
          suggestedKeys={suggestedKeys}
          emphasizedKeys={emphasizedKeys}
          focusRequestKey={focusRequestKey}
          onSelectCell={handleSelectCell}
          onOpenBlock={handleOpenBlock}
        />
      )}

      <IpList
        view={view}
        runs={runs}
        canWrite={canWrite}
        onName={onName}
        onRelease={onRelease}
        onReserve={onReserve}
      />
    </>
  )
}

function findParentNetwork(networks, prefix) {
  const target = parseRange(prefix)
  if (!target || !networks?.length) return null
  let best = null
  let bestSize = null
  for (const n of networks) {
    if (n.prefix === prefix) continue
    const r = parseRange(n.prefix)
    if (!r || r.v6 !== target.v6) continue
    if (r.from <= target.from && r.to >= target.to) {
      const sz = r.to - r.from
      if (bestSize === null || sz < bestSize) {
        best = n
        bestSize = sz
      }
    }
  }
  return best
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
  const q = useQuery({
    queryKey: ['ipam', prefix, size],
    queryFn: () => api('/ipam/view' + query({ prefix, size })),
    placeholderData: (old) => (old?.prefix === prefix ? old : undefined),
  })
  const registered = list.data?.networks.find((n) => n.prefix === q.data?.prefix)
  const parentNetwork = useMemo(
    () => (registered ? null : findParentNetwork(list.data?.networks, q.data?.prefix ?? prefix)),
    [registered, list.data?.networks, q.data?.prefix, prefix],
  )

  const setSize = useCallback(
    (v) => {
      const next = new URLSearchParams(params)
      next.set('tamanho', v)
      setParams(next, { replace: true })
    },
    [params, setParams],
  )

  const remove = async () => {
    if (
      await run(() => api(`/ipam/networks/${registered.id}`, { method: 'DELETE' }), {
        refresh: ['ipam'],
        success: 'Rede tirada do cadastro.',
      })
    ) {
      setRemoving(false)
    }
  }
  const release = async () => {
    if (
      await run(() => api(`/ipam/reservations/${releasing.id}`, { method: 'DELETE' }), {
        refresh: ['ipam'],
        success: 'Reserva solta.',
      })
    ) {
      setReleasing(null)
    }
  }

  return (
    <>
      <PageHeader
        title={<span className="font-mono wrap-anywhere">{prefix}</span>}
        description={
          q.data && [q.data.name, q.data.ipv4 && `${fmtPercent(q.data.used_percent)} em uso`].filter(Boolean).join(' · ')
        }
      >
        {parentNetwork && (
          <Link to={openNetwork(parentNetwork.prefix)} className={buttonClass('quiet')}>
            <ChevronLeft size={16} aria-hidden />
            <span className="font-mono">{parentNetwork.prefix}</span>
          </Link>
        )}
        <Link to="/network/ips" className={buttonClass()}>
          <ChevronLeft size={16} aria-hidden />
          Todas as redes
        </Link>
        {user.can_write && registered && (
          <Button look="quiet" onClick={() => setRemoving(true)}>
            Tirar do cadastro
          </Button>
        )}
      </PageHeader>
      <div className="max-w-[1440px] space-y-4 px-4 pb-8 lg:px-6">
        <QueryState query={q}>
          {(d) => (
            <NetworkContent
              view={d}
              canWrite={user.can_write}
              onSize={setSize}
              onName={setNaming}
              onReserve={setReserving}
              onRelease={setReleasing}
            />
          )}
        </QueryState>
      </div>

      {naming && (
        <NameDialog
          title={`Nome de ${naming.block}`}
          label="Para que serve"
          initial={naming.name}
          action="Salvar"
          onClose={() => setNaming(null)}
          onSave={(name) => api('/ipam/labels', { method: 'PUT', body: { prefix: naming.prefix, name } }).then(() => true)}
        />
      )}
      {reserving && (
        <NameDialog
          title={`Reservar ${reserving}`}
          label="Para quê"
          action="Reservar"
          required
          onClose={() => setReserving(null)}
          onSave={(name) =>
            api('/ipam/reservations', { method: 'POST', body: { base: prefix, prefix: reserving, name } }).then(() => true)
          }
        >
          <p>A reserva só vale no Mimic. Nada muda nos equipamentos.</p>
        </NameDialog>
      )}
      {releasing && (
        <Dialog
          title={`Soltar ${releasing.block}?`}
          onClose={() => setReleasing(null)}
          footer={
            <>
              <Button onClick={() => setReleasing(null)}>Cancelar</Button>
              <Button look="danger" busy={busy} onClick={release}>
                Soltar
              </Button>
            </>
          }
        >
          <p>O bloco volta a aparecer como livre, se nenhum equipamento usar.</p>
        </Dialog>
      )}
      {removing && (
        <Dialog
          title={`Tirar ${prefix} do cadastro?`}
          onClose={() => setRemoving(false)}
          footer={
            <>
              <Button onClick={() => setRemoving(false)}>Cancelar</Button>
              <Button look="danger" busy={busy} onClick={remove}>
                Tirar
              </Button>
            </>
          }
        >
          <p>Só some da lista de redes. As reservas e os nomes continuam guardados.</p>
        </Dialog>
      )}
    </>
  )
}

export default function IpamPage() {
  useTitle('Endereços IP')
  const [params] = useSearchParams()
  const prefix = params.get('rede')
  return prefix ? <NetworkView key={prefix} prefix={prefix} /> : <Networks />
}
