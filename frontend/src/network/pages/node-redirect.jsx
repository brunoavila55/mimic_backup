import { useQuery } from '@tanstack/react-query'
import { Server } from 'lucide-react'
import { Link, Navigate, useLocation, useParams } from 'react-router'
import { devicesQuery } from '../components/device-picker'
import { buttonClass, EmptyState, QueryState } from '../components/ui'

/** Links that only know the SSH registration open the page of its device. */
export default function NodeRedirect({ to = '' }) {
  const id = Number(useParams().id)
  const { search } = useLocation()
  const q = useQuery({ ...devicesQuery, refetchOnMount: 'always' })
  return (
    <QueryState query={q}>
      {(d) => {
        const device = d.items.find((x) => x.collection?.node_id === id)
        if (device) return <Navigate to={`/network/equipamentos/${device.id}${to}${search}`} replace />
        if (q.isFetching) return null
        return <EmptyState icon={Server} title="Equipamento não encontrado" action={<Link to="/network/equipamentos" className={buttonClass('primary')}>Ver equipamentos</Link>}>Ele pode ter sido apagado.</EmptyState>
      }}
    </QueryState>
  )
}
