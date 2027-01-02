import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { plural } from '../lib/format'
import { ROLES, roleLabel, VENDORS, vendorLabel } from '../lib/labels'
import { Combobox } from './combobox'
import { Button, Dialog, Field, Input, Select, useAction } from './ui'

/** List of sites that also creates the one that was typed. */
export function SitePicker({ value, onChange, ...rest }) {
  const { run } = useAction()
  const sites = useQuery({ queryKey: ['sites'], queryFn: () => api('/sites') })
  const create = async (name) => {
    const s = await run(() => api('/sites', { method: 'POST', body: { name } }), { refresh: ['sites'] })
    if (s) onChange(s.id)
  }
  return <Combobox {...rest} placeholder="Cidade ou POP" value={value} onChange={onChange} onCreate={create} options={(sites.data?.items ?? []).map((s) => ({ value: s.id, label: s.name }))} />
}

/** Puts several devices in the same site. */
export function SiteDialog({ ids, onClose, onSaved }) {
  const { run, busy } = useAction()
  const [site, setSite] = useState(null)
  const submit = async (e) => {
    e.preventDefault()
    const ok = await run(() => api('/devices/site', { method: 'POST', body: { device_ids: ids, site_id: site } }), {
      refresh: ['devices', 'device', 'map', 'overview', 'sites'],
      success: `Local definido em ${plural(ids.length, 'equipamento', 'equipamentos')}.`,
    })
    if (!ok) return
    onSaved()
    onClose()
  }
  return (
    <Dialog title={`Local de ${plural(ids.length, 'equipamento', 'equipamentos')}`} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="local" busy={busy} disabled={!site}>Salvar</Button></>}>
      <form id="local" onSubmit={submit} className="min-h-72">
        <Field label="Local" hint="Digite a cidade ou o POP. Se ainda não existir, escolha Criar.">{(p) => <SitePicker {...p} value={site} onChange={setSite} />}</Field>
      </form>
    </Dialog>
  )
}

/** Creates a device without backup, or edits an existing one. */
export function DeviceDialog({ device, name: initialName = '', onClose, onSaved }) {
  const { run, busy } = useAction()
  const [form, setForm] = useState({
    name: device?.name ?? initialName,
    role: device?.role ?? 'outro',
    site_id: device?.site_id ?? null,
    vendor: device?.vendor ?? '',
    model: device?.model ?? '',
    ai_visible: Boolean(device) && device.reading !== 'oculto',
  })
  const set = (k) => (e) => setForm({ ...form, [k]: e.target.value })
  const submit = async (e) => {
    e.preventDefault()
    const r = await run(() => api(device ? `/devices/${device.id}` : '/devices', { method: device ? 'PATCH' : 'POST', body: { ...form, name: form.name.trim() } }), {
      refresh: ['devices', 'device', 'map', 'overview', 'sites', 'backups', 'pending', 'queue'],
      success: device ? 'Equipamento atualizado.' : 'Equipamento criado.',
    })
    if (r) {
      onSaved?.(r)
      onClose()
    }
  }
  return (
    <Dialog
      title={device ? 'Editar equipamento' : 'Novo equipamento'}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancelar</Button>
          <Button look="primary" type="submit" form="equipamento" busy={busy}>Salvar</Button>
        </>
      }
    >
      <form id="equipamento" onSubmit={submit} className="space-y-4">
        {!device && <p className="text-sm text-ink-2">Use para o que não tem backup: switch simples, rádio ou operadora. Os outros são criados quando você envia o .txt.</p>}
        <Field label="Nome">{(p) => <Input {...p} value={form.name} onChange={set('name')} maxLength={120} required />}</Field>
        <Field label="Função">
          {(p) => (
            <Select {...p} value={form.role} onChange={set('role')}>
              {ROLES.map((r) => <option key={r} value={r}>{roleLabel[r]}</option>)}
            </Select>
          )}
        </Field>
        <Field label="Local" optional>
          {(p) => <SitePicker {...p} value={form.site_id} onChange={(v) => setForm((f) => ({ ...f, site_id: v }))} />}
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Marca" optional>
            {(p) => (
              <Select {...p} value={form.vendor} onChange={set('vendor')}>
                <option value="">Não informada</option>
                {[...new Set([...VENDORS, form.vendor].filter(Boolean))].map((v) => <option key={v} value={v}>{vendorLabel(v)}</option>)}
              </Select>
            )}
          </Field>
          <Field label="Modelo" optional>{(p) => <Input {...p} value={form.model} onChange={set('model')} maxLength={120} />}</Field>
        </div>
        <div className="text-sm">
          <label className="flex items-center gap-2 font-medium">
            <input type="checkbox" className="accent-(--action)" checked={form.ai_visible} aria-describedby="mostrar-ia" onChange={(e) => setForm({ ...form, ai_visible: e.target.checked })} />
            Mostrar para a IA
          </label>
          <p id="mostrar-ia" className="mt-1 text-ink-2">Marque só o que faz parte da infra. Sem marcar, o backup funciona igual, mas nenhuma IA vê o equipamento.{device?.reading === 'oculto' && form.ai_visible && ' Ao salvar, os arquivos ainda esperam você conferir as senhas.'}</p>
        </div>
      </form>
    </Dialog>
  )
}
