import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { api } from '../../api/client'
import { useAuth } from '../../hooks/useAuth'
import { CollectionSection } from './collection'
import { MemoryRouter } from 'react-router'
import { ToastProvider } from './ui'

vi.mock('../../hooks/useAuth', () => ({
  useAuth: vi.fn(),
}))

beforeAll(() => {
  if (!HTMLDialogElement.prototype.showModal) {
    HTMLDialogElement.prototype.showModal = function showModal() {
      this.setAttribute('open', '')
    }
  }
  if (!HTMLDialogElement.prototype.close) {
    HTMLDialogElement.prototype.close = function close() {
      this.removeAttribute('open')
    }
  }
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

const hostKeyErrorNode = {
  id: 7,
  name: 'SW-Borda-01',
  vendor: 'cisco',
  ip: '198.51.100.10',
  port: 22,
  group: 'Água Branca',
  schedule_type: 'individual',
  frequency: '24',
  enabled: true,
  last_status: 'error',
  last_error: 'Atenção: a chave SSH do equipamento mudou. Pode ter sido trocado ou ser um ataque.',
  host_key_changed: true,
}

const deviceStub = {
  id: 42,
  name: 'SW-Borda-01',
  collection: {
    node_id: 7,
    ip: '198.51.100.10',
    port: 22,
    status: 'falhou',
    error: hostKeyErrorNode.last_error,
  },
}

function renderCollection(permissions = ['manage_nodes']) {
  useAuth.mockReturnValue({
    user: { id: 1, username: 'operador', role: 'Operator', permissions },
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter><ToastProvider>
        <CollectionSection device={deviceStub} />
      </ToastProvider></MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('CollectionSection host key reset action', () => {
  it('shows confirmation dialog with security warning and refreshes on success', async () => {
    const user = userEvent.setup()
    const updatedNode = { ...hostKeyErrorNode, host_key_changed: false }
    vi.spyOn(api, 'node')
      .mockResolvedValueOnce({ node: hostKeyErrorNode, backups: [] })
      .mockResolvedValue({ node: updatedNode, backups: [] })
    const resetSpy = vi.spyOn(api, 'resetNodeHostKey').mockResolvedValue({ node: updatedNode })

    renderCollection(['manage_nodes'])

    const trigger = await screen.findByRole('button', { name: /aceitar nova chave ssh/i })
    await user.click(trigger)

    const dialog = screen.getByRole('dialog', { name: /aceitar nova chave ssh/i })
    expect(dialog).toHaveTextContent(/ataque/i)
    expect(dialog).toHaveTextContent(/confirmar.*trocado/i)

    await user.click(screen.getByRole('button', { name: /confirmar e aceitar nova chave/i }))

    await waitFor(() => expect(resetSpy).toHaveBeenCalledWith(7))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await waitFor(() => expect(screen.queryByRole('button', { name: /aceitar nova chave ssh/i })).not.toBeInTheDocument())
  })

  it('hides the action when user lacks manage_nodes permission', async () => {
    vi.spyOn(api, 'node').mockResolvedValue({ node: hostKeyErrorNode, backups: [] })
    renderCollection(['view'])
    await screen.findByText('Credencial')
    expect(screen.queryByRole('button', { name: /aceitar nova chave ssh/i })).not.toBeInTheDocument()
  })

  it('hides the action for non-host-key errors', async () => {
    vi.spyOn(api, 'node').mockResolvedValue({
      node: {
        ...hostKeyErrorNode,
        last_error: 'Usuário ou senha incorretos neste equipamento.',
        host_key_changed: false,
      },
      backups: [],
    })
    renderCollection(['manage_nodes'])
    await screen.findByText('Credencial')
    expect(screen.queryByRole('button', { name: /aceitar nova chave ssh/i })).not.toBeInTheDocument()
  })
})

describe('Unicode form pattern regexes under browser v flag', () => {
  it('accepts accented Portuguese group and tag names and compiles under v flag', () => {
    const groupRe = new RegExp('^(?:[\\p{L}\\p{M}\\p{N} _.\\-]+)$', 'v')
    const tagsRe = new RegExp('^(?:[\\p{L}\\p{M}\\p{N},;\\| _.\\-]+)$', 'v')

    expect(groupRe.test('Água Branca')).toBe(true)
    expect(groupRe.test('São Paulo - Núcleo_01')).toBe(true)
    expect(groupRe.test('Core$Invalid')).toBe(false)

    expect(tagsRe.test('crítico, são-paulo; borda|01')).toBe(true)
    expect(tagsRe.test('tag$ruim')).toBe(false)
  })
})
