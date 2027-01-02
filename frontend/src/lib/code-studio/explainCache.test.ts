import { beforeEach, describe, expect, it, vi } from 'vitest'
import { EXPLAIN_CACHE_KEY, readExplanation, writeExplanation } from './explainCache'

const values = new Map<string, string>()
const storage = {
  getItem: (key: string) => values.get(key) ?? null,
  setItem: (key: string, value: string) => void values.set(key, value),
}

beforeEach(() => {
  values.clear()
  vi.stubGlobal('localStorage', storage)
  vi.stubGlobal('window', { dispatchEvent: vi.fn() })
})

describe('explanation cache', () => {
  it('reads back what was written', () => {
    writeExplanation('k', { what: 'x', why: 'y' })
    expect(readExplanation('k')).toEqual({ what: 'x', why: 'y' })
    expect(readExplanation('other')).toBeNull()
  })

  it('keeps the 200 newest', () => {
    for (let i = 0; i <= 200; i++) writeExplanation(`k${i}`, { what: `${i}`, why: null })
    expect(readExplanation('k0')).toBeNull()
    expect(readExplanation('k1')?.what).toBe('1')
    expect(readExplanation('k200')?.what).toBe('200')
  })

  it('moves a rewritten key to newest, not a read one', () => {
    for (let i = 0; i < 200; i++) writeExplanation(`k${i}`, { what: `${i}`, why: null })
    writeExplanation('k0', { what: 'again', why: null })
    readExplanation('k1')
    writeExplanation('new', { what: 'new', why: null })
    expect(readExplanation('k0')?.what).toBe('again')
    expect(readExplanation('k1')).toBeNull()
  })

  it('survives corrupt storage', () => {
    localStorage.setItem(EXPLAIN_CACHE_KEY, '{broken')
    expect(readExplanation('k')).toBeNull()
    expect(() => writeExplanation('k', { what: 'x', why: null })).not.toThrow()
    expect(readExplanation('k')?.what).toBe('x')
  })

  it('ignores entries of the wrong shape', () => {
    localStorage.setItem(EXPLAIN_CACHE_KEY, JSON.stringify([null, 'k', ['a', null], ['b', { what: 1, why: null }], ['c', { what: 'x' }], ['ok', { what: 'x', why: null }]]))
    for (const key of ['a', 'b', 'c']) expect(readExplanation(key)).toBeNull()
    expect(readExplanation('ok')?.what).toBe('x')
    localStorage.setItem(EXPLAIN_CACHE_KEY, '{"k":1}')
    expect(readExplanation('k')).toBeNull()
  })

  it('does not throw when storage is full or unavailable', () => {
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('full') } })
    expect(() => writeExplanation('k', { what: 'x', why: null })).not.toThrow()
    expect(readExplanation('k')).toBeNull()
  })
})
