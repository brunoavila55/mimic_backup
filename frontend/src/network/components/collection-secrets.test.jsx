import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeAll, expect, it, vi } from 'vitest'
import { api } from '../../api/client'
import { useAuth } from '../../hooks/useAuth'
import { MemoryRouter } from 'react-router'
import { Versions } from './versions'
import { ToastProvider } from './ui'

vi.mock('../../hooks/useAuth', () => ({ useAuth: vi.fn() }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal ??= function showModal() { this.setAttribute('open', '') }
  HTMLDialogElement.prototype.close ??= function close() { this.removeAttribute('open') }
})
afterEach(() => vi.restoreAllMocks())

async function openText(permissions) {
  useAuth.mockReturnValue({ user: { id: 1, username: 'ana', role: 'x', permissions } })
  vi.spyOn(api, 'node').mockResolvedValue({ node: { id: 7 }, backups: [{ id: 3, version: 2, status: 'success', created_at: '2027-01-01T03:00:00Z' }] })
  const backup = vi.spyOn(api, 'backup').mockImplementation(async (id, { original }) => ({ config: original ? 'password=aberta' : 'password=[SEGREDO:senha:aa]' }))
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter><ToastProvider><Versions nodeId={7} name="R1" /></ToastProvider></MemoryRouter>
    </QueryClientProvider>,
  )
  await userEvent.click(await screen.findByRole('button', { name: 'Ver arquivo inteiro' }))
  await screen.findByText('password=[SEGREDO:senha:aa]')
  return backup
}

it('opens the backup without passwords and shows them only when the administrator asks', async () => {
  const backup = await openText(['view_secrets'])
  expect(backup).toHaveBeenCalledTimes(1)
  await userEvent.click(screen.getByRole('button', { name: 'Mostrar senhas' }))
  await screen.findByText('password=aberta')
  expect(backup).toHaveBeenLastCalledWith(3, { original: true })
})

it('does not offer the passwords to the other roles', async () => {
  await openText(['manage_nodes', 'export_backups'])
  expect(screen.queryByRole('button', { name: 'Mostrar senhas' })).toBeNull()
  expect(screen.getByText(/Só administradores podem mostrar/)).toBeTruthy()
})
