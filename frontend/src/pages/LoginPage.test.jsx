import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, test, vi } from 'vitest'
import { AuthProvider } from '../hooks/useAuth'
import { LoginPage } from './LoginPage'

afterEach(() => vi.unstubAllGlobals())

test('asks for the code only when the account uses it, and sends it with the password', async () => {
  const sent = []
  const answer = (status, code, message) => Response.json({ error: { code, message } }, { status })
  vi.stubGlobal('fetch', vi.fn(async (url, init) => {
    if (url !== '/api/v1/auth/login') return answer(401, 'unauthenticated')
    const body = JSON.parse(init.body)
    sent.push(body)
    if (!body.code) return answer(401, 'code_required', 'Informe o código.')
    if (body.code !== '123456') return answer(401, 'invalid_code', 'Código incorreto.')
    return Response.json({ data: { id: 1, username: 'ana' } })
  }))
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><MemoryRouter><AuthProvider><LoginPage /></AuthProvider></MemoryRouter></QueryClientProvider>)
  const person = userEvent.setup()
  expect(screen.queryByLabelText('Código')).toBeNull()
  await person.type(screen.getByLabelText('Usuário'), 'ana')
  await person.type(screen.getByLabelText('Senha'), 'segredo')
  await person.click(screen.getByRole('button', { name: 'Entrar' }))
  await person.type(await screen.findByLabelText('Código'), '000000')
  expect(screen.queryByRole('alert')).toBeNull()
  await person.click(screen.getByRole('button', { name: 'Entrar' }))
  expect((await screen.findByRole('alert')).textContent).toBe('Código incorreto.')
  await person.type(screen.getByLabelText('Código'), '123456')
  await person.click(screen.getByRole('button', { name: 'Entrar' }))
  await vi.waitFor(() => expect(client.getQueryData(['auth', 'me'])).toMatchObject({ username: 'ana' }))
  expect(sent.at(-1)).toEqual({ username: 'ana', password: 'segredo', code: '123456' })
})
