import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { describe, expect, it } from 'vitest'
import { NotFoundPage } from './NotFoundPage'

describe('NotFoundPage', () => {
  it('offers a safe route back to the dashboard', () => {
    render(<MemoryRouter><NotFoundPage /></MemoryRouter>)
    expect(screen.getByRole('heading', { name: /esta página não existe/i })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /voltar para a visão geral/i })).toHaveAttribute('href', '/')
  })
})
