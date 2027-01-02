import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { useSession } from '../lib/session'
import { stateText } from './topology-view'
import { Button, cx, Field, Input, Notice, useAction } from './ui'

const pingRefresh = ['ping', 'drawn-map']

export function Switch({ label, hint, on, disabled, onChange }) {
  return (
    <button type="button" role="switch" aria-checked={on} disabled={disabled} onClick={() => onChange(!on)} className="flex min-h-12 w-full items-center gap-3 rounded-control py-1.5 text-left text-sm disabled:cursor-not-allowed">
      <span className="min-w-0 flex-1"><span className="block font-medium">{label}</span>{hint && <span className="block text-ink-2">{hint}</span>}</span>
      <span aria-hidden className={cx('relative h-6 w-11 shrink-0 rounded-full border', on ? 'border-action bg-action' : 'border-line-strong bg-surface-3')}>
        <span className={cx('absolute top-[3px] size-4 rounded-full', on ? 'left-[23px] bg-on-action' : 'left-[3px] bg-ink-2')} />
      </span>
    </button>
  )
}

/** Turns on the ping of a device and tells how it is. */
export function PingControl({ id }) {
  const { user } = useSession()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['ping', id], queryFn: ({ signal }) => api(`/devices/${id}/ping`, { signal }), refetchInterval: 10_000 })
  const [address, setAddress] = useState(null) // while editing
  const p = q.data
  if (!p) return <p className="text-sm text-ink-3">{q.isError ? 'Não foi possível ler o ping.' : 'Lendo o ping'}</p>
  const inUse = p.custom_address || p.node_address
  const hint = !p.enabled ? 'Desligado. Sem ping, não dá para saber se caiu.' : { no_ar: `Responde em ${stateText(p)}`, caiu: stateText(p), aguardando: 'Esperando a primeira resposta' }[p.state]
  const save = async (body, success) => {
    const ok = await run(() => api(`/devices/${id}/ping`, { method: 'PUT', body }), { refresh: pingRefresh, success })
    if (ok) setAddress(null)
  }
  const toggle = (enabled) => (enabled && !inUse ? setAddress('') : save({ enabled }, enabled ? 'Ping ligado.' : 'Ping desligado.'))
  return (
    <div>
      <Switch label="Pingar sempre" hint={hint} on={p.enabled} disabled={busy || !user.can_write} onChange={toggle} />
      {p.enabled && p.problem && <Notice tone="warn" className="mt-2" title="O Mimic não está conseguindo pingar">O servidor não deixa. A correção está na parte “Ping” do README.</Notice>}
      {address === null ? (
        <p className="text-sm text-ink-2">
          {inUse ? <span className="font-mono">{inUse}</span> : 'Sem IP para o ping'}
          {user.can_write && <Button size="sm" look="quiet" className="ml-1" onClick={() => setAddress(p.custom_address)}>{inUse ? 'Trocar IP' : 'Informar IP'}</Button>}
        </p>
      ) : (
        <form className="mt-1 space-y-2" onSubmit={(e) => { e.preventDefault(); save({ enabled: p.enabled || !inUse, address }, 'IP do ping salvo.') }}>
          <Field label="IP do ping" hint={p.node_address ? `Vazio usa o IP de acesso, ${p.node_address}.` : undefined}>
            {(f) => <Input {...f} className="font-mono" autoComplete="off" placeholder="192.0.2.10" value={address} onChange={(e) => setAddress(e.target.value)} />}
          </Field>
          <div className="flex gap-2"><Button size="sm" look="primary" type="submit" busy={busy}>Salvar</Button><Button size="sm" onClick={() => setAddress(null)}>Cancelar</Button></div>
        </form>
      )}
    </div>
  )
}
