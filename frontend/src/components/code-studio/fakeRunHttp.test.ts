import { describe, expect, it } from 'vitest'
import type { ResponseData } from '@/lib/types'
import { compareResponse, MAX_DIFFERENCES } from './fakeRunHttp'

const response = (status: number, body: string, changes: Partial<ResponseData> = {}): ResponseData =>
  ({ status, statusText: '', headers: {}, body, contentType: 'application/json', ms: 1, size: body.length, ...changes })
const compare = (simulated: string, real: string, changes: Partial<ResponseData> = {}, method = 'GET') =>
  compareResponse({ returns: ['200', simulated], panic: null }, response(200, real, changes), method)
const differing = (simulated: unknown, real: unknown) => compare(JSON.stringify(simulated), JSON.stringify(real)).rows.filter(({ matches }) => matches === false).map(({ label, simulated: a, real: b }) => [label, a, b])

describe('compareResponse', () => {
  it('compares the status exactly', () => {
    const verdict = compareResponse({ returns: ['201', '{}'], panic: null }, response(200, '{}'), 'POST')
    expect(verdict.outcome).toBe('different')
    expect(verdict.rows[0]).toMatchObject({ label: 'Status', simulated: '201', real: '200', matches: false })
  })

  it('ignores key order, spaces and the way a number is written', () => {
    expect(compare('{"a":1,"b":[100,0.5,-0]}', '{ "b": [1e2, 5.0e-1, 0], "a": 1.0 }\n').outcome).toBe('matches')
  })

  it('does not confuse two long numbers that a double would round to the same value', () => {
    expect(compare('{"id":9007199254740993}', '{"id":9007199254740992}').rows[1]).toMatchObject({ label: 'id', simulated: '9007199254740993', real: '9007199254740992', matches: false })
  })

  it('lists each differing path, with missing and extra fields', () => {
    expect(differing(
      { items: [{ price: 2.34, name: 'cola' }], gone: null, 'a.b': true, type: '1' },
      { items: [{ price: 2.6, name: 'cola' }, { price: 1 }], 'a.b': false, extra: { x: [1] }, type: 1 },
    )).toEqual([
      ['items[0].price', '2.34', '2.6'], ['items[1]', '(missing)', '{"price":1}'], ['gone', 'null', '(missing)'],
      ['["a.b"]', 'true', 'false'], ['type', '"1"', '1'], ['extra', '(missing)', '{"x":[1]}'],
    ])
  })

  it('tells an object from an array and an empty one from null', () => {
    expect(differing({}, [])).toEqual([['Body', '{}', '[]']])
    expect(differing({ a: {} }, { a: null })).toEqual([['a', '{}', 'null']])
    expect(differing({ __proto__x: 1 }, JSON.parse('{"__proto__": 1}'))).toHaveLength(2)
  })

  it('limits the list and says how many are left', () => {
    const many = Object.fromEntries(Array.from({ length: MAX_DIFFERENCES + 3 }, (_, index) => [`k${index}`, index]))
    const verdict = compare(JSON.stringify(many), '{}')
    expect(verdict.rows).toHaveLength(1 + MAX_DIFFERENCES)
    expect(verdict.note).toBe('3 more differences are not listed.')
  })

  it('compares other bodies as text, and shows a difference that is only a line break', () => {
    const text = { contentType: 'text/plain' }
    expect(compare('not found', 'not found', text).outcome).toBe('matches')
    expect(compare('1', '1.0', text).outcome).toBe('different')
    expect(compare('not found', 'not found\n', text).rows[1]).toMatchObject({ simulated: '"not found"', real: String.raw`"not found\n"`, matches: false })
    expect(compare('{"a":1}', '<html>').outcome).toBe('different')
  })

  it.each([
    ['{"a":1,"a":2}', '{"a":2}'],
    ['{"a":2}', String.raw`{"items":[{"a":1,"\u0061" : 2}]}`],
    ['{"a":1,"a":2}', '{"a":1,"a":2}'],
    ['{"a":1,"a":2}', 'not json'],
  ])('cannot compare a JSON object that repeats a key: %s and %s', (simulated, real) => {
    expect(compare(simulated, real)).toMatchObject({ outcome: 'not-comparable', note: expect.stringContaining('same key') })
  })

  it('does not take a string that looks like a key for one', () => {
    expect(compare('{"a":"b\\":","c":["a:",":"]}', '{"a":"b\\":","c":["a:",":"]}').outcome).toBe('matches')
  })

  it('handles empty bodies', () => {
    expect(compare('', '')).toMatchObject({ outcome: 'matches', rows: [{}, { simulated: '(empty)', real: '(empty)' }] })
    expect(compare('{"a":1}', '').outcome).toBe('different')
  })

  it.each([
    ['binary', { bodyBase64: 'AAE=', contentType: 'image/png' }, 'GET', 'binary'],
    ['not valid text', { body: 'a\uFFFD' }, 'GET', 'binary'],
    ['at the limit of the transport', { size: 50 * 1024 * 1024 }, 'GET', 'too large'],
    ['a preview', { bodyRef: 'x' }, 'GET', 'too large'],
    ['the answer to HEAD', { body: '' }, 'HEAD', 'HEAD'],
  ])('never matches a body that is %s', (_, changes, method, note) => {
    const verdict = compare('{"a":1}', '{"a":1}', changes, method)
    expect(verdict.outcome).toBe('not-comparable')
    expect(verdict.rows[1].matches).toBeNull()
    expect(verdict.note).toContain(note)
  })

  it('a different status is different even when the body cannot be compared', () => {
    expect(compareResponse({ returns: ['200', 'x'], panic: null }, response(500, 'x', { bodyBase64: 'AA==' }), 'GET').outcome).toBe('different')
  })

  it('cannot compare a simulated panic, an unreadable status or a JSON nested beyond measure', () => {
    expect(compareResponse({ returns: [], panic: 'boom' }, response(500, ''), 'GET')).toMatchObject({ outcome: 'not-comparable', rows: [{ simulated: 'panic: boom', real: '500' }] })
    expect(compareResponse({ returns: ['OK', ''], panic: null }, response(200, ''), 'GET').outcome).toBe('not-comparable')
    const deep = (end: string) => `${'['.repeat(40_000)}${end}${']'.repeat(40_000)}`
    expect(compare(deep('1'), deep('2')).outcome).not.toBe('matches')
  })

  it('says that headers are not part of a match', () => {
    expect(compare('{}', '{}').note).toContain('Headers are not compared')
  })
})
