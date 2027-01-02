import { api } from '../../api/client'

/** Saves a text as a file in the computer of the person. */
export function saveText(name, text) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${name.replace(/[^\p{L}\p{N}._-]+/gu, '_')}.txt`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** Who may see the passwords gets the real file, and the server records it. The others get it masked. */
export async function downloadBackup(name, id, user) {
  const { config } = await api.backup(id, { original: user.can_see_secrets })
  saveText(user.can_see_secrets ? name : `${name}-sem-senhas`, config)
  return user.can_see_secrets ? 'Arquivo baixado com as senhas. Guarde em lugar seguro.' : 'Arquivo baixado, sem as senhas.'
}

export async function downloadLatest(name, nodeId, user) {
  const { backups } = await api.node(nodeId)
  const last = backups.find((b) => b.status === 'success')
  if (!last) throw new Error(`${name} ainda não tem backup.`)
  return downloadBackup(name, last.id, user)
}
