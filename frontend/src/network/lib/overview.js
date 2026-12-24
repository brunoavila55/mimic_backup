import { api } from './api'

export const overviewQuery = { queryKey: ['overview'], queryFn: ({ signal }) => api('/overview', { signal }), refetchInterval: 60_000 }
