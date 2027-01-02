import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { useSession } from '../lib/session'
import { Block, Button, Notice, useAction } from './ui'

/** Lets the AI write read commands for this device. The server tests the user of the device before turning on. */
export function LiveQuery({ device }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [refused, setRefused] = useState('')
  if (!device.collection || device.reading === 'oculto') return null
  const supported = device.vendor.toLowerCase().startsWith('mikrotik')
  const on = device.live_query
  // The reason of a refusal stays on the screen, because the person has to act on it in the device.
  const set = (enabled, success) => {
    setRefused('')
    return run(async () => {
      try {
        return await api(`/devices/${device.id}/live-query`, { method: 'PUT', body: { enabled } })
      } catch (e) {
        setRefused(e.message)
        throw e
      }
    }, { refresh: ['device'], success })
  }
  return (
    <Block title="Consulta livre">
      <div className="max-w-3xl rounded-panel border border-line bg-surface p-4 text-sm">
        <p className="flex items-center gap-2 font-medium">{on && <ShieldCheck size={18} className="shrink-0 text-ok" aria-hidden />}{on ? 'Ligada' : supported ? 'Desligada' : 'Ainda não existe para esta marca'}</p>
        <p className="mt-1 text-pretty text-ink-2">
          {supported
            ? 'O Claude e o ChatGPT podem escrever comandos de consulta para este equipamento. O Mimic recusa o que altera ou reinicia e, a cada visita, confere no equipamento se o usuário só lê. Tudo fica no histórico.'
            : 'Por enquanto, a consulta livre só funciona em MikroTik.'}
        </p>
        {refused && <Notice tone="danger" className="mt-3" title="Não deu para confirmar o usuário">{refused}</Notice>}
        {supported && user.can_write && (
          <div className="mt-3 flex flex-wrap gap-2">
            {on ? (
              <>
                <Button size="sm" busy={busy} onClick={() => set(true, 'O usuário só lê. A consulta livre continua ligada.')}>Testar usuário</Button>
                <Button size="sm" look="quiet" disabled={busy} onClick={() => set(false, 'Consulta livre desligada.')}>Desligar</Button>
              </>
            ) : <Button size="sm" busy={busy} onClick={() => set(true, 'O usuário só lê. Consulta livre ligada.')}>Testar usuário e ligar</Button>}
          </div>
        )}
      </div>
    </Block>
  )
}
