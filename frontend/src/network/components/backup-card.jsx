import { Download, FileText, History } from 'lucide-react'
import { Link } from 'react-router'
import { api as mimic } from '../../api/client'
import { api } from '../lib/api'
import { fmtDate } from '../lib/format'
import { useSession } from '../lib/session'
import { Button, buttonClass, useAction } from './ui'

const PAGE = 2000

/** The masked text, for a device without SSH. */
async function maskedText(id) {
  const { line_count: total } = await api(`/backups/${id}`)
  const lines = []
  while (lines.length < total) {
    const page = await api(`/backups/${id}/text?from=${lines.length + 1}&limit=${PAGE}`)
    if (!page.lines.length) break
    lines.push(...page.lines)
  }
  return lines.join('\n')
}

/** The last version collected by SSH, with the passwords only for who may see them, or the masked file when there is none. */
export async function loadBackup({ device_id: deviceId, backup_id: backupId, name }, original) {
  const { collection } = await api(`/devices/${deviceId}`)
  const last = collection && (await mimic.node(collection.node_id)).backups.find((b) => b.status === 'success')
  if (!last) return { file: `${name}-mascarado.txt`, text: await maskedText(backupId), message: `Backup de ${name} baixado, com as senhas mascaradas.` }
  const { config } = await mimic.backup(last.id, { original })
  if (!original) return { file: `${name}-v${last.version}-mascarado.txt`, text: config, message: `Backup de ${name} de ${fmtDate(last.created_at)} baixado, com as senhas ocultas.` }
  return { file: `${name}-v${last.version}.txt`, text: config, message: `Backup de ${name} de ${fmtDate(last.created_at)} baixado. Ele tem as senhas do equipamento.` }
}

function save(file, text) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = file.replace(/[^\p{L}\p{N}._-]+/gu, '_')
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** Backup found by the chat. The file comes from Mimic, with the session of the person: the AI never has it. */
export function BackupCard({ backup }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const page = `/network/equipamentos/${backup.device_id}`
  const download = () => run(async () => {
    const { file, text, message } = await loadBackup(backup, user.can_see_secrets)
    save(file, text)
    return message
  }, { success: (m) => m })
  return (
    <div className="rounded-panel border border-line bg-surface-2 p-3">
      <p className="font-mono text-sm font-medium wrap-anywhere">{backup.name}</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <Button size="sm" look="primary" icon={Download} busy={busy} onClick={download}>Baixar backup</Button>
        <Link to={`${page}?aba=configuracao`} className={buttonClass('secondary', 'sm')}><FileText size={15} aria-hidden />Ver configuração</Link>
        <Link to={`${page}?aba=historico`} className={buttonClass('quiet', 'sm')}><History size={15} aria-hidden />Histórico</Link>
      </div>
    </div>
  )
}
