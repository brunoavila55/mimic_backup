import { CornerDownLeft } from 'lucide-react'
import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'
import { DeviceDialog } from './device-form'
import { DevicePicker, devicesQuery } from './device-picker'
import { emptyLink, linkBody, LinkFields, linkRefresh } from './link-form'
import { Button, useAction } from './ui'

/** "[device] está ligado em [device]". Enter saves and keeps the first device for the next one. */
export function QuickLink({ fixed }) {
  const { run, busy } = useAction()
  const { data } = useQuery(devicesQuery)
  const [a, setA] = useState(fixed?.id ?? null)
  const [b, setB] = useState(null)
  const [form, setForm] = useState(emptyLink)
  const [details, setDetails] = useState(false)
  const [creating, setCreating] = useState(null)
  const second = useRef(null)
  const find = (id) => data?.items.find((d) => d.id === id)

  const save = async () => {
    if (!a || !b || busy) return
    const names = `${find(a)?.name} e ${find(b)?.name}`
    const r = await run(() => api('/links', { method: 'POST', body: { device_a_id: a, device_b_id: b, ...linkBody(form) } }), { refresh: linkRefresh, success: `Ligação salva: ${names}.` })
    if (r) {
      setB(null)
      setForm(emptyLink)
    }
    second.current?.focus()
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save()
      }}
    >
      <div className="flex flex-wrap items-center gap-2">
        {fixed ? (
          <span className="font-mono text-sm font-medium">{fixed.name}</span>
        ) : (
          <DevicePicker aria-label="Primeiro equipamento" className="min-w-0 flex-1 basis-48" value={a} exclude={b} onChange={(id) => { setA(id); if (id) second.current?.focus() }} onCreate={(name) => setCreating({ name, end: 'a' })} onSubmit={() => second.current?.focus()} />
        )}
        <span className="text-sm">está ligado em</span>
        <DevicePicker aria-label="Segundo equipamento" inputRef={second} className="min-w-0 flex-1 basis-48" value={b} exclude={a} onChange={setB} onCreate={(name) => setCreating({ name, end: 'b' })} onSubmit={save} />
        <Button type="submit" look="primary" busy={busy} disabled={!a || !b}>Salvar <CornerDownLeft size={14} aria-hidden /></Button>
      </div>
      <button type="button" aria-expanded={details} onClick={() => setDetails(!details)} className="mt-2 rounded-control text-sm font-medium text-action underline-offset-4 hover:underline">
        {details ? 'Esconder detalhes' : 'Informar interfaces e capacidade'}
      </button>
      {details && <div className="mt-3"><LinkFields a={find(a)} b={find(b)} form={form} onChange={setForm} /></div>}
      {creating && (
        <DeviceDialog
          name={creating.name}
          onClose={() => setCreating(null)}
          onSaved={(d) => {
            if (creating.end === 'a') setA(d.id)
            else setB(d.id)
            setTimeout(() => second.current?.focus())
          }}
        />
      )}
    </form>
  )
}
