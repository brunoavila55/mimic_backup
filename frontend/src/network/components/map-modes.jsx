import { List, Network, Waypoints } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Segmented } from './ui'

const modes = [{ value: '', label: 'Desenho', icon: Waypoints }, { value: 'automatico', label: 'Automático', icon: Network }, { value: 'lista', label: 'Lista', icon: List }]

/** The three ways to see the network: drawn by people, placed by Mimic, and the list of links. */
export function MapModes({ value }) {
  const go = useNavigate()
  return <Segmented label="Modo" value={value} onChange={(v) => go('/network/mapa' + (v && `?modo=${v}`))} options={modes} />
}
