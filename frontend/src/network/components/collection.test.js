import { expect, test } from 'vitest'
import { changedRows } from './collection'

const equal = (n) => Array.from({ length: n }, (_, i) => ({ num: String(i), sign: ' ', line: 'x' }))

test('a comparison shows the change, three lines around it and how many were left out', () => {
  const rows = changedRows([...equal(10), { num: '11', sign: '+', line: 'novo' }, ...equal(5)])
  expect(rows[0]).toBe(7)
  expect(rows.slice(1, -1).map((r) => r.sign).join('')).toBe('   +   ')
  expect(rows.at(-1)).toBe(2)
})
