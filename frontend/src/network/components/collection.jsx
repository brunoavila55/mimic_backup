import { useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Pencil, Play } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { action, api } from '../../api/client'
import { fmtAgo, fmtDate, fmtSchedule } from '../lib/format'
import { useSession } from '../lib/session'
import { Button, buttonClass, CollectionBadge, Dialog, Notice, QueryState, Section, Select, SkeletonRows, useAction, useToast } from './ui'

const refresh = ['node', 'device', 'devices', 'backups', 'overview', 'dashboard', 'inventory', 'queue']
const GIVE_UP = 3 * 60_000

export const nodeQuery = (id) => ({ queryKey: ['node', id], queryFn: () => api.node(id) })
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
  return <Button icon={Play} busy={busy || Boolean(before)} onClick={start}>{before ? 'Fazendo backup' : 'Fazer backup agora'}</Button>
}

const scheduleText = (n) => (n.schedule_type === 'routine' ? `Rotina ${n.routine_name || 'não escolhida'}` : fmtSchedule(n))

function Silence({ node }) {
  const { run, busy } = useAction()
  const set = (hours) => run(() => action(`/nodes/${node.id}/snooze?hours=${hours}`), { refresh, success: (m) => m })
  // Read once per render on purpose: the page refreshes by itself.
  // eslint-disable-next-line react-hooks/purity
  const until = node.alert_snooze_until && new Date(node.alert_snooze_until) > Date.now() ? node.alert_snooze_until : null
  if (until) return <Button size="sm" disabled={busy} onClick={() => set(0)}>Voltar a avisar</Button>
  return (
    <div className="w-44"><Select aria-label="Silenciar os alertas" className="h-9!" disabled={busy} value="" onChange={(e) => set(e.target.value)}>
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
            ['Grupo', node.group !== 'General' && node.group],
            ['Etiquetas', node.tags],
            ['Alertas', c.snoozed_until && `Silenciados até ${fmtDate(c.snoozed_until)}`],
          ].filter(([, v]) => v)
          return (
            <>
              {canResetHostKey && (
                <Notice tone="danger" title="A chave SSH mudou" className="mb-3" action={<Button size="sm" icon={KeyRound} onClick={() => setConfirmHostKey(true)}>Aceitar nova chave SSH</Button>}>
                  Confirme se o equipamento foi trocado, reinstalado ou teve a chave recriada.
                </Notice>
              )}
              <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
                {facts.map(([k, v]) => <div key={k} className="contents"><dt className="text-ink-2">{k}</dt><dd className="wrap-anywhere">{v}</dd></div>)}
              </dl>
              {user.can_write && (
                <div className="mt-4 flex flex-wrap gap-2">
                  <Link to={`/network/equipamentos/${device.id}/editar`} className={buttonClass('secondary', 'sm')}><Pencil size={15} aria-hidden />Editar</Link>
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
