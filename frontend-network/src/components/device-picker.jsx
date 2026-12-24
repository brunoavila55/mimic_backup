import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { api } from '../lib/api'
import { roleLabel } from '../lib/labels'
import { Combobox } from './combobox'

export const devicesQuery = { queryKey: ['devices'], queryFn: ({ signal }) => api('/devices', { signal }) }

export function DevicePicker({ exclude, ...props }) {
  const { data } = useQuery(devicesQuery)
  const options = useMemo(
    () => (data?.items ?? []).filter((d) => d.id !== exclude).map((d) => ({ value: d.id, label: d.name, detail: [roleLabel[d.role], d.site_name].filter(Boolean).join(' · ') })),
    [data, exclude],
  )
  return <Combobox options={options} mono placeholder="Nome do equipamento" {...props} />
}
