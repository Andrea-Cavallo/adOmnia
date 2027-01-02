import { beforeEach, describe, expect, it, vi } from 'vitest'
import { FAKE_RUN_CASES_KEY, readCases, removeCase, saveCase } from './fakeRunCases'
import type { FakeRunCase } from './fakeRunTypes'

const values = new Map<string, string>()

beforeEach(() => {
  values.clear()
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => void values.set(key, value),
  })
  vi.stubGlobal('window', { dispatchEvent: vi.fn() })
})

const value = (id: string, name = id): FakeRunCase => ({ id, name, description: 'd', inputs: [{ name: 'n', type: 'int', value: '1' }], http: null })

describe('fake run cases', () => {
  it('saves cases per function', () => {
    const http: FakeRunCase = { id: 'h', name: 'h', description: '', inputs: null, http: { method: 'GET', path: '/', headers: { a: 'b' }, body: '' } }
    saveCase('f', value('1'))
    saveCase('f', http)
    saveCase('g', value('1', 'other'))
    expect(readCases('f')).toEqual([value('1'), http])
    expect(readCases('g')).toEqual([value('1', 'other')])
    expect(readCases('missing')).toEqual([])
  })

  it('replaces a case with the same id', () => {
    saveCase('f', value('1'))
    saveCase('f', value('1', 'renamed'))
    expect(readCases('f')).toEqual([value('1', 'renamed')])
  })

  it('keeps the 200 newest', () => {
    for (let i = 0; i <= 200; i++) saveCase(i % 2 ? 'odd' : 'even', value(`${i}`))
    expect(readCases('even').length + readCases('odd').length).toBe(200)
    expect(readCases('even')[0].id).toBe('2')
    expect(readCases('odd')[0].id).toBe('1')
  })

  it('removes one case of one function', () => {
    saveCase('f', value('1'))
    saveCase('f', value('2'))
    saveCase('g', value('1'))
    removeCase('f', '1')
    expect(readCases('f').map((c) => c.id)).toEqual(['2'])
    expect(readCases('g')).toHaveLength(1)
  })

  it('survives corrupt storage and ignores wrong shapes', () => {
    values.set(FAKE_RUN_CASES_KEY, '{broken')
    expect(readCases('f')).toEqual([])
    const bad = [
      null, 'x', ['f', null], ['f', { ...value('a'), id: 1 }], ['f', { ...value('b'), inputs: [{ name: 'n' }] }],
      ['f', { ...value('c'), http: { method: 'GET', path: '/', headers: { a: 1 }, body: '' } }], ['f', value('ok')],
    ]
    values.set(FAKE_RUN_CASES_KEY, JSON.stringify(bad))
    expect(readCases('f').map((c) => c.id)).toEqual(['ok'])
  })

  it('ignores a stored request whose path leaves the local server', () => {
    const http = (path: string) => ({ ...value(path), inputs: null, http: { method: 'GET', path, headers: {}, body: '' } })
    values.set(FAKE_RUN_CASES_KEY, JSON.stringify(['//evil.com', 'http://evil.com', '/\\evil', '/a\n', '/ok'].map((path) => ['f', http(path)])))
    expect(readCases('f').map((c) => c.id)).toEqual(['/ok'])
  })

  it('ignores a stored request with too many or too long headers', () => {
    const http = (id: string, headers: Record<string, string>) => ['f', { ...value(id), inputs: null, http: { method: 'GET', path: '/', headers, body: '' } }]
    const many = Object.fromEntries(Array.from({ length: 51 }, (_, i) => [`h${i}`, 'v']))
    values.set(FAKE_RUN_CASES_KEY, JSON.stringify([http('many', many), http('long', { ['n'.repeat(201)]: 'v' }), http('ok', { a: 'b' })]))
    expect(readCases('f').map((c) => c.id)).toEqual(['ok'])
  })

  it('says whether the case was really stored', () => {
    expect(saveCase('f', value('1'))).toBe(true)
    vi.stubGlobal('localStorage', { getItem: (key: string) => values.get(key) ?? null, setItem: () => { throw new Error('full') } })
    expect(saveCase('f', value('1', 'renamed'))).toBe(false)
    expect(readCases('f')).toEqual([value('1')])
  })

  it('does not throw when storage is unavailable', () => {
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('denied') }, setItem: () => { throw new Error('full') } })
    expect(() => saveCase('f', value('1'))).not.toThrow()
    expect(() => removeCase('f', '1')).not.toThrow()
    expect(readCases('f')).toEqual([])
  })
})
