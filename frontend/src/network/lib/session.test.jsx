import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { api } from './api'
import { AuthProvider, useAuth } from '../../hooks/useAuth'
import { UploadProvider, useUploads } from './uploads'

afterEach(() => vi.unstubAllGlobals())

function Queue() {
  const { add } = useUploads()
  return <button onClick={() => add(Array.from({ length: 6 }, () => new File(['config'], 'router.txt')))}>Upload</button>
}

function Screen() {
  const { isAuthenticated, isLoading, login } = useAuth()
  if (isAuthenticated) return <UploadProvider><Queue /></UploadProvider>
  return <button onClick={() => login({ username: 'ana', password: 'x' })}>{isLoading ? 'loading' : 'login'}</button>
}

test('expiry clears cached text, stops uploads and ignores late 401 from the old session', async () => {
  const client = new QueryClient()
  const uploads = []
  const late = Promise.withResolvers()
  const denied = () => Response.json({ error: { code: 'unauthenticated' } }, { status: 401 })
  const fetch = vi.fn(async (url, init) => {
    if (url === '/api/v1/auth/me' || url === '/api/v1/auth/login') return Response.json({ data: { id: 1, username: 'ana' } })
    if (url === '/api/v1/network/late') return late.promise
    if (url === '/api/v1/network/expire') return denied()
    if (url === '/api/v1/network/backups') {
      uploads.push(init.signal)
      return new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(init.signal.reason)))
    }
    return Response.json({ ok: true })
  })
  vi.stubGlobal('fetch', fetch)
  render(<QueryClientProvider client={client}><AuthProvider><Screen /></AuthProvider></QueryClientProvider>)
  const button = await screen.findByText('Upload')
  client.setQueryData(['text', 1, 0], ['private'])
  act(() => button.click())
  expect(uploads).toHaveLength(4)
  const pending = api('/late')
  await act(async () => { await expect(api('/expire')).rejects.toMatchObject({ status: 401 }) })
  await screen.findByText('login')
  expect(client.getQueryData(['text', 1, 0])).toBeUndefined()
  expect(uploads.every((s) => s.aborted)).toBe(true)
  expect(uploads).toHaveLength(4)
  await act(async () => screen.getByText('login').click())
  await screen.findByText('Upload')
  expect(fetch.mock.calls.some(([url]) => url === '/api/v1/auth/login')).toBe(true)
  await act(async () => {
    late.resolve(denied())
    await expect(pending).rejects.toMatchObject({ status: 401 })
  })
  expect(screen.getByText('Upload')).toBeTruthy()
})
