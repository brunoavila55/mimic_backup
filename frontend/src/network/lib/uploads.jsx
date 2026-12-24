import { useQueryClient } from '@tanstack/react-query'
import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { api } from './api'

export const MAX_FILES = 300
const PARALLEL = 4

const UploadContext = createContext(null)
export const useUploads = () => useContext(UploadContext)

/** Keeps the upload queue above the pages, so it goes on while the user navigates. */
export function UploadProvider({ children }) {
  const client = useQueryClient()
  const [items, setItems] = useState([])
  const pending = useRef([])
  const running = useRef(0)
  const nextId = useRef(1)
  const session = useRef(null)
  useLayoutEffect(() => {
    const controller = new AbortController()
    session.current = controller
    return () => controller.abort()
  }, [])

  const patch = useCallback((id, change) => setItems((l) => l.map((i) => (i.id === id ? { ...i, ...change } : i))), [])

  const pump = useCallback(() => {
    const { signal } = session.current
    const next = () => {
      while (!signal.aborted && running.current < PARALLEL && pending.current.length) {
        const item = pending.current.shift()
        running.current++
        patch(item.id, { state: 'enviando' })
        const form = new FormData()
        form.append('file', item.file, item.name)
        if (item.deviceId) form.append('device_id', item.deviceId)
        api('/backups', { method: 'POST', body: form, signal })
          .then((r) => patch(item.id, { state: 'pronto', outcome: r.outcome, backup: r.backup }))
          .catch((e) => patch(item.id, { state: 'falhou', error: e.message, code: e.code }))
          .finally(() => {
            if (signal.aborted) return
            running.current--
            if (running.current === 0 && pending.current.length === 0) client.invalidateQueries()
            next()
          })
      }
    }
    next()
  }, [client, patch])

  const add = useCallback(
    (files, { deviceId = null } = {}) => {
      const list = Array.from(files).slice(0, MAX_FILES)
      const created = list.map((file) => ({ id: nextId.current++, deviceId, file, name: file.name, size: file.size, state: 'esperando' }))
      setItems((l) => [...created, ...l])
      pending.current.push(...created)
      pump()
      return { added: list.length, skipped: files.length - list.length }
    },
    [pump],
  )
  const retry = useCallback(
    (item) => {
      patch(item.id, { state: 'esperando', error: null })
      pending.current.push(item)
      pump()
    },
    [patch, pump],
  )
  const setBackup = useCallback((backup, outcome) => {
    setItems((l) => l.map((i) => (i.backup?.id === backup.id ? { ...i, backup, outcome: outcome ?? i.outcome } : i)))
  }, [])
  const markReleased = useCallback((ids) => {
    const released = new Set(ids)
    setItems((list) => list.map((item) => released.has(item.backup?.id)
      ? { ...item, backup: { ...item.backup, hold: null, mcp_liberado: true } }
      : item))
  }, [])
  const clearDone = useCallback(() => setItems((l) => l.filter((i) => i.state === 'esperando' || i.state === 'enviando')), [])

  const value = useMemo(() => ({ items, add, retry, clearDone, setBackup, markReleased }), [items, add, retry, clearDone, setBackup, markReleased])
  return <UploadContext value={value}>{children}</UploadContext>
}
