import { useQueries } from '@tanstack/react-query'
import { useCallback, useMemo, useState } from 'react'
import { api } from './api'

const PAGE = 1000

/** Loads a configuration by pages of lines, as they become visible. */
export function useConfigText(backupId, lineCount) {
  const [range, setRange] = useState([1, 1])
  const onRange = useCallback((a, b) => setRange((r) => (r[0] === a && r[1] === b ? r : [a, b])), [])
  const first = Math.floor((range[0] - 1) / PAGE)
  const last = Math.min(Math.floor((range[1] - 1) / PAGE), Math.floor(Math.max(0, lineCount - 1) / PAGE))
  const pages = []
  for (let i = first; i <= last; i++) pages.push(i)
  const results = useQueries({
    queries: pages.map((i) => ({
      queryKey: ['text', backupId, i],
      queryFn: ({ signal }) => api(`/backups/${backupId}/text?from=${i * PAGE + 1}&limit=${PAGE}`, { signal }),
      staleTime: Infinity,
      enabled: Boolean(backupId) && lineCount > 0,
    })),
    combine: (r) => ({ data: r.map((x) => x.data), error: r.find((x) => x.error)?.error }),
  })
  const byPage = useMemo(() => new Map(results.data.filter(Boolean).map((d) => [(d.from - 1) / PAGE, d])), [results.data])
  const lineAt = (n) => byPage.get(Math.floor((n - 1) / PAGE))?.lines[(n - 1) % PAGE]
  const spansAt = (n) => byPage.get(Math.floor((n - 1) / PAGE))?.suspicions.filter((s) => s.line === n)
  return { lineAt, spansAt, onRange, error: results.error }
}
