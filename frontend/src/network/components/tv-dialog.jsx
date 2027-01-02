import { useQuery } from '@tanstack/react-query'
import { ExternalLink, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { fmtAgo, fmtDay } from '../lib/format'
import { useSession } from '../lib/session'
import { Button, buttonClass, CommandBlock, Dialog, Field, IconButton, Input, Notice, QueryState, SkeletonRows, useAction } from './ui'

/** Creates and cancels the addresses that show one map on a TV. */
export function TVDialog({ map, onClose }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['tv-links', map.id], queryFn: () => api(`/maps/${map.id}/tv`) })
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const create = async (e) => {
    e.preventDefault()
    const r = await run(() => api(`/maps/${map.id}/tv`, { method: 'POST', body: { name } }), { refresh: ['tv-links'] })
    if (!r) return
    setUrl(`${location.origin}/tv#${r.token}`)
    setName('')
  }
  const cancel = (l) => run(() => api(`/maps/${map.id}/tv/${l.id}`, { method: 'DELETE' }), { refresh: ['tv-links'], success: `${l.name} não abre mais o mapa.` })
  return (
    <Dialog wide title={`${map.name} na TV`} onClose={onClose}>
      <div className="space-y-5 text-sm">
        <p className="text-pretty text-ink-2">O endereço abre só este mapa, sem login e sem mostrar IP nem porta. Quem tiver o endereço vê o mapa, e você pode cancelar quando quiser.</p>
        {url && (
          <Notice tone="ok" title="Abra este endereço na TV" action={<a href={url} target="_blank" rel="noreferrer" className={buttonClass('secondary', 'sm')}><ExternalLink size={16} aria-hidden />Abrir aqui</a>}>
            <p className="mb-2">Copie agora. Ele não aparece de novo.</p>
            <CommandBlock label="Endereço" text={url} />
          </Notice>
        )}
        {user.can_write && (
          <form onSubmit={create} className="flex flex-wrap items-end gap-2">
            <Field label="Nome da TV" className="min-w-0 flex-1 basis-48">{(p) => <Input {...p} maxLength={60} placeholder="Ex.: TV do NOC" value={name} onChange={(e) => setName(e.target.value)} />}</Field>
            <Button type="submit" look="primary" busy={busy} disabled={!name.trim()}>Criar endereço</Button>
          </form>
        )}
        <QueryState query={q} skeleton={<SkeletonRows rows={1} />}>
          {(d) => d.items.length > 0 && (
            <ul className="rounded-control border border-line">
              {d.items.map((l) => (
                <li key={l.id} className="flex items-center gap-3 border-b border-line py-1.5 pr-1.5 pl-3.5 last:border-0">
                  <span className="min-w-0 flex-1"><span className="block font-medium wrap-anywhere">{l.name}</span><span className="text-xs text-ink-2">Criado {fmtDay(l.created_at)} · {l.last_seen_at ? `aberto ${fmtAgo(l.last_seen_at)}` : 'nunca aberto'}</span></span>
                  {user.can_write && <IconButton icon={Trash2} label={`Cancelar ${l.name}`} disabled={busy} onClick={() => cancel(l)} />}
                </li>
              ))}
            </ul>
          )}
        </QueryState>
      </div>
    </Dialog>
  )
}
