import { useQuery } from '@tanstack/react-query'
import { Download, Eye, EyeOff, Send } from 'lucide-react'
import { useState } from 'react'
import { action, api, apiFetch } from '../../api/client'
import { downloadBackup } from '../lib/files'
import { fmtDay, plural } from '../lib/format'
import { useFilters } from '../lib/hooks'
import { useSession } from '../lib/session'
import { nodeQuery } from './collection'
import { ConfigLine } from './config-viewer'
import { Block, Button, checkboxClass, CollectionBadge, CopyButton, cx, Delta, Dialog, EmptyState, IconButton, Notice, QueryState, SkeletonRows, useAction } from './ui'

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

const SHOWN = 20
const quiet = { look: 'quiet', size: 'sm' }

/** The passwords of a version. The server asks for the permission and records each time. */
function OriginalDialog({ backup, onClose }) {
  const { user } = useSession()
  const [original, setOriginal] = useState(false)
  const q = useQuery({ queryKey: ['original', backup.id, original], queryFn: () => api.backup(backup.id, { original }), gcTime: 0, staleTime: Infinity })
  return (
    <Dialog title={`Arquivo inteiro, versão ${backup.version}`} wide="full" onClose={onClose}>
      {original ? <Notice tone="warn" className="mb-3">Este é o texto como veio do equipamento, com as senhas. Este acesso ficou nos registros. A IA nunca recebe este texto.</Notice> : (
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

function Comparison({ older, newer }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [original, setOriginal] = useState(false)
  const [viewing, setViewing] = useState(false)
  const q = useQuery({
    queryKey: ['original-diff', older?.id ?? 0, newer.id, original],
    queryFn: () => apiFetch(`/backups/diff/compare?left_id=${older.id}&right_id=${newer.id}${original ? '&original=1' : ''}`),
    enabled: Boolean(older), staleTime: Infinity, gcTime: original ? 0 : undefined,
  })
  const d = older && q.data
  const same = d && d.unified_rows.every((r) => r.sign === ' ')
  const text = d ? d.unified_rows.filter((r) => r.sign !== ' ').map((r) => `${r.sign} ${r.line}`).join('\n') : ''
  return (
    <Block className="flex-[3_1_32rem]" title={older ? `O que mudou da versão ${older.version} para a ${newer.version}` : `Versão ${newer.version}`} action={d && !same && <Delta add={d.additions} del={d.deletions} />}>
      <div className="overflow-hidden rounded-panel border border-line bg-code">
        <div className="flex flex-wrap items-center gap-x-1 gap-y-1 border-b border-line bg-surface py-1.5 pr-2 pl-4 text-sm">
          <span className={cx('flex-[1_1_8rem]', original ? 'font-medium text-warn' : 'text-ink-2')}>{original ? 'Senhas visíveis' : 'Senhas ocultas'}</span>
          {older && user.can_see_secrets && <Button {...quiet} icon={original ? EyeOff : Eye} onClick={() => setOriginal(!original)}>{original ? 'Ocultar senhas' : 'Mostrar senhas'}</Button>}
          {text && <CopyButton {...quiet} text={text} />}
          <Button {...quiet} onClick={() => setViewing(true)}>Ver arquivo inteiro</Button>
          {user.can_export && <Button {...quiet} icon={Send} disabled={busy} onClick={() => run(() => action(`/backups/${newer.id}/export`), { refresh: ['node'], success: (m) => m })}>Enviar por SFTP</Button>}
        </div>
        {!older ? <p className="px-4 py-4 text-sm text-ink-2">Marque outra versão para comparar com esta.</p> : (
          <QueryState query={q} skeleton={<SkeletonRows rows={5} className="h-6" />}>
            {() => same ? <p className="px-4 py-4 text-sm text-ink-2">{original ? 'Nada mudou.' : 'Nada mudou fora das senhas.'}</p> : (
              <div className="max-h-[70dvh] overflow-y-auto py-2">
                {changedRows(d.unified_rows).map((r, i) => (typeof r === 'number' ? <p key={i} className="px-4 py-1 pl-[4.5rem] text-xs text-ink-3">{plural(r, 'linha igual', 'linhas iguais')}</p> : <ConfigLine key={i} number={r.num} text={r.line} sign={r.sign} />))}
              </div>
            )}
          </QueryState>
        )}
      </div>
      {user.can_see_secrets && <p className="mt-2 text-sm text-ink-3">Só administradores podem mostrar as senhas, e cada vez fica nos registros.</p>}
      {viewing && <OriginalDialog backup={newer} onClose={() => setViewing(false)} />}
    </Block>
  )
}

/** Versions and failures of the SSH backup, with two of them side by side. */
export function Versions({ nodeId, name }) {
  const q = useQuery(nodeQuery(nodeId))
  return <QueryState query={q}>{({ backups }) => (backups.some((b) => b.status === 'success') ? <Loaded backups={backups} name={name} /> : backups.length ? <Failures items={backups} /> : <EmptyState title="Nenhum backup ainda">O primeiro aparece aqui quando a coleta terminar.</EmptyState>)}</QueryState>
}

function Failure({ b }) {
  return <li className="border-b border-line px-4 py-3 text-sm last:border-0"><CollectionBadge status="falhou" /><span className="block text-xs wrap-anywhere text-ink-3">{fmtDay(b.created_at)}{b.error && ` · ${b.error}`}</span></li>
}

const Failures = ({ items }) => <ul className="max-w-3xl overflow-hidden rounded-panel border border-line">{items.map((b) => <Failure key={b.id} b={b} />)}</ul>

function Loaded({ backups, name }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const filters = useFilters()
  const versions = backups.filter((b) => b.status === 'success')
  const [all, setAll] = useState(false)
  // A link may open one version. Without a choice, the page shows what the last backup changed.
  const linked = versions.findIndex((b) => b.id === Number(filters.get('versao')))
  const start = Math.max(0, linked)
  const [picked, setPicked] = useState(null)
  const ids = picked ?? versions.slice(start, start + 2).map((b) => b.id)
  const chosen = versions.filter((b) => ids.includes(b.id)) // newest first
  const toggle = (id) => setPicked(ids.includes(id) ? ids.filter((x) => x !== id) : [...ids.slice(-1), id])
  const list = all ? backups : backups.slice(0, Math.max(SHOWN, start + 2))
  return (
    <div className="flex flex-wrap items-start gap-6">
      <Block title="Versões" className="flex-[1_1_19rem]">
        <p className="mb-2 text-sm text-ink-2">{versions.length > 1 ? 'Marque duas para comparar.' : 'A próxima versão aparece quando algo mudar.'}</p>
        <ul className="max-h-[75dvh] overflow-y-auto rounded-panel border border-line">
          {list.map((b) => b.status !== 'success' ? <Failure key={b.id} b={b} /> : (
            <li key={b.id} className={cx('flex items-center gap-3 border-b border-line py-2 pr-1 pl-4 text-sm last:border-0', ids.includes(b.id) && 'bg-selected')}>
              <label className="flex min-h-11 min-w-0 flex-1 cursor-pointer items-center gap-3">
                <input type="checkbox" className={checkboxClass} checked={ids.includes(b.id)} onChange={() => toggle(b.id)} aria-label={`Comparar a versão ${b.version}`} />
                <span className="min-w-0 flex-1"><span className={cx('block', ids.includes(b.id) && 'font-semibold')}>Versão {b.version}</span><span className="block text-xs text-ink-2">{fmtDay(b.created_at)}{b.id === versions[0].id && ' · atual'}{b.exported && ' · enviada'}</span></span>
              </label>
              {b.id !== versions.at(-1).id && <Delta add={b.diff_additions} del={b.diff_deletions} />}
              <IconButton icon={Download} label={`Baixar a versão ${b.version}`} disabled={busy} onClick={() => run(() => downloadBackup(`${name}-v${b.version}`, b.id, user), { success: (m) => m })} />
            </li>
          ))}
        </ul>
        {list.length < backups.length && <Button look="quiet" className="mt-2" onClick={() => setAll(true)}>Ver mais {backups.length - list.length}</Button>}
      </Block>
      {chosen.length ? <Comparison key={ids.join()} newer={chosen[0]} older={chosen[1]} /> : <p className="flex-[3_1_32rem] pt-10 text-sm text-ink-2">Marque uma ou duas versões para ver.</p>}
    </div>
  )
}
