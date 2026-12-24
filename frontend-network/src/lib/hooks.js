import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { useSearchParams } from 'react-router'

// Filters live in the URL, so they survive a reload and can be shared.
export function useFilters() {
  const [params, setParams] = useSearchParams()
  const set = useCallback(
    (changes, { replace = true } = {}) =>
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          for (const [k, v] of Object.entries(changes)) {
            const value = Array.isArray(v) ? v.join(',') : v
            if (value === undefined || value === null || value === '') next.delete(k)
            else next.set(k, value)
          }
          return next
        },
        { replace },
      ),
    [setParams],
  )
  const list = (k) => (params.get(k) ? params.get(k).split(',') : [])
  return { get: (k) => params.get(k) ?? '', list, set }
}

export function useDebounced(value, ms = 250) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

export function useMedia(q) {
  return useSyncExternalStore(
    (cb) => {
      const m = window.matchMedia(q)
      m.addEventListener('change', cb)
      return () => m.removeEventListener('change', cb)
    },
    () => window.matchMedia(q).matches,
  )
}

export function useTitle(title) {
  useEffect(() => {
    document.title = title ? `${title} · Mimic` : 'Mimic'
  }, [title])
}
