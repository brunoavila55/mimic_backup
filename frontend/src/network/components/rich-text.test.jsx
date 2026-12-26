import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { expect, it } from 'vitest'
import { parseBlocks, RichText } from './rich-text'

it('splits text, lists and code, also while it is being written', () => {
  expect(parseBlocks('## Plano\nUm\ndois\n\n1. a\n\n2. b\n- c\n```\n# x\n/ip address')).toEqual([
    { type: 'heading', text: 'Plano' },
    { type: 'text', lines: ['Um', 'dois'] },
    { type: 'numbers', start: 1, items: ['a', 'b'] },
    { type: 'bullets', start: 1, items: ['c'] },
    { type: 'code', lines: ['# x', '/ip address'] },
  ])
})

it('links only to the network screens and never writes HTML', () => {
  const { container } = render(
    <MemoryRouter><RichText text={'[core](/network/equipamentos/3?aba=configuracao&linha=2) [fora](https://example.com/x) [sair](/logout) [js](javascript:alert) <img src=x> **[b](/network/mapa)**'} /></MemoryRouter>,
  )
  expect(screen.getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual(['/network/equipamentos/3?aba=configuracao&linha=2', '/network/mapa'])
  expect(container.querySelector('img')).toBeNull()
  expect(container.textContent).toContain('[fora](https://example.com/x)')
})
