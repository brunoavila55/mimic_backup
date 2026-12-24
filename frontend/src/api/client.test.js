import { afterEach, describe, expect, it, vi } from 'vitest'
import { action, ApiError, apiFetch } from './client'

afterEach(() => vi.restoreAllMocks())

describe('apiFetch', () => {
  it('always includes session credentials and unwraps data', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ data: { status: 'ok' } }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    ))

    await expect(apiFetch('/health')).resolves.toEqual({ status: 'ok' })
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/health', expect.objectContaining({ credentials: 'include' }))
  })

  it('maps the standard error envelope', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ error: { code: 'forbidden', message: 'Access denied.' } }),
      { status: 403, headers: { 'Content-Type': 'application/json' } },
    ))

    const request = apiFetch('/nodes')
    await expect(request).rejects.toEqual(expect.objectContaining({
      name: 'ApiError', code: 'forbidden', status: 403,
    }))
    await request.catch((error) => expect(error).toBeInstanceOf(ApiError))
  })
})

describe('action', () => {
  const answer = (notice, status = 200) => vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('', { status, headers: notice ? { 'HX-Trigger': JSON.stringify({ showNotification: notice }) } : {} }))

  it('returns the message of the server', async () => {
    const fetchMock = answer({ message: 'Backup iniciado.', type: 'success' })
    await expect(action('/nodes/1/trigger')).resolves.toBe('Backup iniciado.')
    expect(fetchMock).toHaveBeenCalledWith('/nodes/1/trigger', expect.objectContaining({ method: 'POST', headers: { 'HX-Request': 'true' } }))
  })

  it('fails when the server refuses, even with status 200', async () => {
    answer({ message: 'Credencial em uso.', type: 'error' })
    await expect(action('/settings/credentials/1', { method: 'DELETE' })).rejects.toThrow('Credencial em uso.')
  })

  it('tells the app when the session ended', async () => {
    const ended = vi.fn()
    window.addEventListener('session-ended', ended, { once: true })
    answer(null, 401)
    await expect(action('/nodes/1/trigger')).rejects.toEqual(expect.objectContaining({ status: 401 }))
    expect(ended).toHaveBeenCalled()
  })
})
