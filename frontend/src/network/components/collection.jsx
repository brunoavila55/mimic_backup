import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Eye, KeyRound, Pencil, Play, Send } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { action, api } from '../../api/client'
import { fmtAgo, fmtDate, plural } from '../lib/format'
import { useSession } from '../lib/session'
import { ConfigLine } from './config-viewer'
import { Button, buttonClass, CollectionBadge, Dialog, EmptyState, Notice, QueryState, Section, Select, SkeletonRows, useAction, useToast } from './ui'

const refresh = ['node', 'device', 'devices', 'backups', 'overview', 'dashboard', 'inventory', 'queue']
const GIVE_UP = 3 * 60_000

const nodeQuery = (id) => ({ queryKey: ['node', id], queryFn: () => api.node(id) })
// Changes whenever a backup ends, with or without a new version.
const mark = (d) => [d.backups[0]?.id, d.node.last_status, d.node.last_backup_at, d.node.next_backup_at].join('|')

/** Asks for a backup now and waits for its result. */
export function BackupNow({ nodeId, name }) {
  const { user } = useSession()
  const client = useQueryClient()
  const toast = useToast()
  const { run, busy } = useAction()
  const [before, setBefore] = useState(null) // {mark, until} while waiting
  const q = useQuery({ ...nodeQuery(nodeId), refetchInterval: before ? 2000 : false })
  const done = before && q.data && mark(q.data) !== before.mark
  const timer = useRef()
  useEffect(() => () => clearTimeout(timer.current), [])
  useEffect(() => {
    if (!done) return
    // The result came from outside React: the waiting ends with it.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setBefore(null)
    clearTimeout(timer.current)
    const failed = q.data.node.last_status === 'error'
    toast(failed ? `O backup de ${name} falhou. Veja o motivo na coleta.` : `Backup de ${name} concluído.`, { tone: failed ? 'danger' : 'ok' })
    refresh.forEach((k) => client.invalidateQueries({ queryKey: [k] }))
  }, [done, q.data, name, client, toast])
  if (!user.can_run) return null
  const start = async () => {
    // What is on the screen may be old, and an old mark would look like a finished backup.
    const now = await q.refetch()
    if (!now.data) return toast('Não foi possível iniciar o backup. Tente de novo.', { tone: 'danger' })
    if (!(await run(() => action(`/nodes/${nodeId}/trigger`), { success: (m) => m }))) return
    setBefore({ mark: mark(now.data) })
    timer.current = setTimeout(() => {
      setBefore(null)
      toast('O backup está demorando. O resultado aparece aqui quando terminar.')
    }, GIVE_UP)
  }
  return <Button look="primary" icon={Play} busy={busy || Boolean(before)} onClick={start}>{before ? 'Fazendo backup' : 'Fazer backup agora'}</Button>
}

const scheduleText = (n) =>
  n.schedule_type === 'routine' ? `Rotina ${n.routine_name || 'sem nome'}` : `A cada ${n.frequency || 24} horas${n.backup_hour ? `, às ${n.backup_hour}` : ''}`

function Silence({ node }) {
  const { run, busy } = useAction()
  const set = (hours) => run(() => action(`/nodes/${node.id}/snooze?hours=${hours}`), { refresh, success: (m) => m })
  // Read once per render on purpose: the page refreshes by itself.
  // eslint-disable-next-line react-hooks/purity
  const until = node.alert_snooze_until && new Date(node.alert_snooze_until) > Date.now() ? node.alert_snooze_until : null
  if (until) return <Button size="sm" disabled={busy} onClick={() => set(0)}>Voltar a avisar</Button>
  return (
    <div className="w-44"><Select aria-label="Silenciar os alertas" className="h-8" disabled={busy} value="" onChange={(e) => set(e.target.value)}>
      <option value="">Silenciar alertas</option>
      <option value="1">Por 1 hora</option>
      <option value="4">Por 4 horas</option>
      <option value="24">Por 24 horas</option>
    </Select></div>
  )
}

