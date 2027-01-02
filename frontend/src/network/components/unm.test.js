import { expect, test } from 'vitest'
import { fmtBytes, isPrivate } from './unm'

test('sizes and addresses', () => {
  expect([0, 999, 1500, 2_340_000, 12e9].map(fmtBytes)).toEqual(['0 B', '999 B', '1,5 kB', '2,3 MB', '12 GB'])
  expect(['10.1.1.1', '172.16.0.1', '172.32.0.1', '100.64.0.1', '100.128.0.1', '192.168.1.1', '192.0.2.1'].map(isPrivate)).toEqual([true, true, false, true, false, true, false])
})
