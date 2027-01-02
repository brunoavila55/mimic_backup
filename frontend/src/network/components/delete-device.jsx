import { useState } from 'react'
import { useNavigate } from 'react-router'
import { action } from '../../api/client'
import { api } from '../lib/api'
import { Button, Dialog, useAction } from './ui'

export function DeleteDialog({ device, onClose }) {
  const { run, busy } = useAction()
  const navigate = useNavigate()
  const node = device.collection?.node_id
  const [keep, setKeep] = useState(false)
  const lists = ['devices', 'map', 'overview', 'dashboard', 'links', 'paths', 'queue', 'sites', 'findings', 'pending']
  const remove = async () => {
    // The page of what was just deleted must not be asked for again, so only the lists are refreshed.
    if (node && !(await run(() => action(`/nodes/${node}`, { method: 'DELETE' }), { refresh: keep ? [...lists, 'device'] : [], success: keep && `A coleta de ${device.name} foi apagada.` }))) return
    if (keep) return onClose()
    if (await run(() => api(`/devices/${device.id}`, { method: 'DELETE' }), { refresh: lists, success: `${device.name} foi apagado.` })) navigate('/network/equipamentos', { replace: true })
  }
  return (
    <Dialog title={`Apagar ${device.name}?`} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>{keep ? 'Apagar só a coleta' : 'Apagar equipamento'}</Button></>}>
      <p>{keep ? 'Apaga o acesso SSH e o histórico original dos backups. O equipamento continua no mapa, com o inventário, as ligações e os achados.' : `Apaga ${node ? 'o acesso SSH, ' : ''}os backups, o inventário e as ligações dele. Ele sai dos caminhos em que aparece.`} Não tem volta.</p>
      {node && (
        <label className="mt-4 flex items-start gap-2 text-sm">
          <input type="checkbox" className="mt-1 accent-(--action)" checked={keep} onChange={(e) => setKeep(e.target.checked)} />
          <span>Manter no mapa e apagar só a coleta por SSH</span>
        </label>
      )}
    </Dialog>
  )
}