function ResetHostKeyDialog({ node, onClose }) {
  const { run, busy } = useAction()
  const confirm = async () => {
    const ok = await run(() => api.resetNodeHostKey(node.id), {
      refresh,
      success: 'Chave SSH redefinida. O próximo backup vai confiar na nova chave.',
    })
    if (ok) onClose()
  }
  return (
    <Dialog
      title="Aceitar nova chave SSH"
      onClose={busy ? () => {} : onClose}
      footer={(
        <>
          <Button onClick={onClose} disabled={busy}>Cancelar</Button>
          <Button look="danger" busy={busy} onClick={confirm}>Confirmar e aceitar nova chave</Button>
        </>
      )}
    >
      <div className="space-y-3 text-sm text-ink-2">
        <Notice tone="danger" title="Atenção: risco de segurança">
          A chave SSH de <span className="font-mono text-ink">{node.name}</span> (<span className="font-mono text-ink">{node.ip}:{node.port}</span>) mudou. Isso pode indicar um ataque ou interceptação na rede.
        </Notice>
        <p>Só continue depois de confirmar com a equipe que o equipamento foi realmente trocado, reinstalado ou teve a chave SSH recriada.</p>
        <p>Ao confirmar, a chave antiga será removida e o próximo backup vai confiar na nova chave apresentada pelo equipamento.</p>
      </div>
    </Dialog>
  )
}

/** How Mimic reads this device by SSH. */
export function CollectionSection({ device }) {
  const { user } = useSession()
  const q = useQuery(nodeQuery(device.collection.node_id))
  const [confirmHostKey, setConfirmHostKey] = useState(false)
  const c = device.collection
  return (
    <Section title="Coleta por SSH" action={<CollectionBadge status={c.status} />}>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} className="h-6" />}>
        {({ node }) => {
          const canResetHostKey = Boolean(node.host_key_changed && user.can_write)
          const facts = [
            ['Endereço', <span key="ip" className="font-mono">{node.ip}:{node.port}</span>],
            ['Credencial', node.credential_name || (node.username ? 'Usuário próprio' : 'Não informada')],
            ['Agenda', node.enabled ? scheduleText(node) : 'Pausada'],
            ['Último backup', node.last_backup_at ? `${fmtDate(node.last_backup_at)} (${fmtAgo(node.last_backup_at)})` : 'Nenhum ainda'],
            ['Próximo', node.enabled && node.next_backup_at && fmtDate(node.next_backup_at)],
            ['Grupo', node.group],
            ['Etiquetas', node.tags],
            ['Alertas', c.snoozed_until && `Silenciados até ${fmtDate(c.snoozed_until)}`],
          ].filter(([, v]) => v)
          return (
            <>
              {node.last_status === 'error' && (
                <Notice
                  tone="danger"
                  title="O último backup falhou"
                  className="mb-3"
                  action={canResetHostKey && (
                    <Button size="sm" icon={KeyRound} onClick={() => setConfirmHostKey(true)}>Aceitar nova chave SSH</Button>
                  )}
                >
                  <span className="wrap-anywhere">{node.last_error || 'O equipamento não respondeu.'}</span>
                </Notice>
              )}
              <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
                {facts.map(([k, v]) => <div key={k} className="contents"><dt className="text-ink-2">{k}</dt><dd className="wrap-anywhere">{v}</dd></div>)}
              </dl>
              {user.can_write && (
                <div className="mt-4 flex flex-wrap gap-2">
                  <a href={`/nodes/${node.id}/edit`} className={buttonClass('secondary', 'sm')}><Pencil size={15} aria-hidden />Configurar coleta</a>
                  <Silence node={node} />
                </div>
              )}
              {confirmHostKey && <ResetHostKeyDialog node={node} onClose={() => setConfirmHostKey(false)} />}
            </>
          )
        }}
      </QueryState>
    </Section>
  )
}

const CONTEXT = 3

/** Keeps the changed lines and a few around them. A gap is a number: how many equal lines were left out. */
export function changedRows(rows) {
  const keep = new Set()
  rows.forEach((r, i) => {
    if (r.sign === ' ') return
    for (let k = i - CONTEXT; k <= i + CONTEXT; k++) keep.add(k)
  })
  const out = []
  rows.forEach((r, i) => {
    if (keep.has(i)) out.push(r)
    else if (typeof out.at(-1) === 'number') out[out.length - 1]++
    else out.push(1)
  })
  return out
}

function Diff({ id }) {
  const q = useQuery({ queryKey: ['original-diff', id], queryFn: () => api.backupDiff(id) })
  return (
    <QueryState query={q} skeleton={<SkeletonRows rows={3} className="h-6" />}>
      {(d) => (
        <>
          <p className="border-b border-line px-4 py-2 text-xs text-ink-2">{d.left_version} → {d.right_version}{d.notice && ` · ${d.notice}`}</p>
          {d.unified_rows.every((r) => r.sign === ' ') ? <p className="px-4 py-3 text-sm text-ink-2">Nada mudou.</p> : (
            <div className="max-h-[60dvh] overflow-y-auto py-1.5">
              {changedRows(d.unified_rows).map((r, i) => (typeof r === 'number' ? <p key={i} className="px-4 py-1 text-xs text-ink-3">{plural(r, 'linha igual', 'linhas iguais')}</p> : <ConfigLine key={i} number={r.num} text={r.line} sign={r.sign} />))}
            </div>
          )}
        </>
      )}
    </QueryState>
  )
}

