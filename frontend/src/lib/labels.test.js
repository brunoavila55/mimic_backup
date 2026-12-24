import { describe, expect, it } from 'vitest'
import { label } from './labels'

describe('label', () => {
  it('translates stored values and keeps the unknown ones', () => {
    expect(label('Administrator')).toBe('Administrador')
    expect(label('exported')).toBe('Enviado')
    expect(label('something-new')).toBe('something-new')
    expect(label(undefined)).toBeUndefined()
  })
})
