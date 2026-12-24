import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { UploadProvider, useUploads } from './uploads'

afterEach(() => vi.unstubAllGlobals())

test('a backup sent for a device carries that device, also when retried', async () => {
  const sent = []
  vi.stubGlobal('fetch', vi.fn(async (_, { body }) => {
    sent.push(body.get('device_id'))
    return sent.length === 1 ? Response.json({ error: { code: 'x', message: 'x' } }, { status: 500 }) : Response.json({ outcome: 'novo', backup: { id: 1 } })
  }))
  const { result } = renderHook(useUploads, {
    wrapper: ({ children }) => <QueryClientProvider client={new QueryClient()}><UploadProvider>{children}</UploadProvider></QueryClientProvider>,
  })
  await act(async () => void result.current.add([new File(['config'], 'a.txt')], { deviceId: 7 }))
  await act(async () => result.current.retry(result.current.items[0]))
  await act(async () => void result.current.add([new File(['config'], 'b.txt')]))
  expect(sent).toEqual(['7', '7', null])
})

test('200 uploads keep individual results after a failure and a batch release', async () => {
  const client = new QueryClient()
  const files = Array.from({ length: 200 }, (_, i) => new File(['config'], `${i}.txt`))
  const fetch = vi.fn(async (_, { body }) => {
    const id = parseInt(body.get('file').name, 10)
    if (id === 3) return Response.json({ error: { code: 'arquivo_binario', message: 'Binário' } }, { status: 422 })
    return Response.json({ outcome: 'novo', backup: { id, hold: 'marca_nova', mcp_liberado: false } })
  })
  vi.stubGlobal('fetch', fetch)
  const { result } = renderHook(useUploads, {
    wrapper: ({ children }) => <QueryClientProvider client={client}><UploadProvider>{children}</UploadProvider></QueryClientProvider>,
  })
  await act(async () => {
    result.current.add(files)
    expect(fetch).toHaveBeenCalledTimes(4)
  })
  expect(fetch).toHaveBeenCalledTimes(200)
  expect(result.current.items).toHaveLength(200)
  act(() => result.current.markReleased([1, 2, 199]))
  result.current.items.forEach((item, i) => {
    if (i === 3) expect(item).toMatchObject({ state: 'falhou', code: 'arquivo_binario' })
    else {
      const released = [1, 2, 199].includes(i)
      expect(item).toMatchObject({ state: 'pronto', backup: { id: i, mcp_liberado: released, hold: released ? null : 'marca_nova' } })
    }
  })
})
