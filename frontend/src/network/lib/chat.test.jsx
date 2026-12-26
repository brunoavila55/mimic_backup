import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ChatProvider, historyFor, readEvents, useChat } from './chat'

afterEach(() => vi.unstubAllGlobals())

const stream = (...chunks) => new ReadableStream({
  start(c) {
    chunks.forEach((x) => c.enqueue(typeof x === 'string' ? new TextEncoder().encode(x) : x))
    c.close()
  },
})
const answer = (...events) => ({ ok: true, body: stream(events.map((e) => JSON.stringify(e) + '\n').join('')) })

it('reads events split anywhere, even inside a character', async () => {
  const bytes = new TextEncoder().encode('{"type":"text","text":"ligação"}\n{"type":"done"}\n')
  const cut = bytes.indexOf(0xc3) + 1
  const seen = []
  await readEvents(stream(bytes.slice(0, cut), bytes.slice(cut)), (e) => seen.push(e))
  expect(seen).toEqual([{ type: 'text', text: 'ligação' }, { type: 'done' }])
})

it('sends back only complete exchanges and stays within the limits', () => {
  const done = (n, text = 'b') => ({ question: `q${n}`, text, state: 'done' })
  expect(historyFor([done(1), { question: 'x', text: 'half', state: 'error' }], 'nova')).toEqual([
    { role: 'user', text: 'q1' }, { role: 'assistant', text: 'b' }, { role: 'user', text: 'nova' },
  ])
  const long = historyFor(Array.from({ length: 30 }, (_, i) => done(i)), 'nova')
  expect(long).toHaveLength(19)
  expect(long[0]).toEqual({ role: 'user', text: 'q21' })
  expect(historyFor([done(1, 'a'.repeat(49_999)), done(2)], 'nova')[0].text).toBe('q2')
})

it('builds the answer and explains an error', async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(answer({ type: 'step', text: 'Procurando' }, { type: 'backup', backup: { device_id: 1, backup_id: 2, name: 'x' } }, { type: 'text', text: 'Aqui ' }, { type: 'wait' }, { type: 'text', text: 'está.' }, { type: 'done' }))
    .mockResolvedValueOnce(answer({ type: 'text', text: 'Par' }, { type: 'error', text: 'Sem crédito.' }))
    .mockResolvedValueOnce(answer({ type: 'text', text: 'Par' }))
  vi.stubGlobal('fetch', fetch)
  const { result } = renderHook(useChat, { wrapper: ChatProvider })
  await act(() => result.current.ask('oi'))
  expect(result.current.items[0]).toMatchObject({ state: 'done', text: 'Aqui está.', step: '', backups: [{ device_id: 1 }] })
  await act(() => result.current.ask('de novo'))
  expect(JSON.parse(fetch.mock.calls[1][1].body).messages).toHaveLength(3)
  expect(result.current.items[1]).toMatchObject({ state: 'error', text: 'Par', error: 'Sem crédito.' })
  await act(() => result.current.ask('cortada'))
  expect(result.current.items[2].state).toBe('error')
})

it('stops an answer', async () => {
  vi.stubGlobal('fetch', vi.fn((_, { signal }) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(new DOMException('x', 'AbortError'))))))
  const { result } = renderHook(useChat, { wrapper: ChatProvider })
  act(() => { result.current.ask('oi') })
  expect(result.current.busy).toBe(true)
  act(() => result.current.stop())
  await waitFor(() => expect(result.current.items[0].state).toBe('stopped'))
})
