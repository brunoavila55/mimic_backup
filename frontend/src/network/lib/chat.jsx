import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { ApiError, sessionGuard } from './api'

// Below the limits of the server.
const MAX_HISTORY = 19
const MAX_CHARS = 50_000

/** Reads one JSON object per line, as the server writes the answer. */
export async function readEvents(body, onEvent) {
  const reader = body.pipeThrough(new TextDecoderStream()).getReader()
  let rest = ''
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    const lines = (rest + value).split('\n')
    rest = lines.pop()
    for (const line of lines) if (line) onEvent(JSON.parse(line))
  }
}

/** What goes back to the server: complete exchanges, newest last, and the new question. */
export function historyFor(items, question) {
  const pairs = []
  for (const i of items) if (i.state === 'done' && i.text.trim()) pairs.push({ role: 'user', text: i.question }, { role: 'assistant', text: i.text })
  const kept = pairs.slice(-(MAX_HISTORY - 1))
  let size = question.length + kept.reduce((n, m) => n + m.text.length, 0)
  while (kept.length && size > MAX_CHARS) size -= kept.splice(0, 2).reduce((n, m) => n + m.text.length, 0)
  return [...kept, { role: 'user', text: question }]
}

const FAILED = 'A resposta foi interrompida. Tente de novo.'
const ChatContext = createContext(null)
export const useChat = () => useContext(ChatContext)

/** Keeps the conversation while the person visits other pages. Nothing is stored: it ends with the session. */
export function ChatProvider({ children }) {
  const [items, setItems] = useState([])
  const nextId = useRef(1)
  const request = useRef(null)
  useLayoutEffect(() => () => request.current?.abort(), [])

  const patch = useCallback((id, change) => setItems((l) => l.map((i) => (i.id === id ? { ...i, ...change(i) } : i))), [])

  const ask = useCallback(async (question) => {
    const id = nextId.current++
    const controller = new AbortController()
    request.current = controller
    const messages = historyFor(items, question)
    setItems((l) => [...l, { id, question, text: '', step: '', backups: [], state: 'busy' }])
    const endSession = sessionGuard()
    try {
      const res = await fetch('/api/v1/network/chat', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, credentials: 'same-origin', signal: controller.signal, body: JSON.stringify({ messages }),
      })
      if (!res.ok) {
        if (res.status === 401) endSession()
        const data = await res.json().catch(() => null)
        throw new ApiError(res.status, 'erro', data?.error?.message ?? FAILED)
      }
      let end = null
      await readEvents(res.body, (e) => {
        if (e.type === 'text') patch(id, (i) => ({ text: i.text + e.text, step: '' }))
        else if (e.type === 'step') patch(id, () => ({ step: e.text }))
        else if (e.type === 'backup') patch(id, (i) => ({ backups: [...i.backups.filter((b) => b.device_id !== e.backup.device_id), e.backup] }))
        else if (e.type === 'done' || e.type === 'error') end = e
      })
      if (end?.type !== 'done') throw new ApiError(0, 'erro', end?.text ?? FAILED)
      patch(id, () => ({ state: 'done', step: '' }))
    } catch (e) {
      if (controller.signal.aborted) patch(id, () => ({ state: 'stopped', step: '' }))
      else patch(id, () => ({ state: 'error', step: '', error: e instanceof ApiError ? e.message : 'Sem resposta do servidor. Confira a rede ou a VPN e tente de novo.' }))
    }
  }, [items, patch])
  const stop = useCallback(() => request.current?.abort(), [])
  const clear = useCallback(() => {
    request.current?.abort()
    setItems([])
  }, [])

  const busy = items.at(-1)?.state === 'busy'
  const value = useMemo(() => ({ items, busy, ask, stop, clear }), [items, busy, ask, stop, clear])
  return <ChatContext value={value}>{children}</ChatContext>
}
