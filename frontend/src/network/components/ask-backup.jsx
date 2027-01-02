import { Download, Search } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { api as mimic } from '../../api/client'
import { api } from '../lib/api'
import { fmtDate } from '../lib/format'
import { useSession } from '../lib/session'
import { Button, Input, Section, useAction } from './ui'

function save(name, text) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `${name.replace(/[^\p{L}\p{N}._-]+/gu, '_')}.txt`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** Finds a backup from how a person would ask for it: "quero o backup do faxinal 1". */
export function AskBackup() {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [text, setText] = useState('')
  const [answer, setAnswer] = useState(null)
  const ask = async (e) => {
    e.preventDefault()
    const r = await run(() => api('/ask', { method: 'POST', body: { text } }))
    if (r) setAnswer(r)
  }
  const download = (d) => run(async () => {
    const { config } = await mimic.backup(d.original_id, { original: user.can_see_secrets })
    save(user.can_see_secrets ? d.name : `${d.name}-mascarado`, config)
    return user.can_see_secrets ? `Backup de ${d.name} baixado, com as senhas do equipamento.` : `Backup de ${d.name} baixado, com as senhas ocultas.`
  }, { success: (m) => m })
  return (
    <Section title="Pedir um backup">
      <form onSubmit={ask} className="flex gap-2">
        <Input aria-label="Qual backup você quer?" placeholder="Quero o backup do faxinal 1" enterKeyHint="search" maxLength={300} value={text} onChange={(e) => setText(e.target.value)} />
        <Button type="submit" icon={Search} busy={busy} disabled={!text.trim()}>Procurar</Button>
      </form>
      {answer && (
        <div role="status" className="mt-3 text-sm">
          {answer.warning && <p className="mb-2 text-ink-2">{answer.warning}</p>}
          {answer.devices.length === 0 && <p>Não achei esse equipamento. Tente com outra parte do nome.</p>}
          {answer.devices.length > 1 && <p className="mb-1">Qual destes?</p>}
          <ul>
            {answer.devices.map((d) => (
              <li key={d.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-line py-2 last:border-0">
                <span className="min-w-0 flex-1 basis-40">
                  <Link to={`/network/equipamentos/${d.id}`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{d.name}</Link>
                  <span className="block text-xs text-ink-2">{d.original_id ? `Coletado em ${fmtDate(d.collected_at)}` : 'Ainda sem backup por SSH'}</span>
                </span>
                {d.original_id && <Button size="sm" icon={Download} disabled={busy} onClick={() => download(d)}>Baixar</Button>}
              </li>
            ))}
          </ul>
        </div>
      )}
    </Section>
  )
}
