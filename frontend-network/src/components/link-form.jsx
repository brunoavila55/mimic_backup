import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { LINK_KINDS, linkKindLabel, LINK_ROLES, linkRoleLabel } from '../lib/labels'
import { Combobox } from './combobox'
import { Button, Dialog, Field, Input, Select, useAction } from './ui'

export const linkRefresh = ['links', 'map', 'devices', 'device', 'overview']

function InterfaceField({ device, value, onChange }) {
  const q = useQuery({ queryKey: ['interfaces', device?.id], queryFn: () => api(`/devices/${device.id}/interfaces`), enabled: Boolean(device) })
  return (
    <Field label={device ? `Interface em ${device.name}` : 'Interface'} optional>
      {(p) => <Combobox {...p} free mono value={value} onChange={onChange} placeholder="Ex.: sfp-sfpplus1" options={(q.data?.items ?? []).map((i) => ({ value: i, label: i }))} />}
    </Field>
  )
}

/** Optional details of a link: interfaces, kind, role, capacity and note. */
export function LinkFields({ a, b, form, onChange }) {
  const set = (k) => (v) => onChange({ ...form, [k]: v?.target ? v.target.value : v })
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <InterfaceField device={a} value={form.interface_a} onChange={set('interface_a')} />
      <InterfaceField device={b} value={form.interface_b} onChange={set('interface_b')} />
      <Field label="Tipo" optional>
        {(p) => <Select {...p} value={form.kind} onChange={set('kind')}>{LINK_KINDS.map((k) => <option key={k} value={k}>{linkKindLabel[k]}</option>)}</Select>}
      </Field>
      <Field label="Papel" optional>
        {(p) => <Select {...p} value={form.role} onChange={set('role')}>{LINK_ROLES.map((k) => <option key={k} value={k}>{linkRoleLabel[k]}</option>)}</Select>}
      </Field>
      <Field label="Capacidade em Mb/s" optional>
        {(p) => <Input {...p} type="number" min="1" inputMode="numeric" placeholder="Ex.: 10000" value={form.capacity} onChange={set('capacity')} />}
      </Field>
      <Field label="Observação" optional>{(p) => <Input {...p} maxLength={300} value={form.note} onChange={set('note')} />}</Field>
    </div>
  )
}

export const emptyLink = { interface_a: '', interface_b: '', kind: 'outro', role: 'principal', capacity: '', note: '' }
export const linkBody = ({ capacity, ...f }) => ({ ...f, interface_a: f.interface_a.trim(), interface_b: f.interface_b.trim(), capacity_mbps: capacity ? Number(capacity) : null })

export function LinkDialog({ link, onClose }) {
  const { run, busy } = useAction()
  const [form, setForm] = useState({ interface_a: link.interface_a, interface_b: link.interface_b, kind: link.kind, role: link.role, capacity: link.capacity_mbps ?? '', note: link.note })
  const [deleting, setDeleting] = useState(false)
  const save = async (e) => {
    e.preventDefault()
    if (await run(() => api(`/links/${link.id}`, { method: 'PATCH', body: linkBody(form) }), { refresh: linkRefresh, success: 'Ligação atualizada.' })) onClose()
  }
  const remove = async () => {
    if (await run(() => api(`/links/${link.id}`, { method: 'DELETE' }), { refresh: linkRefresh, success: 'Ligação apagada.' })) onClose()
  }
  return (
    <Dialog
      wide
      title={`${link.device_a.name} e ${link.device_b.name}`}
      onClose={onClose}
      footer={
        deleting ? (
          <>
            <span className="mr-auto self-center text-sm">Apagar esta ligação de vez?</span>
            <Button onClick={() => setDeleting(false)}>Não</Button>
            <Button look="danger" busy={busy} onClick={remove}>Apagar</Button>
          </>
        ) : (
          <>
            <Button look="quiet" className="mr-auto text-danger" onClick={() => setDeleting(true)}>Apagar</Button>
            <Button onClick={onClose}>Cancelar</Button>
            <Button look="primary" type="submit" form="ligacao" busy={busy}>Salvar</Button>
          </>
        )
      }
    >
      <form id="ligacao" onSubmit={save}><LinkFields a={link.device_a} b={link.device_b} form={form} onChange={setForm} /></form>
    </Dialog>
  )
}