function OriginalDialog({ backup, onClose }) {
  const { user } = useSession()
  const [original, setOriginal] = useState(false)
  const q = useQuery({ queryKey: ['original', backup.id, original], queryFn: () => api.backup(backup.id, { original }), gcTime: 0, staleTime: Infinity })
  return (
    <Dialog title={`Configuração, versão ${backup.version}`} wide="full" onClose={onClose}>
      {original ? (
        <Notice tone="warn" className="mb-3">Este é o texto como veio do equipamento, com as senhas. Este acesso ficou nos registros. A IA nunca recebe este texto.</Notice>
      ) : (
        <div className="mb-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 text-sm text-ink-2">
          <p>Senhas ocultas.{!user.can_see_secrets && ' Só administradores podem mostrar.'}</p>
          {user.can_see_secrets && <Button size="sm" icon={Eye} onClick={() => setOriginal(true)}>Mostrar senhas</Button>}
        </div>
      )}
      <QueryState query={q}>
        {(d) => (
          // Scrollable region needs keyboard access.
          // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
          <pre tabIndex={0} className="max-h-[65dvh] overflow-auto rounded-control border border-line bg-code px-3 py-2.5 font-mono text-sm leading-6">{d.config || 'Sem conteúdo.'}</pre>
        )}
      </QueryState>
    </Dialog>
  )
}

/** Versions and failures of the SSH backup. */
export function CollectionHistory({ nodeId }) {
  const { user } = useSession()
  const q = useQuery(nodeQuery(nodeId))
  const { run, busy } = useAction()
  const [open, setOpen] = useState(null)
  const [viewing, setViewing] = useState(null)
  return (
    <>
    {viewing && <OriginalDialog backup={viewing} onClose={() => setViewing(null)} />}
    <QueryState query={q}>
      {({ backups }) => {
        if (!backups.length) return <EmptyState title="Nenhum backup ainda">O primeiro aparece aqui quando a coleta terminar.</EmptyState>
        const versions = backups.filter((b) => b.status === 'success')
        const oldest = versions.at(-1)?.id
        return (
          <ol className="space-y-2">
            {backups.map((b) =>
              b.status !== 'success' ? (
                <li key={b.id} className="rounded-panel border border-line px-4 py-2.5 text-sm">
                  <CollectionBadge status="falhou"><span className="text-ink-2"> · {fmtDate(b.created_at)}</span></CollectionBadge>
                  {b.error && <p className="mt-0.5 text-xs wrap-anywhere text-ink-2">{b.error}</p>}
                </li>
              ) : (
                <li key={b.id} className="overflow-hidden rounded-panel border border-line bg-surface">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-sm">
                    <span className="min-w-0 flex-1 basis-56">
                      <span className="font-medium">Versão {b.version}, {fmtDate(b.created_at)}</span>{b.id === versions[0].id && <span className="text-ink-2"> · atual</span>}
                      <span className="block text-xs text-ink-2">
                        {b.id === oldest ? 'A mais antiga desta lista' : <span className="tnum font-mono"><span className="text-ok">+{b.diff_additions}</span> <span className="text-danger">−{b.diff_deletions}</span></span>}
                        {b.exported && ' · enviada por SFTP'}
                      </span>
                    </span>
                    <Button size="sm" look="quiet" onClick={() => setViewing(b)}>Ver texto</Button>
                    {user.can_export && <Button size="sm" look="quiet" icon={Send} disabled={busy} onClick={() => run(() => action(`/backups/${b.id}/export`), { refresh: ['node'], success: (m) => m })}>Enviar por SFTP</Button>}
                    {b.id !== oldest && <Button size="sm" aria-expanded={open === b.id} onClick={() => setOpen(open === b.id ? null : b.id)}>{open === b.id ? 'Fechar' : 'O que mudou'}</Button>}
                  </div>
                  {open === b.id && <div className="border-t border-line bg-code"><Diff id={b.id} /></div>}
                </li>
              ),
            )}
          </ol>
        )
      }}
    </QueryState>
    </>
  )
}
