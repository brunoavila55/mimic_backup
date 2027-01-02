import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { useSession } from '../lib/session'
import { Button, Dialog, Field, Input, Notice, Select, useAction } from './ui'

export const accessesQuery = { queryKey: ['snmp'], queryFn: () => api('/snmp') }
export const snmpRefresh = ['snmp', 'metrics', 'drawn-map']
export const canManageAccess = (user) => user.permissions?.includes('manage_operations')

const AUTH = { sha256: 'SHA-256', sha512: 'SHA-512', sha: 'SHA-1', md5: 'MD5' }
const PRIVACY = { aes: 'AES-128', aes256: 'AES-256', des: 'DES', '': 'Sem criptografia' }

/** Creates or edits how Mimic enters the devices by SNMP. onSaved receives the id. */
export function AccessDialog({ access, onClose, onSaved }) {
  const { run, busy } = useAction()
  const [f, setF] = useState({ name: access?.name ?? '', v3: access?.v3 ?? false, community: '', username: access?.username ?? '', auth: access?.auth || 'sha256', auth_secret: '', privacy: access?.v3 ? access.privacy : 'aes', privacy_secret: '' })
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value })
  const keep = (was) => (access && was ? 'Vazio mantém a atual.' : undefined)
  const save = async (e) => {
    e.preventDefault()
    const r = await run(() => api(access ? `/snmp/${access.id}` : '/snmp', { method: access ? 'PUT' : 'POST', body: f }), { refresh: snmpRefresh, success: 'Acesso SNMP salvo.' })
    if (r) { onSaved?.(r.id); onClose() }
  }
  const secret = { type: 'password', autoComplete: 'new-password', className: 'font-mono' }
  return (
    <Dialog title={access ? 'Editar acesso SNMP' : 'Novo acesso SNMP'} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="acesso-snmp" busy={busy}>Salvar</Button></>}>
      <form id="acesso-snmp" onSubmit={save} className="space-y-4">
        <Field label="Nome" hint="Para reconhecer na lista, como Rede toda.">{(p) => <Input {...p} required maxLength={60} value={f.name} onChange={set('name')} />}</Field>
        <Field label="Versão" hint={f.v3 ? undefined : 'Os rádios antigos só falam a versão 1. O Mimic descobre qual usar.'}>
          {(p) => <Select {...p} value={f.v3 ? '3' : '2'} onChange={(e) => setF({ ...f, v3: e.target.value === '3' })}><option value="2">1 e 2c, com comunidade</option><option value="3">3, com usuário e senha</option></Select>}
        </Field>
        {f.v3 ? (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Usuário" className="sm:col-span-2">{(p) => <Input {...p} required maxLength={32} autoComplete="off" className="font-mono" value={f.username} onChange={set('username')} />}</Field>
            <Field label="Autenticação">{(p) => <Select {...p} value={f.auth} onChange={set('auth')}>{Object.entries(AUTH).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>}</Field>
            <Field label="Senha de autenticação" hint={keep(access?.v3)}>{(p) => <Input {...p} {...secret} required={!access?.v3} minLength={8} value={f.auth_secret} onChange={set('auth_secret')} />}</Field>
            <Field label="Criptografia">{(p) => <Select {...p} value={f.privacy} onChange={set('privacy')}>{Object.entries(PRIVACY).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</Select>}</Field>
            {f.privacy && <Field label="Senha da criptografia" hint={keep(access?.privacy)}>{(p) => <Input {...p} {...secret} required={!access?.privacy} minLength={8} value={f.privacy_secret} onChange={set('privacy_secret')} />}</Field>}
          </div>
        ) : (
          <Field label="Comunidade" hint={keep(access && !access.v3)}>{(p) => <Input {...p} {...secret} required={!access || access.v3} value={f.community} onChange={set('community')} />}</Field>
        )}
        <p className="text-sm text-ink-2">Use um acesso que só lê. O Mimic nunca escreve por SNMP.</p>
      </form>
    </Dialog>
  )
}

/** Turns on the reading of a device, or changes how it is done. */
export function SnmpForm({ id, metrics, onDone }) {
  const { user } = useSession()
  const q = useQuery(accessesQuery)
  const { run, busy } = useAction()
  const [f, setF] = useState({ access: metrics.access_id ?? '', address: metrics.address, port: metrics.port })
  const [creating, setCreating] = useState(false)
  const list = q.data?.items ?? []
  const chosen = f.access || (list.length === 1 ? list[0].id : '')
  const save = async (e) => {
    e.preventDefault()
    const body = { access_id: Number(chosen), address: f.address, port: Number(f.port) }
    if (await run(() => api(`/devices/${id}/metrics`, { method: 'PUT', body }), { refresh: snmpRefresh, success: 'SNMP ligado. A primeira leitura leva alguns segundos.' })) onDone?.()
  }
  return (
    <>
      <form onSubmit={save} className="max-w-xl space-y-4">
        {q.data && !list.length && <Notice title="Falta um acesso SNMP">{canManageAccess(user) ? 'Crie um acesso com a comunidade da sua rede. Ele serve para todos os equipamentos que usam a mesma.' : 'Peça a quem administra o Mimic para criar um acesso em Configurações, Monitoramento.'}</Notice>}
        <div className="flex flex-wrap items-end gap-2">
          {list.length > 0 && <Field label="Acesso" className="min-w-48 flex-1">{(p) => <Select {...p} required value={chosen} onChange={(e) => setF({ ...f, access: e.target.value })}><option value="" disabled>Escolha</option>{list.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>}</Field>}
          {canManageAccess(user) && <Button onClick={() => setCreating(true)}>Novo acesso</Button>}
        </div>
        <div className="grid gap-4 sm:grid-cols-[1fr_8rem]">
          <Field label="IP" hint={metrics.own_address ? `Vazio usa o IP de acesso, ${metrics.own_address}.` : undefined}>{(p) => <Input {...p} className="font-mono" autoComplete="off" required={!metrics.own_address} placeholder="192.0.2.10" value={f.address} onChange={(e) => setF({ ...f, address: e.target.value })} />}</Field>
          <Field label="Porta UDP">{(p) => <Input {...p} className="font-mono" inputMode="numeric" value={f.port} onChange={(e) => setF({ ...f, port: e.target.value.replace(/\D/g, '') })} />}</Field>
        </div>
        <div className="flex gap-2"><Button look="primary" type="submit" busy={busy} disabled={!chosen}>{metrics.access_id ? 'Salvar' : 'Ligar'}</Button>{metrics.access_id && <Button onClick={onDone}>Cancelar</Button>}</div>
      </form>
      {creating && <AccessDialog onClose={() => setCreating(false)} onSaved={(access) => setF({ ...f, access })} />}
    </>
  )
}
