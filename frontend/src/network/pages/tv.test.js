import { describe, expect, it } from 'vitest'
import { fitMap, headline } from './tv'

const data = (states, extra) => ({ nodes: states.map((state, i) => ({ name: `POP-${i + 1}`, state })), ...extra })

describe('headline of the TV', () => {
  it('says who fell and who fell together', () => {
    expect(headline(data(['no_ar', 'caiu', 'afetado']))).toMatchObject({ tone: 'danger', title: 'POP-2 caiu', text: 'Origem da queda. Também fora do ar: POP-3' })
    expect(headline(data(Array(9).fill('caiu'))).title).toBe('POP-1, POP-2, POP-3, POP-4 e mais 5 caíram')
  })
  it('never says that all is well without knowing', () => {
    expect(headline(data(['no_ar', 'no_ar'])).title).toBe('Tudo no ar')
    expect(headline(data(['no_ar', 'sem_ping'])).text).toBe('1 equipamento está sem ping')
    for (const d of [data(['sem_ping']), data(['aguardando']), data([]), data(['no_ar'], { ping_problem: true })]) expect(headline(d).tone).toBe('warn')
    expect(headline(data(['no_ar']), new Date()).title).toBe('Sem contato com o Mimic')
  })
  it('fits any map in the screen', () => {
    for (const far of [0, 5, 60]) {
      const nodes = [{ x: 3, y: 2 }, { x: 3 + far, y: 2 + far }]
      const { step, offset } = fitMap(nodes, 1920, 880)
      for (const n of nodes) {
        expect(n.x * step[0] + offset[0]).toBeGreaterThan(0)
        expect(n.x * step[0] + offset[0]).toBeLessThan(1920)
        expect(n.y * step[1] + offset[1]).toBeLessThan(880)
      }
    }
  })
})
