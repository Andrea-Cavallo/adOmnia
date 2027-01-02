import { describe, expect, it } from 'vitest'
import type { GoIDEVerifyResult } from '@/lib/code-studio-debug-api'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { verdictOf } from './fakeRunVerifyOutcome'

const trace: FakeRunTrace = { steps: [], returns: ['2', 'nil'], panic: null, assumptions: [] }
const result = (changes: Partial<GoIDEVerifyResult> = {}): GoIDEVerifyResult => ({ outcome: 'matches', values: [], panic: '', error: '', errorPath: '', errorLine: 0, output: '', durationMs: 1, ...changes })

describe('verdictOf', () => {
  const value = (changes = {}) => ({ type: 'int', text: '2', expected: '2', matches: true, rounded: false, ...changes })

  it('puts the two values side by side', () => {
    expect(verdictOf(result({ outcome: 'different', values: [value({ text: '3', matches: false }), value({ type: 'error', text: '<nil>', expected: '', matches: null })] }), trace)).toMatchObject({
      outcome: 'different', note: null, rows: [
        { label: 'Return 1', type: 'int', simulated: '2', real: '3', matches: false },
        { label: 'Return 2', type: 'error', simulated: 'Unknown', real: '<nil>', matches: null },
      ],
    })
    expect(verdictOf(result({ values: [value({ rounded: true })] }), trace).rows[0]).toMatchObject({ label: 'Return', rounded: true })
  })

  it('never turns an unknown outcome into a match', () => {
    expect(verdictOf(result({ outcome: '', values: [value()] }), trace).outcome).toBe('not-comparable')
    expect(verdictOf(result({ outcome: 'not-comparable', values: [value({ matches: null })] }), trace)).toMatchObject({ note: expect.stringContaining('could not be compared'), rows: [{ real: '2' }] })
  })

  it('two panics are the same only when they say the same', () => {
    for (const real of ['nil map', 'panic: nil map', '"nil map"']) {
      expect(verdictOf(result({ panic: real }), { ...trace, returns: [], panic: 'nil map' })).toMatchObject({ outcome: 'matches', note: null, rows: [{ matches: true }] })
    }
    expect(verdictOf(result({ panic: '' }), { ...trace, returns: [], panic: ' ' }).outcome).toBe('not-comparable')
  })

  it('shows two different panics side by side, without a verdict on them', () => {
    const panics = { ...trace, returns: [], panic: 'nil map' }
    expect(verdictOf(result({ panic: 'assignment to entry in nil map' }), panics)).toMatchObject({ outcome: 'not-comparable', note: expect.stringContaining('Compare them here'), rows: [{ simulated: 'panic: nil map', real: 'panic: assignment to entry in nil map', matches: null }] })
    expect(verdictOf(result({ panic: '' }), panics).rows[0].real).toBe('panic: ')
    expect(verdictOf(result({ outcome: 'different', values: [value()] }), panics).rows).toEqual([{ label: 'Result', simulated: 'panic: nil map', real: '2', matches: false }])
    expect(verdictOf(result({ outcome: 'different', panic: 'boom' }), trace).rows).toEqual([{ label: 'Result', simulated: '2, nil', real: 'panic: boom', matches: false }])
    expect(verdictOf(result({ outcome: 'different' }), trace).rows[0]).toMatchObject({ simulated: '2, nil', real: 'panic: ' })
  })

  it.each([
    ['stopped after 30s: the function did not return', 'Stopped after 30 s: the function did not return'],
    ['stopped after 5m0s: building the test took too long', 'Stopped after 5 min: building the test took too long'],
    ['could not read the package: no such file', 'Could not read the package: no such file'],
    ['quote redeclared in this block', 'quote redeclared in this block'],
  ])('explains "%s"', (error, note) => {
    expect(verdictOf(result({ outcome: 'not-comparable', error }), { ...trace, panic: 'x' })).toMatchObject({ note, rows: [], location: null })
  })

  it('points to the line of a compiler error', () => {
    expect(verdictOf(result({ outcome: 'not-comparable', error: 'undefined: x', errorPath: 'tax.go', errorLine: 0 }), trace).location).toEqual({ path: 'tax.go', line: 1 })
  })
})
